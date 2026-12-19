package orchestrator

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/provider"
	"github.com/ai-conversation-lens/backend/internal/ai/skill"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func enrichView() ai.SegmentView {
	return ai.SegmentView{
		Segment: ai.Segment{
			StartSeqNo:      0,
			EndSeqNo:        2,
			AnchorUserSeqNo: 0,
			AnswerSeqNo:     2,
			Confidence:      0.9,
			TopicKey:        "go-generics",
			Intent:          ai.IntentCompare,
			TitleHint:       "Go 泛型类型约束",
		},
		QuestionText: "Go 泛型里 comparable 和 any 有什么区别？",
		AnswerText:   "any 不保证可比较，comparable 才允许使用 ==",
	}
}

func enrichTree() []ai.CategoryNode {
	return []ai.CategoryNode{
		{ID: 1, Name: "编程开发", Level: 1},
		{ID: 10, Name: "Go", ParentID: 1, Level: 2},
		{ID: 2, Name: "数据库", Level: 1},
		{ID: 9, Name: "未分类", Level: 1, IsSystem: true},
	}
}

func TestMockEnrichNormal(t *testing.T) {
	req := ai.PipelineRequest{
		Segments:     []ai.SegmentView{enrichView()},
		CategoryTree: enrichTree(),
		Budget:       ai.Budget{MaxNewCategories: 3},
	}
	p := NewMockPipeline()
	result, err := p.Enrich(context.Background(), req)
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	item := result.Segments[0]
	if item.TitleFallback {
		t.Fatalf("正常标题不应走兜底: %+v", item)
	}
	if len(item.CategoryIDs) != 1 || item.CategoryIDs[0] != 10 {
		t.Fatalf("目录命中不符合预期: %v", item.CategoryIDs)
	}
	if len(item.NewCategories) != 0 {
		t.Fatalf("不应新建目录: %+v", item.NewCategories)
	}
	if n := utf8.RuneCountInString(item.Title); n < 4 || n > 40 {
		t.Fatalf("标题长度 %d", n)
	}
	if item.Summary == "" || utf8.RuneCountInString(item.Summary) > 200 {
		t.Fatalf("摘要不合规: %q", item.Summary)
	}
	if len(item.Keywords) < 3 || len(item.Keywords) > 8 {
		t.Fatalf("关键词数量: %v", item.Keywords)
	}

	again, err := NewMockPipeline().Enrich(context.Background(), req)
	if err != nil {
		t.Fatalf("第二次 Enrich: %v", err)
	}
	if !reflect.DeepEqual(result, again) {
		t.Fatalf("Mock Enrich 不可复现\nfirst=%+v\nsecond=%+v", result, again)
	}
}

func TestMockEnrichTitleFallback(t *testing.T) {
	view := enrichView()
	view.Segment.TitleHint = ""
	view.QuestionText = "帮我看看 Go 泛型里 comparable 为什么不能直接用？"
	req := ai.PipelineRequest{
		Segments:     []ai.SegmentView{view},
		CategoryTree: enrichTree(),
	}
	result, err := NewMockPipeline().Enrich(context.Background(), req)
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	item := result.Segments[0]
	if !item.TitleFallback {
		t.Fatalf("空标题应走兜底: %+v", item)
	}
	if n := utf8.RuneCountInString(item.Title); n < 4 || n > 40 {
		t.Fatalf("兜底标题长度 %d: %q", n, item.Title)
	}
	if strings.ContainsAny(item.Title, "?？") || strings.HasPrefix(item.Title, "帮我") {
		t.Fatalf("兜底标题仍含问号或禁首词: %q", item.Title)
	}
	if result.Meta.Normalized == 0 {
		t.Fatalf("应记录归一化次数")
	}
}

func TestMockEnrichCategoryMiss(t *testing.T) {
	req := ai.PipelineRequest{
		Segments: []ai.SegmentView{enrichView()},
		CategoryTree: []ai.CategoryNode{
			{ID: 2, Name: "数据库", Level: 1},
			{ID: 9, Name: "未分类", Level: 1, IsSystem: true},
		},
	}
	result, err := NewMockPipeline().Enrich(context.Background(), req)
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	item := result.Segments[0]
	if len(item.CategoryIDs) != 0 {
		t.Fatalf("未命中应返回空目录，实际 %v", item.CategoryIDs)
	}
	if len(item.NewCategories) != 0 {
		t.Fatalf("未命中不应自行新建目录: %+v", item.NewCategories)
	}
}

