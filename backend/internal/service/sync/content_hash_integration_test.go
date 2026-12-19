package sync_test

// N-D01-1：消息编辑后，同一事务内按当前消息重算覆盖该 seq 的片段 content_hash。
// 集成测试复用 edit_integration_test.go 的 TestMain 一次性库 ai_lens_followup_a1（结束整体 DROP），
// 不触碰 ai_lens_dev。所有会话均为 DeepSeek 形态（platform=deepseek + platform_message_id）。

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/hashx"
	"github.com/ai-conversation-lens/backend/internal/pkg/textnorm"
	"github.com/ai-conversation-lens/backend/internal/repository/occurrence"
	syncsvc "github.com/ai-conversation-lens/backend/internal/service/sync"
)

// ndHashFromMessages 是测试侧独立实现的哈希口径（不复用被测代码）：
// 对给定消息按 seq 升序，把每条 content_hash 依次拼接后做 sha256 hex；
// content_hash 为空时按 sha256(原始 content) 计算。
func ndHashFromMessages(msgs []model.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		if m.ContentHash == "" {
			b.WriteString(hashx.SHA256Hex(m.Content))
		} else {
			b.WriteString(m.ContentHash)
		}
	}
	return hashx.SHA256Hex(b.String())
}

// ndExpectedHash 从数据库读取片段区间内的当前消息，按 seq 升序重算期望哈希。
func ndExpectedHash(t *testing.T, gdb *gorm.DB, convID uint64, startSeq, endSeq int) string {
	t.Helper()
	var rows []model.Message
	if err := gdb.Where("conversation_id = ? AND seq_no >= ? AND seq_no <= ?", convID, startSeq, endSeq).
		Order("seq_no ASC").Find(&rows).Error; err != nil {
		t.Fatalf("读区间消息 [%d,%d]: %v", startSeq, endSeq, err)
	}
	if len(rows) != endSeq-startSeq+1 {
		t.Fatalf("区间 [%d,%d] 消息数=%d，期望 %d", startSeq, endSeq, len(rows), endSeq-startSeq+1)
	}
	return ndHashFromMessages(rows)
}

type ndOccSpec struct {
	start, end, answer int
	title              string
	manual             bool
}

// ndSeedOccurrence 在会话上建一个问题与一个片段，content_hash 按初始消息正确计算，
// 时间戳统一设为 2 小时前，便于观察编辑是否推进 updated_at。
func ndSeedOccurrence(t *testing.T, gdb *gorm.DB, conv *model.Conversation, msgs []model.Message, s ndOccSpec) (*model.Question, *model.QuestionOccurrence) {
	t.Helper()
	old := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Millisecond)
	source := model.SourceAI
	if s.manual {
		source = model.SourceManual
	}
	summary := "原摘要"
	status := model.AnswerMissing
	incomplete := false
	var answerID *uint64
	var preview *string
	previewChars := 0
	previewTruncated := false
	if s.answer >= 0 && s.answer < len(msgs) {
		ans := msgs[s.answer]
		id := ans.ID
		answerID = &id
		text := ans.Content
		preview = &text
		previewChars = len([]rune(text))
		previewTruncated = previewChars > 600
		if ans.IsIncomplete {
			status = model.AnswerIncomplete
			incomplete = true
		} else {
			status = model.AnswerComplete
		}
	}
	q := &model.Question{
		UserID: 1, Title: s.title, TitleNorm: strings.ToLower(strings.TrimSpace(s.title)),
		TitleSource: source, Summary: &summary, Keywords: "旧关键词",
		Status: model.QuestionReady, OccurrenceCount: 1,
		FirstDiscussedAt: &msgs[s.start].CollectedAt, LastDiscussedAt: &msgs[s.end].CollectedAt,
		CategorySource: model.CategoryNone, HasIncompleteOccurrence: incomplete,
		CreatedAt: old, UpdatedAt: old,
	}
	if err := gdb.Create(q).Error; err != nil {
		t.Fatalf("建问题: %v", err)
	}
	occ := &model.QuestionOccurrence{
		QuestionID: q.ID, ConversationID: conv.ID, UserID: 1,
		StartMessageID: msgs[s.start].ID, EndMessageID: msgs[s.end].ID, AnswerMessageID: answerID,
		StartSeqNo: msgs[s.start].SeqNo, EndSeqNo: msgs[s.end].SeqNo,
		QuestionContent: msgs[s.start].Content, AnswerPreview: preview,
		AnswerPreviewCharCount: uint32(previewChars), AnswerPreviewTruncated: previewTruncated,
		AnswerStatus: status, ContentHash: ndHashFromMessages(msgs[s.start : s.end+1]),
		Source: source, CreatedAt: old, UpdatedAt: old,
	}
	if err := gdb.Create(occ).Error; err != nil {
		t.Fatalf("建片段: %v", err)
	}
	return q, occ
}

func ndLoadOcc(t *testing.T, gdb *gorm.DB, id uint64) model.QuestionOccurrence {
	t.Helper()
	var o model.QuestionOccurrence
	if err := gdb.Where("id = ?", id).Take(&o).Error; err != nil {
		t.Fatalf("读片段 %d: %v", id, err)
	}
	return o
}

// ndOccSnap 是片段全字段值快照（指针解引用后比较），用于断言“除允许变化外一个字段都没动”。
type ndOccSnap struct {
	ID                     uint64
	QuestionID             uint64
	ConversationID         uint64
	UserID                 uint64
	StartMessageID         uint64
	EndMessageID           uint64
	AnswerMessageID        uint64
	HasAnswer              bool
	StartSeqNo             int
	EndSeqNo               int
	QuestionContent        string
	AnswerPreview          string
	HasPreview             bool
	AnswerPreviewCharCount uint32
	AnswerPreviewTruncated bool
	AnswerStatus           model.AnswerStatus
	ContentHash            string
	Source                 model.TitleSource
	ContentChangedAt       string
	MergedAt               string
	MergeScore             string
	CreatedAt              string
	UpdatedAt              time.Time
}

