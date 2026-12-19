package orchestrator

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/ai"
)

type fixture struct {
	ConversationID int64  `json:"conversation_id"`
	Title          string `json:"title"`
	Messages       []struct {
		SeqNo   int    `json:"seq_no"`
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

func loadFixture(t *testing.T) fixture {
	t.Helper()
	raw, err := os.ReadFile("../testdata/conversation_20.json")
	if err != nil {
		t.Fatalf("读取夹具: %v", err)
	}
	var f fixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("解析夹具: %v", err)
	}
	if len(f.Messages) != 20 {
		t.Fatalf("夹具应为 20 条消息，实际 %d", len(f.Messages))
	}
	return f
}

func (f fixture) msgs() []ai.Msg {
	out := make([]ai.Msg, 0, len(f.Messages))
	for _, m := range f.Messages {
		out = append(out, ai.Msg{SeqNo: m.SeqNo, Role: m.Role, Content: m.Content})
	}
	return out
}

func TestMockSplitTwentyMessages(t *testing.T) {
	f := loadFixture(t)
	pipeline := NewMockPipeline()
	req := ai.SplitRequest{
		ConversationID:    f.ConversationID,
		ConversationTitle: f.Title,
		FromSeqNo:         0,
		Messages:          f.msgs(),
		MaxSegments:       40,
	}

	result, err := pipeline.Split(context.Background(), req)
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	if len(result.Segments) != 4 {
		t.Fatalf("期望 4 个片段，实际 %d: %+v", len(result.Segments), result.Segments)
	}
	if result.Segments[0].StartSeqNo != 0 {
		t.Fatalf("首段应从 0 开始，实际 %d", result.Segments[0].StartSeqNo)
	}
	if result.Segments[len(result.Segments)-1].EndSeqNo != 19 {
		t.Fatalf("末段应覆盖 19，实际 %d", result.Segments[len(result.Segments)-1].EndSeqNo)
	}

	roles := make(map[int]string, len(f.Messages))
	for _, m := range f.Messages {
		roles[m.SeqNo] = m.Role
	}
	for i, seg := range result.Segments {
		if i > 0 {
			prev := result.Segments[i-1]
			if prev.EndSeqNo+1 != seg.StartSeqNo {
				t.Fatalf("片段 %d 与上一段不连续: %d -> %d", i, prev.EndSeqNo, seg.StartSeqNo)
			}
		}
		if roles[seg.StartSeqNo] != ai.RoleUser {
			t.Fatalf("片段 %d 起点 %d 不是 user", i, seg.StartSeqNo)
		}
		if seg.AnchorUserSeqNo != seg.StartSeqNo {
			t.Fatalf("片段 %d anchor 未归一化", i)
		}
		if seg.AnswerSeqNo != -1 && roles[seg.AnswerSeqNo] != ai.RoleAssistant {
			t.Fatalf("片段 %d 的 answer 不是 assistant", i)
		}
	}
	if result.Meta.Provider != "mock" || result.Meta.PromptVersion == "" || result.Meta.SkillVersion == "" {
		t.Fatalf("Meta 缺少版本信息: %+v", result.Meta)
	}
}

func TestMockSplitDeterministic(t *testing.T) {
	f := loadFixture(t)
	req := ai.SplitRequest{Messages: f.msgs(), MaxSegments: 40}

	first, err := NewMockPipeline().Split(context.Background(), req)
	if err != nil {
		t.Fatalf("第一次 Split: %v", err)
	}
	second, err := NewMockPipeline().Split(context.Background(), req)
	if err != nil {
		t.Fatalf("第二次 Split: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("Mock 输出不可复现\nfirst=%+v\nsecond=%+v", first, second)
	}
}

func TestMockSplitSingleWindow(t *testing.T) {
	f := loadFixture(t)
	windows, err := BuildWindows(f.msgs(), DefaultChunkOptions())
	if err != nil {
		t.Fatalf("BuildWindows: %v", err)
	}
	if len(windows) != 1 {
		t.Fatalf("20 条消息应在 1 个窗口内，实际 %d", len(windows))
	}
	if _, err := NewMockPipeline().Split(context.Background(), windows[0].ToSplitRequest(f.ConversationID, f.Title, nil)); err != nil {
		t.Fatalf("窗口拆分失败: %v", err)
	}
}

// R-05：单条消息窗口经 Mock 全链路也必须可拆分，不再触发 V12。
func TestMockSplitSingleMessage(t *testing.T) {
	req := ai.SplitRequest{
		Messages: []ai.Msg{{SeqNo: 0, Role: ai.RoleUser, Content: "只有一个问题要问"}},
	}
	result, err := NewMockPipeline().Split(context.Background(), req)
	if err != nil {
		t.Fatalf("单条消息窗口拆分失败: %v", err)
	}
	if len(result.Segments) != 1 {
		t.Fatalf("期望 1 个片段，实际 %d", len(result.Segments))
	}
	seg := result.Segments[0]
	if seg.StartSeqNo != 0 || seg.EndSeqNo != 0 || seg.AnswerSeqNo != -1 {
		t.Fatalf("单条消息片段不符合预期: %+v", seg)
	}
}

func TestMockMatch(t *testing.T) {
	pipeline := NewMockPipeline()
	candidates := []ai.MatchCandidate{
		{QuestionID: 12, Title: "Gin 中间件 Next 与 Abort 的执行差异", Keywords: []string{"gin", "中间件", "next", "abort"}},
		{QuestionID: 27, Title: "Gin 中间件 JWT 鉴权", Keywords: []string{"gin", "jwt", "鉴权"}},
	}

	same, err := pipeline.Match(context.Background(), ai.MatchRequest{
		QuestionText: "Gin 中间件 Next 和 Abort 有什么区别",
		Candidates:   candidates,
	})
	if err != nil {
		t.Fatalf("Match: %v", err)
	}
	if same.Verdict != ai.VerdictSame || same.TargetQuestionID != 12 || same.Score < 0.8 {
		t.Fatalf("同题判定不符合预期: %+v", same)
	}

	none, err := pipeline.Match(context.Background(), ai.MatchRequest{QuestionText: "Docker 时区怎么配置"})
	if err != nil {
		t.Fatalf("Match 空候选: %v", err)
	}
	if none.Verdict != ai.VerdictDifferent || none.TargetQuestionID != 0 {
		t.Fatalf("空候选应为 different: %+v", none)
	}
}

func TestMockEnrich(t *testing.T) {
	pipeline := NewMockPipeline()
	req := ai.PipelineRequest{
		Segments: []ai.SegmentView{
			{
				Segment:      ai.Segment{StartSeqNo: 0, EndSeqNo: 2, TitleHint: "中间件执行差异", Confidence: 0.9},
				QuestionText: "Gin 中间件里 Next 和 Abort 有什么区别？",
				AnswerText:   "Next 把控制权交给后续处理器；Abort 立即终止后续处理器。",
			},
		},
	}
	result, err := pipeline.Enrich(context.Background(), req)
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if len(result.Segments) != 1 {
		t.Fatalf("期望 1 项，实际 %d", len(result.Segments))
	}
	item := result.Segments[0]
	if item.Title != "中间件执行差异" {
		t.Fatalf("标题不符合预期: %q", item.Title)
	}
	if item.TitleFallback {
		t.Fatalf("有 title_hint 时不应走兜底")
	}
	if item.Summary == "" || len([]rune(item.Summary)) > 200 {
		t.Fatalf("摘要不合规: %q", item.Summary)
	}
	if len(item.Keywords) < 3 {
		t.Fatalf("关键词少于 3 个: %v", item.Keywords)
	}
}