func TestMockEnrichOverlongTitle(t *testing.T) {
	view := enrichView()
	view.Segment.TitleHint = strings.Repeat("超长标题", 20)
	req := ai.PipelineRequest{
		Segments:     []ai.SegmentView{view},
		CategoryTree: enrichTree(),
	}
	result, err := NewMockPipeline().Enrich(context.Background(), req)
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	item := result.Segments[0]
	if n := utf8.RuneCountInString(item.Title); n > 40 || n < 4 {
		t.Fatalf("超长标题未截断到 4~40: %d %q", n, item.Title)
	}
	if item.TitleFallback {
		t.Fatalf("截断可修正时不应走兜底: %+v", item)
	}
	if result.Meta.Normalized == 0 {
		t.Fatalf("应记录截断归一化次数")
	}
}

func TestEnrichPipelineRejectsIllegalCategory(t *testing.T) {
	root, ok := skill.FindRoot(".")
	if !ok {
		t.Fatalf("找不到 skills 目录")
	}
	skillFile, err := skill.Load(filepath.Join(root, "conversation-enrichment"))
	if err != nil {
		t.Fatalf("加载 enrich 技能: %v", err)
	}

	raw, err := json.Marshal(map[string]any{
		"schema_version": "1.0",
		"items": []any{map[string]any{
			"segment_index": 0,
			"title":         "Go 泛型类型约束",
			"keywords":      []string{"go", "泛型", "comparable"},
			"summary":       "对比 comparable 与 any 的约束差异。",
			"intent":        "compare",
			"category_ids":  []int{999},
			"confidence":    0.82,
		}},
	})
	if err != nil {
		t.Fatalf("构造模型输出: %v", err)
	}

	mock := provider.NewMock()
	mock.Script(provider.KindEnrich, string(raw))
	p := NewEnrichPipeline(mock, skillFile)
	_, err = p.Enrich(context.Background(), ai.PipelineRequest{
		Segments:     []ai.SegmentView{enrichView()},
		CategoryTree: enrichTree(),
	})
	if !apperr.Is(err, apperr.CodeSplitInvalid) {
		t.Fatalf("非法目录期望 40004，实际 %v", err)
	}
	if mock.CallCount() != 1 {
		t.Fatalf("应只调用一次 Mock Provider，实际 %d", mock.CallCount())
	}
}

func TestEnrichPipelineValid(t *testing.T) {
	root, ok := skill.FindRoot(".")
	if !ok {
		t.Fatalf("找不到 skills 目录")
	}
	skillFile, err := skill.Load(filepath.Join(root, "conversation-enrichment"))
	if err != nil {
		t.Fatalf("加载 enrich 技能: %v", err)
	}

	raw, _ := json.Marshal(map[string]any{
		"schema_version": "1.0",
		"items": []any{map[string]any{
			"segment_index": 0,
			"title":         "Go 泛型类型约束",
			"keywords":      []string{"go", "泛型", "comparable"},
			"summary":       "对比 comparable 与 any 的约束差异。",
			"intent":        "compare",
			"category_ids":  []int{10},
			"confidence":    0.82,
		}},
	})
	mock := provider.NewMock()
	mock.Script(provider.KindEnrich, string(raw))
	result, err := NewEnrichPipeline(mock, skillFile).Enrich(context.Background(), ai.PipelineRequest{
		Segments:     []ai.SegmentView{enrichView()},
		CategoryTree: enrichTree(),
	})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if result.Meta.Provider != "mock" || result.Meta.PromptVersion == "" || result.Meta.SkillVersion == "" {
		t.Fatalf("Meta 不完整: %+v", result.Meta)
	}
	if len(result.Segments) != 1 || len(result.Segments[0].CategoryIDs) != 1 || result.Segments[0].CategoryIDs[0] != 10 {
		t.Fatalf("结果不符合预期: %+v", result.Segments)
	}
}