func ndSnap(o model.QuestionOccurrence) ndOccSnap {
	s := ndOccSnap{
		ID: o.ID, QuestionID: o.QuestionID, ConversationID: o.ConversationID, UserID: o.UserID,
		StartMessageID: o.StartMessageID, EndMessageID: o.EndMessageID,
		HasAnswer: o.AnswerMessageID != nil, StartSeqNo: o.StartSeqNo, EndSeqNo: o.EndSeqNo,
		QuestionContent: o.QuestionContent, HasPreview: o.AnswerPreview != nil,
		AnswerPreviewCharCount: o.AnswerPreviewCharCount, AnswerPreviewTruncated: o.AnswerPreviewTruncated,
		AnswerStatus: o.AnswerStatus, ContentHash: o.ContentHash, Source: o.Source,
		CreatedAt: o.CreatedAt.UTC().Format(time.RFC3339Nano), UpdatedAt: o.UpdatedAt.UTC(),
	}
	if o.AnswerMessageID != nil {
		s.AnswerMessageID = *o.AnswerMessageID
	}
	if o.AnswerPreview != nil {
		s.AnswerPreview = *o.AnswerPreview
	}
	if o.ContentChangedAt != nil {
		s.ContentChangedAt = o.ContentChangedAt.UTC().Format(time.RFC3339Nano)
	}
	if o.MergedAt != nil {
		s.MergedAt = o.MergedAt.UTC().Format(time.RFC3339Nano)
	}
	if o.MergeScore != nil {
		s.MergeScore = strings.TrimRight(strings.TrimRight(formatFloat(*o.MergeScore), "0"), ".")
	}
	return s
}

func ndTimeStr(p *time.Time) string {
	if p == nil {
		return ""
	}
	return p.UTC().Format(time.RFC3339Nano)
}

func formatFloat(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}

func ndAssertOcc(t *testing.T, label string, want, got ndOccSnap) {
	t.Helper()
	if want != got {
		t.Fatalf("%s 片段快照不符:\nwant=%+v\ngot =%+v", label, want, got)
	}
}

func ndAssertOccChanged(t *testing.T, label string, before, after ndOccSnap) {
	t.Helper()
	if before == after {
		t.Fatalf("%s 片段快照完全没变，期望 content_hash/updated_at 被更新", label)
	}
}

// ndQuestionSnap 是问题行关键字段快照。
type ndQuestionSnap struct {
	ID                      uint64
	Title                   string
	TitleNorm               string
	TitleSource             model.TitleSource
	Summary                 string
	Keywords                string
	Status                  model.QuestionStatus
	OccurrenceCount         uint16
	HasIncompleteOccurrence bool
	CategorySource          model.CategorySource
	FirstDiscussedAt        string
	LastDiscussedAt         string
	CreatedAt               string
	UpdatedAt               time.Time
}

func ndQSnap(q model.Question) ndQuestionSnap {
	s := ndQuestionSnap{
		ID: q.ID, Title: q.Title, TitleNorm: q.TitleNorm, TitleSource: q.TitleSource,
		Keywords: q.Keywords, Status: q.Status, OccurrenceCount: q.OccurrenceCount,
		HasIncompleteOccurrence: q.HasIncompleteOccurrence, CategorySource: q.CategorySource,
		CreatedAt: q.CreatedAt.UTC().Format(time.RFC3339Nano), UpdatedAt: q.UpdatedAt.UTC(),
	}
	if q.Summary != nil {
		s.Summary = *q.Summary
	}
	if q.FirstDiscussedAt != nil {
		s.FirstDiscussedAt = q.FirstDiscussedAt.UTC().Format(time.RFC3339Nano)
	}
	if q.LastDiscussedAt != nil {
		s.LastDiscussedAt = q.LastDiscussedAt.UTC().Format(time.RFC3339Nano)
	}
	return s
}

func ndAssertQ(t *testing.T, label string, want, got ndQuestionSnap) {
	t.Helper()
	if want != got {
		t.Fatalf("%s 问题快照不符:\nwant=%+v\ngot =%+v", label, want, got)
	}
}

func ndJobs(t *testing.T, gdb *gorm.DB, convID uint64) []model.SplitJob {
	t.Helper()
	var rows []model.SplitJob
	if err := gdb.Where("conversation_id = ?", convID).Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("读任务: %v", err)
	}
	return rows
}

func ndAssertJobs(t *testing.T, label string, want, got []model.SplitJob) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("%s 任务行发生变化:\nwant=%+v\ngot =%+v", label, want, got)
	}
}

func ndBuildRaw(t *testing.T, conv *model.Conversation, messages []dto.SyncMessage) []byte {
	t.Helper()
	req := dto.SyncRequest{
		ClientVersion: "0.1.0", AdapterVersion: "ds-1.0.0",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
		Conversation: dto.SyncConversation{
			Platform: "deepseek", PlatformConversationID: conv.PlatformConversationID,
			Title: conv.Title, URL: conv.URL,
		},
		Messages: messages,
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("序列化同步请求: %v", err)
	}
	return raw
}

func ndPlatformMsgID(conv *model.Conversation, idx int) string {
	return conv.PlatformConversationID + "-m" + string(rune('0'+idx))
}

