package api_test

import (
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ai-conversation-lens/tests/api"
)

var (
	hanPattern   = regexp.MustCompile(`\p{Han}`)
	wordPattern  = regexp.MustCompile(`[A-Za-z]+`)
	bannedPrefix = []string{"如何", "怎么", "请问", "帮我", "我想"}
)

// TestGoldenSet 离线校验 testdata/gold：JSON 可解析、规模达标、标注自洽。
// 不访问网络，服务未启动也必须通过；这是 Q1-01 的验收证据。
func TestGoldenSet(t *testing.T) {
	set, err := api.LoadGoldenSet(api.GoldenDir())
	if err != nil {
		t.Fatalf("读取黄金集失败：%v", err)
	}

	if set.SchemaVersion == "" || set.Name == "" {
		t.Fatalf("index.json 缺 schema_version/name")
	}
	if set.Source != "synthetic" {
		t.Fatalf("source=%q，黄金集必须标注为构造数据（synthetic）", set.Source)
	}
	if len(set.Rooms) < 6 || len(set.Loaded) != len(set.Rooms) {
		t.Fatalf("会话数=%d（已解析 %d），要求 ≥6 且与索引一致", len(set.Rooms), len(set.Loaded))
	}

	// AC 覆盖必须如实标注"未执行"。
	for _, ac := range []string{"AC-06", "AC-09", "AC-13"} {
		cov, ok := set.Coverage[ac]
		if !ok {
			t.Fatalf("coverage 缺少 %s", ac)
		}
		if cov.Target == "" || cov.V0Sample == "" || cov.NotCovered == "" {
			t.Fatalf("%s 的 target/v0_sample/not_covered 必须写清", ac)
		}
		if cov.Executed {
			t.Fatalf("%s 标记为已执行，但 v0 只是构造样本；必须保持 executed=false", ac)
		}
	}

	totalMessages, totalQuestions := 0, 0
	seenGoldIDs := map[string]bool{}
	seenTitles := map[string]string{}

	for _, ref := range set.Rooms {
		room := set.Room(ref.ConversationID)
		if room == nil {
			t.Fatalf("索引里的 %s 在 rooms/ 中不存在", ref.ConversationID)
		}
		if room.ConversationID != ref.ConversationID {
			t.Fatalf("%s 的 conversation_id 与索引不一致：%s", ref.File, room.ConversationID)
		}
		if room.Source != "synthetic" {
			t.Fatalf("%s 的 source=%q，必须为 synthetic", room.ConversationID, room.Source)
		}
		if room.Platform != "deepseek" {
			t.Fatalf("%s 的 platform=%q，M1 构造数据只允许 deepseek", room.ConversationID, room.Platform)
		}

		t.Run(room.ConversationID, func(t *testing.T) {
			if len(room.Messages) < 10 {
				t.Fatalf("消息数=%d，要求每会话 ≥10", len(room.Messages))
			}
			if len(room.Messages) != ref.Messages {
				t.Fatalf("索引记 %d 条消息，实际 %d 条", ref.Messages, len(room.Messages))
			}
			if len(room.Questions) != ref.Questions {
				t.Fatalf("索引记 %d 个问题，实际 %d 个", ref.Questions, len(room.Questions))
			}

			seenPM := map[string]bool{}
			for i, m := range room.Messages {
				if m.SeqNo != i {
					t.Fatalf("第 %d 条的 seq_no=%d，必须从 0 连续递增", i, m.SeqNo)
				}
				if m.Role != "user" && m.Role != "assistant" {
					t.Fatalf("seq=%d 的 role=%q 不合法", m.SeqNo, m.Role)
				}
				if strings.TrimSpace(m.Content) == "" {
					t.Fatalf("seq=%d 的 content 为空", m.SeqNo)
				}
				if m.ContentFormat != "markdown" && m.ContentFormat != "text" {
					t.Fatalf("seq=%d 的 content_format=%q 不合法", m.SeqNo, m.ContentFormat)
				}
				if _, err := time.Parse(time.RFC3339, m.MessageTime); err != nil {
					t.Fatalf("seq=%d 的 message_time=%q 不是 RFC3339：%v", m.SeqNo, m.MessageTime, err)
				}
				if m.PlatformMessageID == "" {
					t.Fatalf("seq=%d 缺 platform_message_id", m.SeqNo)
				}
				if seenPM[m.PlatformMessageID] {
					t.Fatalf("platform_message_id 重复：%s", m.PlatformMessageID)
				}
				seenPM[m.PlatformMessageID] = true
			}
			if room.Messages[0].Role != "user" {
				t.Fatalf("会话首条必须是 user，实际 %q", room.Messages[0].Role)
			}

			assertQuestions(t, set, room, seenGoldIDs, seenTitles)
		})

		totalMessages += len(room.Messages)
		totalQuestions += len(room.Questions)
	}

	if totalMessages != set.Scope.Messages {
		t.Fatalf("index.scope.messages=%d，实际合计 %d", set.Scope.Messages, totalMessages)
	}
	if totalQuestions != set.Scope.Questions {
		t.Fatalf("index.scope.questions=%d，实际合计 %d", set.Scope.Questions, totalQuestions)
	}
	if totalQuestions < 20 {
		t.Fatalf("问题标注=%d，要求 ≥20", totalQuestions)
	}

	assertSpecialCases(t, set)
	assertNoPrivateMarkers(t, set)
}