type goldRoom struct {
	ConversationTitle string `json:"conversation_title"`
	Messages          []struct {
		SeqNo   int    `json:"seq_no"`
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

func goldMessages(t *testing.T) []ai.Msg {
	t.Helper()
	raw, err := os.ReadFile("../../../../testdata/gold/rooms/G-01.json")
	if err != nil {
		t.Fatalf("读取 G-01: %v", err)
	}
	var room goldRoom
	if err := json.Unmarshal(raw, &room); err != nil {
		t.Fatalf("解析 G-01: %v", err)
	}
	out := make([]ai.Msg, 0, len(room.Messages))
	for _, m := range room.Messages {
		out = append(out, ai.Msg{SeqNo: m.SeqNo, Role: m.Role, Content: m.Content})
	}
	if len(out) != 12 {
		t.Fatalf("G-01 应为 12 条消息，实际 %d", len(out))
	}
	return out
}

func TestMockEnrichGoldG01(t *testing.T) {
	messages := goldMessages(t)
	windows, err := BuildWindows(messages, DefaultChunkOptions())
	if err != nil {
		t.Fatalf("BuildWindows: %v", err)
	}
	if len(windows) != 1 {
		t.Fatalf("G-01 应在 1 个窗口内，实际 %d", len(windows))
	}
	split, err := NewMockPipeline().Split(context.Background(), windows[0].ToSplitRequest(1, "Go 泛型类型约束（构造会话）", nil))
	if err != nil {
		t.Fatalf("Split: %v", err)
	}

	bySeq := make(map[int]ai.Msg, len(messages))
	for _, m := range messages {
		bySeq[m.SeqNo] = m
	}
	views := make([]ai.SegmentView, 0, len(split.Segments))
	for _, seg := range split.Segments {
		question := ""
		if m, ok := bySeq[seg.StartSeqNo]; ok {
			question = m.Content
		}
		answer := ""
		if seg.AnswerSeqNo >= 0 {
			if m, ok := bySeq[seg.AnswerSeqNo]; ok {
				answer = m.Content
			}
		}
		views = append(views, ai.SegmentView{Segment: seg, QuestionText: question, AnswerText: answer})
	}

	tree := []ai.CategoryNode{
		{ID: 1, Name: "编程开发", Level: 1},
		{ID: 10, Name: "Go", ParentID: 1, Level: 2},
		{ID: 2, Name: "数据库", Level: 1},
		{ID: 3, Name: "AI 与模型", Level: 1},
		{ID: 4, Name: "工具与环境", Level: 1},
		{ID: 5, Name: "学习与文档", Level: 1},
		{ID: 6, Name: "工作与项目", Level: 1},
		{ID: 7, Name: "生活与其他", Level: 1},
		{ID: 8, Name: "阅读与写作", Level: 1},
		{ID: 9, Name: "未分类", Level: 1, IsSystem: true},
	}
	req := ai.PipelineRequest{
		UserID:       1,
		Segments:     views,
		CategoryTree: tree,
		Budget:       ai.Budget{MaxNewCategories: 3},
	}

	result, err := NewMockPipeline().Enrich(context.Background(), req)
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if len(result.Segments) != len(views) {
		t.Fatalf("结果数 %d，片段数 %d", len(result.Segments), len(views))
	}
	valid := make(map[int64]bool, len(tree))
	for _, node := range tree {
		valid[node.ID] = true
	}
	for i, item := range result.Segments {
		if n := utf8.RuneCountInString(item.Title); n < 4 || n > 40 {
			t.Fatalf("片段 %d 标题长度 %d: %q", i, n, item.Title)
		}
		if n := utf8.RuneCountInString(item.Summary); n > 200 {
			t.Fatalf("片段 %d 摘要长度 %d", i, n)
		}
		if len(item.CategoryIDs) > 2 {
			t.Fatalf("片段 %d 目录数 %d", i, len(item.CategoryIDs))
		}
		for _, id := range item.CategoryIDs {
			if !valid[id] {
				t.Fatalf("片段 %d 目录 %d 不在树内", i, id)
			}
		}
		if len(item.Keywords) < 3 || len(item.Keywords) > 8 {
			t.Fatalf("片段 %d 关键词数量 %d", i, len(item.Keywords))
		}
		t.Logf("片段 %d seq[%d-%d] 标题=%q 摘要=%d 目录=%v",
			i, item.Segment.StartSeqNo, item.Segment.EndSeqNo, item.Title,
			utf8.RuneCountInString(item.Summary), item.CategoryIDs)
	}

	again, err := NewMockPipeline().Enrich(context.Background(), req)
	if err != nil {
		t.Fatalf("第二次 Enrich: %v", err)
	}
	if !reflect.DeepEqual(result, again) {
		t.Fatalf("G-01 Mock Enrich 不可复现")
	}
}