// TestND011UserEditRecomputesHashAndKeepsOthers 验证 user 编辑：
// 覆盖该 seq 的片段 content_hash 等于按当前消息重算值；未覆盖片段整行（含 hash/updated_at）不变；
// 预览/状态/truncated/区间/归属/问题/任务不变；unchanged 重放与同键重放不写库。
func TestND011UserEditRecomputesHashAndKeepsOthers(t *testing.T) {
	gdb := d01DB(t)
	svc := syncsvc.New(gdb)
	now := time.Now().UTC()
	conv, msgs := d01SeedConversation(t, gdb, "N-D01-1 user 编辑", []d01Msg{
		{model.RoleUser, "问题一：Go 泛型约束怎么用"},
		{model.RoleAssistant, "回答一：用类型参数加约束接口。"},
		{model.RoleUser, "追问二：comparable 能做什么"},
		{model.RoleAssistant, "回答二：只能比较相等性。"},
	})
	// 片段 A 人工标题（不触发 title_refresh），片段 B 自动标题：便于证明任务行完全不变。
	qA, occA := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{0, 1, 1, "人工标题甲", true})
	qB, occB := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{2, 3, 3, "自动标题乙", false})

	oldA := ndLoadOcc(t, gdb, occA.ID)
	oldB := ndLoadOcc(t, gdb, occB.ID)
	snapA, snapB := ndSnap(oldA), ndSnap(oldB)
	oldQA, oldQB := ndQSnap(d01Question(t, gdb, qA.ID)), ndQSnap(d01Question(t, gdb, qB.ID))
	oldJobs := ndJobs(t, gdb, conv.ID)
	if len(oldJobs) != 0 {
		t.Fatalf("初始不应有任务: %+v", oldJobs)
	}
	expected0 := ndExpectedHash(t, gdb, conv.ID, 0, 1)
	if oldA.ContentHash != expected0 {
		t.Fatalf("种子片段 A 初始 hash 应与重算一致")
	}

	newContent := "用户编辑后的问题一：Go 泛型约束怎么写"
	data := d01CallSync(t, svc, d01Key("nd-user-edit"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", newContent, false, ndPlatformMsgID(conv, 0), now),
	})
	if data.Batch.Updated != 1 || data.Batch.Inserted != 0 || data.Batch.Unchanged != 0 {
		t.Fatalf("user 编辑响应不符: %+v", data.Batch)
	}
	if data.Results[0].SeqNo == nil || *data.Results[0].SeqNo != 0 {
		t.Fatalf("user 编辑不应改 seq: %+v", data.Results[0])
	}

	newA := ndLoadOcc(t, gdb, occA.ID)
	newB := ndLoadOcc(t, gdb, occB.ID)
	expectedA := ndExpectedHash(t, gdb, conv.ID, 0, 1)
	if newA.ContentHash != expectedA {
		t.Fatalf("user 编辑后片段 A hash=%s，期望重算值 %s", newA.ContentHash, expectedA)
	}
	if newA.ContentHash == snapA.ContentHash {
		t.Fatalf("user 编辑后片段 A hash 不应保持旧值")
	}
	t.Logf("user 编辑 seq0: occA content_hash %s -> %s (expected %s); updated_at %s -> %s",
		snapA.ContentHash, newA.ContentHash, expectedA, snapA.UpdatedAt.Format(time.RFC3339Nano), newA.UpdatedAt.Format(time.RFC3339Nano))

	// 片段 A：仅 content_hash、updated_at、content_changed_at 允许变化；预览/计数/truncated/状态/区间/归属/来源等全部不变。
	wantA := snapA
	wantA.ContentHash = expectedA
	wantA.UpdatedAt = newA.UpdatedAt
	wantA.ContentChangedAt = ndTimeStr(newA.ContentChangedAt)
	if newA.ContentChangedAt == nil {
		t.Fatalf("user 编辑后 content_changed_at 应非空")
	}
	if !newA.UpdatedAt.After(snapA.UpdatedAt) {
		t.Fatalf("片段 A updated_at 未推进: %v <= %v", newA.UpdatedAt, snapA.UpdatedAt)
	}
	ndAssertOcc(t, "user 编辑后的覆盖片段 A", wantA, ndSnap(newA))
	if newA.AnswerPreview == nil || *newA.AnswerPreview != snapA.AnswerPreview ||
		newA.AnswerPreviewCharCount != snapA.AnswerPreviewCharCount ||
		newA.AnswerPreviewTruncated != snapA.AnswerPreviewTruncated ||
		newA.AnswerStatus != snapA.AnswerStatus {
		t.Fatalf("user 编辑不应改预览/状态")
	}

	// 片段 B 未被 seq0 覆盖：整行完全不变（含 hash、updated_at、content_changed_at）。
	ndAssertOcc(t, "未覆盖片段 B", snapB, ndSnap(newB))
	if newB.ContentHash != ndExpectedHash(t, gdb, conv.ID, 2, 3) {
		t.Fatalf("未覆盖片段 B hash 不应变化")
	}

	// 问题与任务完全不变：人工标题不产生 title_refresh，片段重算不碰任务。
	ndAssertQ(t, "user 编辑后问题 A", oldQA, ndQSnap(d01Question(t, gdb, qA.ID)))
	ndAssertQ(t, "user 编辑后问题 B", oldQB, ndQSnap(d01Question(t, gdb, qB.ID)))
	ndAssertJobs(t, "user 编辑后任务", oldJobs, ndJobs(t, gdb, conv.ID))

	// unchanged 重放（新幂等键、同内容）：不触发重算，行（含 updated_at）与任务完全不变。
	data = d01CallSync(t, svc, d01Key("nd-user-unchanged"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", newContent, false, ndPlatformMsgID(conv, 0), now),
	})
	if data.Batch.Unchanged != 1 || data.Batch.Updated != 0 || data.Batch.Inserted != 0 {
		t.Fatalf("同内容重放应 unchanged: %+v", data.Batch)
	}
	ndAssertOcc(t, "unchanged 重放后片段 A", ndSnap(newA), ndSnap(ndLoadOcc(t, gdb, occA.ID)))
	ndAssertOcc(t, "unchanged 重放后片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))
	ndAssertJobs(t, "unchanged 重放后任务", oldJobs, ndJobs(t, gdb, conv.ID))

	// 同幂等键重放：返回缓存结果，不写库。
	msgsForReplay := []dto.SyncMessage{d01SyncMsg(0, "user", newContent, false, ndPlatformMsgID(conv, 0), now)}
	raw := ndBuildRaw(t, conv, msgsForReplay)
	key := d01Key("nd-user-replay")
	first, err := svc.Sync(context.Background(), 1, key, raw)
	if err != nil {
		t.Fatalf("首次同步: %v", err)
	}
	if first.Batch.Unchanged != 1 {
		t.Fatalf("同内容首次同步应 unchanged: %+v", first.Batch)
	}
	replay, err := svc.Sync(context.Background(), 1, key, raw)
	if err != nil {
		t.Fatalf("同键重放: %v", err)
	}
	if !replay.IdempotentReplay || replay.Batch.Unchanged != 1 {
		t.Fatalf("同键重放标记不符: replay=%v batch=%+v", replay.IdempotentReplay, replay.Batch)
	}
	ndAssertOcc(t, "同键重放后片段 A", ndSnap(newA), ndSnap(ndLoadOcc(t, gdb, occA.ID)))
	ndAssertOcc(t, "同键重放后片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))
	ndAssertJobs(t, "同键重放后任务", oldJobs, ndJobs(t, gdb, conv.ID))
}

// TestND011AssistantAnswerEditRecomputesAndPreservesD01Preview 验证 assistant 命中 answer_message_id：
// 连续两次编辑，每次 content_hash 等于当前消息重算值；D-01 既有预览/状态/问题标记刷新照常且数值正确；
// 未覆盖片段与任务不变。
func TestND011AssistantAnswerEditRecomputesAndPreservesD01Preview(t *testing.T) {
	gdb := d01DB(t)
	svc := syncsvc.New(gdb)
	now := time.Now().UTC()
	conv, msgs := d01SeedConversation(t, gdb, "N-D01-1 assistant 代表回答编辑", []d01Msg{
		{model.RoleUser, "问题一：Go 泛型 comparable 怎么用"},
		{model.RoleAssistant, "回答一：旧回答正文"},
		{model.RoleUser, "追问二：comparable 与 any 区别"},
		{model.RoleAssistant, "回答二：any 无约束，comparable 可比较。"},
	})
	qA, occA := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{0, 1, 1, "Go 泛型 comparable", false})
	_, occB := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{2, 3, 3, "comparable 与 any", true})

	oldA := ndLoadOcc(t, gdb, occA.ID)
	snapA, snapB := ndSnap(oldA), ndSnap(ndLoadOcc(t, gdb, occB.ID))
	qASnap := ndQSnap(d01Question(t, gdb, qA.ID))
	jobsBefore := ndJobs(t, gdb, conv.ID)

	// 第一次编辑：601 rune 不完整回答。
	long := strings.Repeat("长", 601)
	msg1 := ndPlatformMsgID(conv, 1)
	data := d01CallSync(t, svc, d01Key("nd-asst-edit-1"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "assistant", long, true, msg1, now),
	})
	if data.Batch.Updated != 1 || data.Batch.Inserted != 0 {
		t.Fatalf("assistant 编辑响应不符: %+v", data.Batch)
	}
	firstA := ndLoadOcc(t, gdb, occA.ID)
	expected1 := ndExpectedHash(t, gdb, conv.ID, 0, 1)
	if firstA.ContentHash != expected1 || firstA.ContentHash == snapA.ContentHash {
		t.Fatalf("assistant 第一次编辑后 hash=%s，期望 %s（旧 %s）", firstA.ContentHash, expected1, snapA.ContentHash)
	}
	t.Logf("assistant 编辑 seq1 (#1): occA content_hash %s -> %s (expected %s); updated_at %s -> %s",
		snapA.ContentHash, firstA.ContentHash, expected1, snapA.UpdatedAt.Format(time.RFC3339Nano), firstA.UpdatedAt.Format(time.RFC3339Nano))

	wantA := snapA
	wantA.ContentHash = expected1
	wantA.UpdatedAt = firstA.UpdatedAt
	wantA.ContentChangedAt = ndTimeStr(firstA.ContentChangedAt)
	// D-01 既有行为：命中 answer_message_id → 预览/计数/truncated/状态按新正文刷新。
	wantA.HasPreview = true
	wantA.AnswerPreview = long
	wantA.AnswerPreviewCharCount = 601
	wantA.AnswerPreviewTruncated = true
	wantA.AnswerStatus = model.AnswerIncomplete
	ndAssertOcc(t, "assistant 第一次编辑后的片段 A", wantA, ndSnap(firstA))
	ndAssertOcc(t, "assistant 第一次编辑后的未覆盖片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))

	qAAfter1 := ndQSnap(d01Question(t, gdb, qA.ID))
	if !qAAfter1.HasIncompleteOccurrence {
		t.Fatalf("D-01 既有行为：不完整回答应使 has_incomplete_occurrence=true")
	}
	qWant := qASnap
	qWant.HasIncompleteOccurrence = true
	qWant.UpdatedAt = qAAfter1.UpdatedAt
	ndAssertQ(t, "assistant 第一次编辑后的问题 A", qWant, qAAfter1)
	ndAssertJobs(t, "assistant 编辑后任务", jobsBefore, ndJobs(t, gdb, conv.ID))

	// 第二次连续编辑：600 rune 完整回答 → hash 再次重算；预览回到 600/false/complete。
	exact600 := strings.Repeat("甲", 600)
	data = d01CallSync(t, svc, d01Key("nd-asst-edit-2"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "assistant", exact600, false, msg1, now.Add(time.Second)),
	})
	if data.Batch.Updated != 1 {
		t.Fatalf("assistant 第二次编辑 updated=%d，期望 1", data.Batch.Updated)
	}
	secondA := ndLoadOcc(t, gdb, occA.ID)
	expected2 := ndExpectedHash(t, gdb, conv.ID, 0, 1)
	if secondA.ContentHash != expected2 || secondA.ContentHash == firstA.ContentHash {
		t.Fatalf("assistant 第二次编辑后 hash=%s，期望 %s（前值 %s）", secondA.ContentHash, expected2, firstA.ContentHash)
	}
	t.Logf("assistant 编辑 seq1 (#2): occA content_hash %s -> %s (expected %s); updated_at %s -> %s",
		firstA.ContentHash, secondA.ContentHash, expected2, firstA.UpdatedAt.Format(time.RFC3339Nano), secondA.UpdatedAt.Format(time.RFC3339Nano))

	wantA2 := snapA
	wantA2.ContentHash = expected2
	wantA2.UpdatedAt = secondA.UpdatedAt
	wantA2.ContentChangedAt = ndTimeStr(secondA.ContentChangedAt)
	wantA2.HasPreview = true
	wantA2.AnswerPreview = exact600
	wantA2.AnswerPreviewCharCount = 600
	wantA2.AnswerPreviewTruncated = false
	wantA2.AnswerStatus = model.AnswerComplete
	ndAssertOcc(t, "assistant 第二次编辑后的片段 A", wantA2, ndSnap(secondA))
	ndAssertOcc(t, "assistant 第二次编辑后的未覆盖片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))

	qAAfter2 := ndQSnap(d01Question(t, gdb, qA.ID))
	if qAAfter2.HasIncompleteOccurrence {
		t.Fatalf("D-01 既有行为：回答恢复完整后 has_incomplete_occurrence 应回到 false")
	}
	qWant2 := qASnap
	qWant2.UpdatedAt = qAAfter2.UpdatedAt
	ndAssertQ(t, "assistant 第二次编辑后的问题 A", qWant2, qAAfter2)
	ndAssertJobs(t, "assistant 第二次编辑后任务", jobsBefore, ndJobs(t, gdb, conv.ID))

	// 连续编辑后 unchanged 重放：hash/updated_at 不再变化。
	snapA2 := ndSnap(secondA)
	data = d01CallSync(t, svc, d01Key("nd-asst-unchanged"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "assistant", exact600, false, msg1, now.Add(2*time.Second)),
	})
	if data.Batch.Unchanged != 1 || data.Batch.Updated != 0 {
		t.Fatalf("assistant 同内容重放应 unchanged: %+v", data.Batch)
	}
	ndAssertOcc(t, "assistant unchanged 重放后片段 A", snapA2, ndSnap(ndLoadOcc(t, gdb, occA.ID)))
	ndAssertOcc(t, "assistant unchanged 重放后片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))
}