// assertQuestions 校验标注的边界、连续性、标题规则与目录合法性。
func assertQuestions(t *testing.T, set *api.GoldenSet, room *api.GoldenRoom, seenGoldIDs map[string]bool, seenTitles map[string]string) {
	t.Helper()
	if len(room.Questions) == 0 {
		t.Fatalf("没有 gold 片段")
	}
	next := 0
	for _, q := range room.Questions {
		if q.GoldID == "" || seenGoldIDs[q.GoldID] {
			t.Fatalf("gold_id 为空或重复：%q", q.GoldID)
		}
		seenGoldIDs[q.GoldID] = true

		if q.ConversationID != room.ConversationID {
			t.Fatalf("%s 的 conversation_id=%q，与所属会话不一致", q.GoldID, q.ConversationID)
		}
		if q.StartSeqNo != next {
			t.Fatalf("%s 的 start_seq_no=%d，期望 %d（片段必须首尾相接、无空隙）", q.GoldID, q.StartSeqNo, next)
		}
		if q.EndSeqNo < q.StartSeqNo || q.EndSeqNo >= len(room.Messages) {
			t.Fatalf("%s 的区间 [%d,%d] 越界", q.GoldID, q.StartSeqNo, q.EndSeqNo)
		}
		if room.Messages[q.StartSeqNo].Role != "user" {
			t.Fatalf("%s 的 start_seq_no 必须指向 user，实际 %q", q.GoldID, room.Messages[q.StartSeqNo].Role)
		}
		if room.Messages[q.EndSeqNo].Role != "assistant" {
			t.Fatalf("%s 的 end_seq_no 必须指向 assistant，实际 %q", q.GoldID, room.Messages[q.EndSeqNo].Role)
		}
		next = q.EndSeqNo + 1

		assertTitle(t, q, seenTitles)
		assertCategories(t, set, q)
	}
	if next != len(room.Messages) {
		t.Fatalf("标注只覆盖到 seq %d，会话共 %d 条消息（必须完整覆盖）", next-1, len(room.Messages))
	}
}

// assertTitle 校验 AC-09 中可机器判定的部分。
func assertTitle(t *testing.T, q api.GoldenQuestion, seenTitles map[string]string) {
	t.Helper()
	title := strings.TrimSpace(q.Title)
	runes := utf8.RuneCountInString(title)
	if runes < 4 || runes > 40 {
		t.Fatalf("%s 的标题长度=%d rune，要求 4~40：%q", q.GoldID, runes, title)
	}
	han := len(hanPattern.FindAllString(title, -1))
	words := len(wordPattern.FindAllString(title, -1))
	if han < 4 && words < 2 {
		t.Fatalf("%s 的标题既没有 ≥4 个汉字，也没有 ≥2 个英文词：%q", q.GoldID, title)
	}
	if strings.ContainsAny(title, "?？") {
		t.Fatalf("%s 的标题含问号（BR-5.3 禁止疑问句）：%q", q.GoldID, title)
	}
	for _, p := range bannedPrefix {
		if strings.HasPrefix(title, p) {
			t.Fatalf("%s 的标题以禁用词 %q 开头：%q", q.GoldID, p, title)
		}
	}
	key := strings.ToLower(title)
	if other, dup := seenTitles[key]; dup {
		t.Fatalf("%s 的标题与 %s 完全相同（BR-5.6 禁止）：%q", q.GoldID, other, title)
	}
	seenTitles[key] = q.GoldID
}