// TestND011NonAnswerAssistantEditRecomputesHashOnly 验证 assistant 编辑未命中 answer_message_id：
// 仍重算 content_hash，但预览/状态/问题标记/问题时间/任务全不变。
func TestND011NonAnswerAssistantEditRecomputesHashOnly(t *testing.T) {
	gdb := d01DB(t)
	svc := syncsvc.New(gdb)
	now := time.Now().UTC()
	conv, msgs := d01SeedConversation(t, gdb, "N-D01-1 非代表回答编辑", []d01Msg{
		{model.RoleUser, "问题：Go 接口的 nil 判断"},
		{model.RoleAssistant, "中间过程回答旧内容"},
		{model.RoleUser, "追问：typed nil 为什么不是 nil"},
		{model.RoleAssistant, "最终代表回答旧内容"},
	})
	q, occ := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{0, 3, 3, "Go 接口 nil 判断", true})
	old := ndLoadOcc(t, gdb, occ.ID)
	snap := ndSnap(old)
	qSnap := ndQSnap(d01Question(t, gdb, q.ID))
	jobsBefore := ndJobs(t, gdb, conv.ID)

	data := d01CallSync(t, svc, d01Key("nd-asst-nonanswer"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "assistant", "中间过程回答新内容（非代表回答，且标记不完整）", true, ndPlatformMsgID(conv, 1), now),
	})
	if data.Batch.Updated != 1 || data.Batch.Inserted != 0 {
		t.Fatalf("非代表 assistant 编辑响应不符: %+v", data.Batch)
	}
	got := ndLoadOcc(t, gdb, occ.ID)
	expected := ndExpectedHash(t, gdb, conv.ID, 0, 3)
	if got.ContentHash != expected || got.ContentHash == snap.ContentHash {
		t.Fatalf("非代表 assistant 编辑后 hash=%s，期望 %s（旧 %s）", got.ContentHash, expected, snap.ContentHash)
	}
	t.Logf("assistant 非代表回答编辑 seq1: occ content_hash %s -> %s (expected %s); updated_at %s -> %s",
		snap.ContentHash, got.ContentHash, expected, snap.UpdatedAt.Format(time.RFC3339Nano), got.UpdatedAt.Format(time.RFC3339Nano))

	want := snap
	want.ContentHash = expected
	want.UpdatedAt = got.UpdatedAt
	want.ContentChangedAt = ndTimeStr(got.ContentChangedAt)
	if got.ContentChangedAt == nil || !got.UpdatedAt.After(snap.UpdatedAt) {
		t.Fatalf("非代表 assistant 编辑应写 content_changed_at 并推进 updated_at")
	}
	ndAssertOcc(t, "非代表 assistant 编辑后的片段", want, ndSnap(got))
	// 预览/计数/truncated/状态保持旧回答快照，问题标记与问题行完全不变（D-01 既有语义）。
	if got.AnswerPreview == nil || *got.AnswerPreview != "最终代表回答旧内容" ||
		got.AnswerStatus != model.AnswerComplete || got.AnswerPreviewCharCount != snap.AnswerPreviewCharCount ||
		got.AnswerPreviewTruncated {
		t.Fatalf("非代表 assistant 编辑误改预览/状态")
	}
	ndAssertQ(t, "非代表 assistant 编辑后的问题", qSnap, ndQSnap(d01Question(t, gdb, q.ID)))
	ndAssertJobs(t, "非代表 assistant 编辑后任务", jobsBefore, ndJobs(t, gdb, conv.ID))
}

// TestND011SequentialUserEditsReplayInsertRejected 验证 user 连续两次编辑、同键/异键重放、
// 普通插入与 rejected 批次的边界：只有 updated 路径重算；插入/rejected/unchanged 不改片段 hash 或 updated_at。
func TestND011SequentialUserEditsReplayInsertRejected(t *testing.T) {
	gdb := d01DB(t)
	svc := syncsvc.New(gdb)
	now := time.Now().UTC()
	conv, msgs := d01SeedConversation(t, gdb, "N-D01-1 连续编辑与边界", []d01Msg{
		{model.RoleUser, "旧提问一：Go 的 context 取消"},
		{model.RoleAssistant, "旧回答一：用 WithCancel。"},
		{model.RoleUser, "旧提问二：context 超时"},
		{model.RoleAssistant, "旧回答二：用 WithTimeout。"},
	})
	_, occA := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{0, 1, 1, "Go context 取消", false})
	_, occB := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{2, 3, 3, "Go context 超时", true})
	snapA0, snapB := ndSnap(ndLoadOcc(t, gdb, occA.ID)), ndSnap(ndLoadOcc(t, gdb, occB.ID))
	msg0 := ndPlatformMsgID(conv, 0)

	// 第一次 user 编辑：自动标题问题 → 既有 title_refresh 行为照常 1 条 queued；hash 重算。
	data := d01CallSync(t, svc, d01Key("nd-seq-edit-1"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "第一次编辑：Go 的 context 如何取消子任务", false, msg0, now),
	})
	if data.Batch.Updated != 1 {
		t.Fatalf("第一次 user 编辑 updated=%d", data.Batch.Updated)
	}
	after1 := ndLoadOcc(t, gdb, occA.ID)
	exp1 := ndExpectedHash(t, gdb, conv.ID, 0, 1)
	if after1.ContentHash != exp1 || after1.ContentHash == snapA0.ContentHash {
		t.Fatalf("第一次编辑后 hash=%s，期望 %s", after1.ContentHash, exp1)
	}
	t.Logf("user 连续编辑 seq0 (#1): occA content_hash %s -> %s (expected %s)",
		snapA0.ContentHash, after1.ContentHash, exp1)
	ndAssertOcc(t, "第一次编辑后未覆盖片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))

	jobsAfter1 := ndJobs(t, gdb, conv.ID)
	if len(jobsAfter1) != 1 || jobsAfter1[0].JobType != model.JobTitleRefresh ||
		jobsAfter1[0].Status != model.JobQueued || jobsAfter1[0].FromSeqNo != 0 || jobsAfter1[0].ToSeqNo != 1 {
		t.Fatalf("第一次 user 编辑后应只有既有 title_refresh [0,1] queued，实际: %+v", jobsAfter1)
	}

	// 第二次连续 user 编辑：同一行任务复用不变；hash 再次重算为最新值。
	data = d01CallSync(t, svc, d01Key("nd-seq-edit-2"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "第二次编辑：Go 的 context 取消子任务并释放资源", false, msg0, now.Add(time.Second)),
	})
	if data.Batch.Updated != 1 {
		t.Fatalf("第二次 user 编辑 updated=%d", data.Batch.Updated)
	}
	after2 := ndLoadOcc(t, gdb, occA.ID)
	exp2 := ndExpectedHash(t, gdb, conv.ID, 0, 1)
	if after2.ContentHash != exp2 || after2.ContentHash == after1.ContentHash {
		t.Fatalf("第二次编辑后 hash=%s，期望 %s（前值 %s）", after2.ContentHash, exp2, after1.ContentHash)
	}
	if exp2 == exp1 {
		t.Fatalf("两次不同正文的期望 hash 不应相同")
	}
	t.Logf("user 连续编辑 seq0 (#2): occA content_hash %s -> %s (expected %s); updated_at %s -> %s",
		after1.ContentHash, after2.ContentHash, exp2, after1.UpdatedAt.Format(time.RFC3339Nano), after2.UpdatedAt.Format(time.RFC3339Nano))
	ndAssertOcc(t, "第二次编辑后未覆盖片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))
	ndAssertJobs(t, "第二次编辑后任务", jobsAfter1, ndJobs(t, gdb, conv.ID))

	// 第三次：带幂等键编辑 + 同键同体 replay。先写第三次真实更新，再重放它。
	raw := ndBuildRaw(t, conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "第三次编辑：context 取消与资源释放的完整说明", false, msg0, now.Add(2*time.Second)),
	})
	key := d01Key("nd-seq-edit-3")
	first, err := svc.Sync(context.Background(), 1, key, raw)
	if err != nil {
		t.Fatalf("第三次编辑: %v", err)
	}
	if first.Batch.Updated != 1 {
		t.Fatalf("第三次编辑 updated=%d", first.Batch.Updated)
	}
	after3 := ndLoadOcc(t, gdb, occA.ID)
	exp3 := ndExpectedHash(t, gdb, conv.ID, 0, 1)
	if after3.ContentHash != exp3 || after3.ContentHash == after2.ContentHash {
		t.Fatalf("第三次编辑后 hash=%s，期望 %s（前值 %s）", after3.ContentHash, exp3, after2.ContentHash)
	}
	replay, err := svc.Sync(context.Background(), 1, key, raw)
	if err != nil {
		t.Fatalf("同键重放: %v", err)
	}
	if !replay.IdempotentReplay {
		t.Fatalf("同键重放应标记 idempotent_replay=true")
	}
	ndAssertOcc(t, "同键重放后片段 A", ndSnap(after3), ndSnap(ndLoadOcc(t, gdb, occA.ID)))
	ndAssertOcc(t, "同键重放后片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))
	ndAssertJobs(t, "同键重放后任务", jobsAfter1, ndJobs(t, gdb, conv.ID))

	// 异键同内容 unchanged：不写片段、不写任务。
	data = d01CallSync(t, svc, d01Key("nd-seq-unchanged"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "第三次编辑：context 取消与资源释放的完整说明", false, msg0, now.Add(3*time.Second)),
	})
	if data.Batch.Unchanged != 1 || data.Batch.Updated != 0 {
		t.Fatalf("同内容新键应 unchanged: %+v", data.Batch)
	}
	ndAssertOcc(t, "unchanged 后片段 A", ndSnap(after3), ndSnap(ndLoadOcc(t, gdb, occA.ID)))
	ndAssertOcc(t, "unchanged 后片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))
	ndAssertJobs(t, "unchanged 后任务", jobsAfter1, ndJobs(t, gdb, conv.ID))

	// 普通插入两条新消息（seq 4、5）：只建既有 split 任务；已有两个片段（hash/updated_at）完全不变。
	data = d01CallSync(t, svc, d01Key("nd-seq-insert"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "新提问三：Go 的 errgroup 怎么用", false, conv.PlatformConversationID+"-new-0", now.Add(4*time.Second)),
		d01SyncMsg(1, "assistant", "新回答三：用 errgroup.WithContext 并发并收集首个错误。", false, conv.PlatformConversationID+"-new-1", now.Add(5*time.Second)),
	})
	if data.Batch.Inserted != 2 || data.Batch.Updated != 0 {
		t.Fatalf("插入响应不符: %+v", data.Batch)
	}
	ndAssertOcc(t, "插入后片段 A（未覆盖新 seq）", ndSnap(after3), ndSnap(ndLoadOcc(t, gdb, occA.ID)))
	ndAssertOcc(t, "插入后片段 B（未覆盖新 seq）", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))
	jobsAfterInsert := ndJobs(t, gdb, conv.ID)
	if len(jobsAfterInsert) != 2 {
		t.Fatalf("插入后应新增 1 条 split 任务（共 2 条），实际 %d", len(jobsAfterInsert))
	}
	var splitCount, titleCount int
	for _, j := range jobsAfterInsert {
		switch j.JobType {
		case model.JobSplit:
			splitCount++
		case model.JobTitleRefresh:
			titleCount++
			if j.ID != jobsAfter1[0].ID {
				t.Fatalf("普通插入不应改动既有 title_refresh 行: %+v", j)
			}
		}
	}
	if splitCount != 1 || titleCount != 1 {
		t.Fatalf("插入后任务类型分布不符: split=%d title_refresh=%d", splitCount, titleCount)
	}

	// rejected 批次（正文全空白）：仅 rejected，不触发重算，不写片段/任务。
	badRaw := ndBuildRaw(t, conv, []dto.SyncMessage{
		{
			ClientIndex: 0, Role: "user", Content: "   ", ContentFormat: "markdown",
			CollectedAt: now.Format(time.RFC3339),
		},
	})
	rejData, err := svc.Sync(context.Background(), 1, d01Key("nd-seq-rejected"), badRaw)
	if err != nil {
		t.Fatalf("rejected 同步不应返回错误: %v", err)
	}
	if rejData.Batch.Rejected != 1 || rejData.Batch.Inserted != 0 || rejData.Batch.Updated != 0 || rejData.Batch.Unchanged != 0 {
		t.Fatalf("rejected 批次计数不符: %+v", rejData.Batch)
	}
	ndAssertOcc(t, "rejected 后片段 A", ndSnap(after3), ndSnap(ndLoadOcc(t, gdb, occA.ID)))
	ndAssertOcc(t, "rejected 后片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))
	ndAssertJobs(t, "rejected 后任务", jobsAfterInsert, ndJobs(t, gdb, conv.ID))
}