func assertCategories(t *testing.T, set *api.GoldenSet, q api.GoldenQuestion) {
	t.Helper()
	if len(q.AcceptableCategoryIDs) == 0 || len(q.AcceptableCategoryIDs) > 2 {
		t.Fatalf("%s 的 acceptable_category_ids=%v，要求 1~2 个", q.GoldID, q.AcceptableCategoryIDs)
	}
	if _, ok := set.CategoryByID(q.PrimaryCategoryID); !ok {
		t.Fatalf("%s 的 primary_category_id=%d 不在目录字典内", q.GoldID, q.PrimaryCategoryID)
	}
	found := false
	for _, id := range q.AcceptableCategoryIDs {
		if _, ok := set.CategoryByID(id); !ok {
			t.Fatalf("%s 的 acceptable id=%d 不在目录字典内", q.GoldID, id)
		}
		if id == q.PrimaryCategoryID {
			found = true
		}
	}
	if !found {
		t.Fatalf("%s 的 primary 必须包含在 acceptable 内", q.GoldID)
	}
}

func assertSpecialCases(t *testing.T, set *api.GoldenSet) {
	t.Helper()

	codeBlocks, longAnswers, english := 0, 0, 0
	for _, room := range set.Loaded {
		for _, m := range room.Messages {
			if strings.Contains(m.Content, "```") {
				codeBlocks++
			}
			if utf8.RuneCountInString(m.Content) >= 600 {
				longAnswers++
			}
			if len(wordPattern.FindAllString(m.Content, -1)) >= 8 && !hanPattern.MatchString(m.Content) {
				english++
			}
		}
	}
	if codeBlocks == 0 {
		t.Fatalf("没有任何含代码块的消息")
	}
	if longAnswers == 0 {
		t.Fatalf("没有 ≥600 rune 的长回答（AC-16/17 的折叠与预览样本）")
	}
	if english == 0 {
		t.Fatalf("没有英文消息，中英混合覆盖不足")
	}

	// 编辑与重生成：字段、mutation 与正文三方一致。
	editSeen, regenSeen := 0, 0
	for _, room := range set.Loaded {
		for _, mut := range room.Mutations {
			if mut.SeqNo < 0 || mut.SeqNo >= len(room.Messages) {
				t.Fatalf("%s 的 mutation seq=%d 越界", room.ConversationID, mut.SeqNo)
			}
			msg := room.Messages[mut.SeqNo]
			if mut.After != msg.Content {
				t.Fatalf("%s#%d 的 mutation.after 与消息正文不一致", room.ConversationID, mut.SeqNo)
			}
			if mut.Before == "" || mut.Before == mut.After {
				t.Fatalf("%s#%d 的 mutation.before 必须存在且与 after 不同", room.ConversationID, mut.SeqNo)
			}
			switch mut.Type {
			case "edit":
				if msg.Role != "user" || !msg.Edited {
					t.Fatalf("%s#%d：edit 必须落在 user 消息且 edited=true", room.ConversationID, mut.SeqNo)
				}
				editSeen++
			case "regenerate":
				if msg.Role != "assistant" || !msg.Regenerated {
					t.Fatalf("%s#%d：regenerate 必须落在 assistant 消息且 regenerated=true", room.ConversationID, mut.SeqNo)
				}
				regenSeen++
			default:
				t.Fatalf("%s#%d：未知 mutation 类型 %q", room.ConversationID, mut.SeqNo, mut.Type)
			}
		}
	}
	if editSeen == 0 {
		t.Fatalf("缺少编辑（edit）样例")
	}
	if regenSeen == 0 {
		t.Fatalf("缺少重新生成（regenerate）样例")
	}

	// 未分类样本：至少 1 个，且占比不超过 AC-13 的 20%。
	unclassified := 0
	for _, q := range set.AllQuestions() {
		if q.PrimaryCategoryID == 9 {
			unclassified++
		}
	}
	if unclassified == 0 {
		t.Fatalf("没有「未分类」样本，AC-13 的该分支无法覆盖")
	}
	if ratio := float64(unclassified) / float64(len(set.AllQuestions())); ratio > 0.2 {
		t.Fatalf("未分类占比 %.2f 超过 AC-13 的 20%%", ratio)
	}
}

// assertNoPrivateMarkers 做最低限度的隐私检查：不放 token/邮箱/手机号样式。
func assertNoPrivateMarkers(t *testing.T, set *api.GoldenSet) {
	t.Helper()
	noise := []*regexp.Regexp{
		regexp.MustCompile(`sk-[A-Za-z0-9]{8,}`),
		regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`),
		regexp.MustCompile(`\b1[3-9]\d{9}\b`),
	}
	for _, room := range set.Loaded {
		for _, m := range room.Messages {
			for _, re := range noise {
				if re.MatchString(m.Content) {
					t.Fatalf("%s#%d 疑似包含真实隐私数据（%s）", room.ConversationID, m.SeqNo, re.String())
				}
			}
		}
	}
}