// TestND011EmptyMessageHashFallsBackToContent 验证某条消息 content_hash 为空时，
// 片段重算按 sha256(原始 content) 回退（而非规范化的 content_hash）。
func TestND011EmptyMessageHashFallsBackToContent(t *testing.T) {
	gdb := d01DB(t)
	svc := syncsvc.New(gdb)
	now := time.Now().UTC()
	rawAssistant := "  回答一：保留原始空白与换行  \r\n\r\n"
	conv, msgs := d01SeedConversation(t, gdb, "N-D01-1 空 content_hash 回退", []d01Msg{
		{model.RoleUser, "问题一：Go 的 sync.Once 如何保证只执行一次"},
		{model.RoleAssistant, rawAssistant},
		{model.RoleUser, "追问二：sync.Once 失败会重试吗"},
		{model.RoleAssistant, "回答二：不会，Done 之后不再执行。"},
	})
	if err := gdb.Model(&model.Message{}).Where("id = ?", msgs[1].ID).UpdateColumn("content_hash", "").Error; err != nil {
		t.Fatalf("清空消息 content_hash: %v", err)
	}
	msgs[1].ContentHash = "" // 内存行与库一致，种子片段按回退口径计算
	normDiff := hashx.SHA256Hex(textnorm.Normalize(rawAssistant))
	rawPart := hashx.SHA256Hex(rawAssistant)
	if normDiff == rawPart {
		t.Fatalf("测试数据前提不成立：规范化前后哈希不应相同")
	}
	_, occA := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{0, 1, 1, "sync.Once 执行一次", true})
	_, occB := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{2, 3, 3, "sync.Once 失败重试", true})
	snapB := ndSnap(ndLoadOcc(t, gdb, occB.ID))

	seedA := ndLoadOcc(t, gdb, occA.ID)
	wantSeed := hashx.SHA256Hex(msgs[0].ContentHash + rawPart)
	if seedA.ContentHash != wantSeed {
		t.Fatalf("种子片段 A 应使用 sha256(原始 content) 回退: got=%s want=%s", seedA.ContentHash, wantSeed)
	}

	// 编辑 seq0（user）：msg1 仍无 content_hash → 重算必须继续使用原始 content 的回退值。
	data := d01CallSync(t, svc, d01Key("nd-fallback-user-edit"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "user", "编辑后的问题一：sync.Once 如何保证并发安全", false, ndPlatformMsgID(conv, 0), now),
	})
	if data.Batch.Updated != 1 {
		t.Fatalf("user 编辑 updated=%d", data.Batch.Updated)
	}
	var m0, m1 model.Message
	gdb.Where("id = ?", msgs[0].ID).Take(&m0)
	gdb.Where("id = ?", msgs[1].ID).Take(&m1)
	if m1.ContentHash != "" {
		t.Fatalf("未编辑消息 msg1 的 content_hash 不应被回填: %q", m1.ContentHash)
	}
	wantA := hashx.SHA256Hex(m0.ContentHash + rawPart)
	gotA := ndLoadOcc(t, gdb, occA.ID)
	if gotA.ContentHash != wantA {
		t.Fatalf("回退口径重算不符: got=%s want=%s", gotA.ContentHash, wantA)
	}
	// 若错误地使用规范化哈希拼接，会得到不同结果，证明回退分支确实生效。
	wrongIfNormalized := hashx.SHA256Hex(m0.ContentHash + normDiff)
	if wrongIfNormalized == wantA {
		t.Fatalf("测试前提失效：归一化与原始回退结果不应相同")
	}
	t.Logf("空 content_hash 回退 seq0 编辑: occA content_hash %s -> %s (expected %s)", seedA.ContentHash, gotA.ContentHash, wantA)
	ndAssertOcc(t, "回退场景未覆盖片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))

	// 再编辑 seq1（assistant）：UpdateContent 写入新 content_hash 后，重算改用新哈希而非旧回退值。
	data = d01CallSync(t, svc, d01Key("nd-fallback-asst-edit"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "assistant", "编辑后的回答一：sync.Once 内部用原子状态与互斥锁", false, ndPlatformMsgID(conv, 1), now.Add(time.Second)),
	})
	if data.Batch.Updated != 1 {
		t.Fatalf("assistant 编辑 updated=%d", data.Batch.Updated)
	}
	gdb.Where("id = ?", msgs[1].ID).Take(&m1)
	if m1.ContentHash == "" {
		t.Fatalf("被编辑消息 msg1 应写入新 content_hash")
	}
	wantA2 := hashx.SHA256Hex(m0.ContentHash + m1.ContentHash)
	gotA2 := ndLoadOcc(t, gdb, occA.ID)
	if gotA2.ContentHash != wantA2 || gotA2.ContentHash == gotA.ContentHash {
		t.Fatalf("编辑空哈希消息后重算不符: got=%s want=%s prev=%s", gotA2.ContentHash, wantA2, gotA.ContentHash)
	}
	t.Logf("空 content_hash 消息被编辑 seq1: occA content_hash %s -> %s (expected %s)", gotA.ContentHash, gotA2.ContentHash, wantA2)
	ndAssertOcc(t, "回退场景第二次编辑后未覆盖片段 B", snapB, ndSnap(ndLoadOcc(t, gdb, occB.ID)))
}

// TestND011AllCoveringOccurrencesUpdated 验证同一条消息被多个片段区间覆盖时，
// 所有覆盖该 seq 的片段都按各自区间重算（与 TouchContentChanged 同一集合）。
func TestND011AllCoveringOccurrencesUpdated(t *testing.T) {
	gdb := d01DB(t)
	svc := syncsvc.New(gdb)
	now := time.Now().UTC()
	conv, msgs := d01SeedConversation(t, gdb, "N-D01-1 多片段覆盖", []d01Msg{
		{model.RoleUser, "问题：Go 的 map 并发读写"},
		{model.RoleAssistant, "回答一：并发读写会触发运行时致命错误。"},
		{model.RoleUser, "追问：sync.Map 适合什么场景"},
		{model.RoleAssistant, "回答二：读多写少且键集合稳定的场景。"},
	})
	// occ1=[0,1] 代表回答 seq1；occ2=[1,3] 代表回答 seq3；两者都覆盖 seq1。
	_, occ1 := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{0, 1, 1, "Go map 并发读写", true})
	_, occ2 := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{1, 3, 3, "sync.Map 适用场景", true})
	before1, before2 := ndLoadOcc(t, gdb, occ1.ID), ndLoadOcc(t, gdb, occ2.ID)
	preview2 := *before2.AnswerPreview

	data := d01CallSync(t, svc, d01Key("nd-overlap-asst"), conv, []dto.SyncMessage{
		d01SyncMsg(0, "assistant", "回答一（重写）：并发读写 map 会触发 fatal error，需加锁或用 sync.Map。", false, ndPlatformMsgID(conv, 1), now),
	})
	if data.Batch.Updated != 1 {
		t.Fatalf("assistant 编辑 updated=%d", data.Batch.Updated)
	}
	after1, after2 := ndLoadOcc(t, gdb, occ1.ID), ndLoadOcc(t, gdb, occ2.ID)
	exp1 := ndExpectedHash(t, gdb, conv.ID, 0, 1)
	exp2 := ndExpectedHash(t, gdb, conv.ID, 1, 3)
	if after1.ContentHash != exp1 || after1.ContentHash == before1.ContentHash {
		t.Fatalf("occ1 hash=%s，期望 %s（旧 %s）", after1.ContentHash, exp1, before1.ContentHash)
	}
	if after2.ContentHash != exp2 || after2.ContentHash == before2.ContentHash {
		t.Fatalf("occ2 hash=%s，期望 %s（旧 %s）", after2.ContentHash, exp2, before2.ContentHash)
	}
	if exp1 == exp2 {
		t.Fatalf("两个区间的期望哈希不应相同")
	}
	t.Logf("多片段覆盖 seq1 编辑: occ1 %s -> %s; occ2 %s -> %s", before1.ContentHash, after1.ContentHash, before2.ContentHash, after2.ContentHash)
	// occ1 命中 answer_message_id：预览按 D-01 既有行为刷新；其余字段仅 hash/updated_at/content_changed_at 变化。
	newText := "回答一（重写）：并发读写 map 会触发 fatal error，需加锁或用 sync.Map。"
	want1 := ndSnap(before1)
	want1.ContentHash = exp1
	want1.UpdatedAt = after1.UpdatedAt
	want1.ContentChangedAt = ndTimeStr(after1.ContentChangedAt)
	want1.AnswerPreview = newText
	want1.AnswerPreviewCharCount = uint32(len([]rune(newText)))
	ndAssertOcc(t, "多片段覆盖中的代表回答片段 occ1", want1, ndSnap(after1))
	// occ2 未命中 answer_message_id：只允许 hash/updated_at/content_changed_at 变化，预览保持旧回答。
	want2 := ndSnap(before2)
	want2.ContentHash = exp2
	want2.UpdatedAt = after2.UpdatedAt
	want2.ContentChangedAt = ndTimeStr(after2.ContentChangedAt)
	ndAssertOcc(t, "多片段覆盖中的非代表回答片段 occ2", want2, ndSnap(after2))
	if after2.AnswerPreview == nil || *after2.AnswerPreview != preview2 {
		t.Fatalf("occ2 预览不应变化")
	}
}

// TestND011HashUnchangedSkipsWrite 直接调用仓库方法验证：
// 片段当前 hash 已等于重算值时返回 0 且不写库（updated_at 不变）；变化时只更新 content_hash/updated_at。
func TestND011HashUnchangedSkipsWrite(t *testing.T) {
	gdb := d01DB(t)
	repo := occurrence.New(gdb)
	conv, msgs := d01SeedConversation(t, gdb, "N-D01-1 hash 未变不写库", []d01Msg{
		{model.RoleUser, "问题：Go 的 time.Ticker 怎么停"},
		{model.RoleAssistant, "回答：调用 Ticker.Stop。"},
	})
	_, occ := ndSeedOccurrence(t, gdb, conv, msgs, ndOccSpec{0, 1, 1, "time.Ticker 停止", true})
	before := ndLoadOcc(t, gdb, occ.ID)

	// 未改任何消息：重算值等于现值 → 不写库。
	n, err := repo.RefreshContentHashesBySeq(context.Background(), conv.ID, 0, time.Now().UTC())
	if err != nil {
		t.Fatalf("RefreshContentHashesBySeq: %v", err)
	}
	if n != 0 {
		t.Fatalf("hash 未变化时应更新 0 行，实际 %d", n)
	}
	same := ndLoadOcc(t, gdb, occ.ID)
	ndAssertOcc(t, "hash 未变时整行不变", ndSnap(before), ndSnap(same))

	// 模拟正文已更新（只改消息行）：重算 → 1 行更新，且只动 content_hash 与 updated_at。
	newContent := "问题：Go 的 time.Ticker 停止后还需要 drain 吗"
	newHash := hashx.SHA256Hex(textnorm.Normalize(newContent))
	if err := gdb.Model(&model.Message{}).Where("id = ?", msgs[0].ID).Updates(map[string]any{
		"content": newContent, "content_hash": newHash,
	}).Error; err != nil {
		t.Fatalf("模拟消息正文更新: %v", err)
	}
	t0 := time.Now().UTC()
	n, err = repo.RefreshContentHashesBySeq(context.Background(), conv.ID, 0, t0)
	if err != nil {
		t.Fatalf("RefreshContentHashesBySeq(变化): %v", err)
	}
	if n != 1 {
		t.Fatalf("hash 变化时应更新 1 行，实际 %d", n)
	}
	changed := ndLoadOcc(t, gdb, occ.ID)
	exp := ndExpectedHash(t, gdb, conv.ID, 0, 1)
	if changed.ContentHash != exp {
		t.Fatalf("hash=%s，期望 %s", changed.ContentHash, exp)
	}
	want := ndSnap(before)
	want.ContentHash = exp
	want.UpdatedAt = changed.UpdatedAt
	ndAssertOcc(t, "hash 变化时只更新 content_hash/updated_at", want, ndSnap(changed))
	if changed.UpdatedAt.Before(t0.Add(-50*time.Millisecond)) || changed.UpdatedAt.After(t0.Add(50*time.Millisecond)) {
		t.Fatalf("updated_at 应使用调用方传入的 now: got=%v now=%v", changed.UpdatedAt, t0)
	}
	t.Logf("仓库直调: hash 未变 updated=0 updated_at=%s; 变更后 updated=1 hash %s -> %s updated_at %s -> %s",
		before.UpdatedAt.Format(time.RFC3339Nano), before.ContentHash, changed.ContentHash,
		before.UpdatedAt.Format(time.RFC3339Nano), changed.UpdatedAt.Format(time.RFC3339Nano))

	// 再次重算（值已一致）：不写库，updated_at 不被推进。
	t1 := time.Now().UTC().Add(5 * time.Second)
	n, err = repo.RefreshContentHashesBySeq(context.Background(), conv.ID, 0, t1)
	if err != nil {
		t.Fatalf("RefreshContentHashesBySeq(第二次): %v", err)
	}
	if n != 0 {
		t.Fatalf("hash 已一致时再次重算应更新 0 行，实际 %d", n)
	}
	again := ndLoadOcc(t, gdb, occ.ID)
	ndAssertOcc(t, "再次重算不写库", ndSnap(changed), ndSnap(again))
}
