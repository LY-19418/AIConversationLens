package schema_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/schema"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func enrichRequest() ai.PipelineRequest {
	return ai.PipelineRequest{
		Segments: []ai.SegmentView{
			{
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
			},
		},
		CategoryTree: []ai.CategoryNode{
			{ID: 1, Name: "Go", Level: 1},
			{ID: 2, Name: "数据库", Level: 1},
			{ID: 3, Name: "MySQL", ParentID: 2, Level: 2},
			{ID: 4, Name: "索引", ParentID: 3, Level: 3},
			{ID: 5, Name: "第四层", ParentID: 4, Level: 4},
			{ID: 9, Name: "未分类", Level: 1, IsSystem: true},
		},
		Budget: ai.Budget{MaxNewCategories: 3},
	}
}

func enrichItem() map[string]any {
	return map[string]any{
		"segment_index": 0,
		"title":         "Go 泛型类型约束",
		"keywords":      []string{"go", "泛型", "comparable"},
		"summary":       "对比 comparable 与 any 的约束差异。",
		"intent":        "compare",
		"category_ids":  []int{1},
		"confidence":    0.82,
		"fallback":      nil,
	}
}

func enrichDoc(items ...map[string]any) map[string]any {
	list := make([]any, 0, len(items))
	for _, item := range items {
		list = append(list, item)
	}
	return map[string]any{
		"schema_version": "1.0",
		"items":          list,
	}
}

func TestParseEnrichPass(t *testing.T) {
	req := enrichRequest()
	result, normalized, err := schema.ParseEnrichAndValidate(encode(t, enrichDoc(enrichItem())), req)
	if err != nil {
		t.Fatalf("合法输入不应失败: %v", err)
	}
	if normalized != 0 {
		t.Fatalf("Normalized = %d，期望 0", normalized)
	}
	if len(result) != 1 {
		t.Fatalf("结果数 = %d", len(result))
	}
	item := result[0]
	if item.Title != "Go 泛型类型约束" || item.TitleFallback {
		t.Fatalf("标题不符合预期: %+v", item)
	}
	if len(item.CategoryIDs) != 1 || item.CategoryIDs[0] != 1 {
		t.Fatalf("目录不符合预期: %v", item.CategoryIDs)
	}
	if item.Summary == "" || utf8.RuneCountInString(item.Summary) > 200 {
		t.Fatalf("摘要不符合预期: %q", item.Summary)
	}
	if item.Segment.StartSeqNo != 0 {
		t.Fatalf("片段未回填: %+v", item.Segment)
	}
}

func TestParseEnrichRepair(t *testing.T) {
	body := encode(t, enrichDoc(enrichItem()))
	raw := "```json\n" + body[:len(body)-1] + ",\n}\n```"
	if _, _, err := schema.ParseEnrichAndValidate(raw, enrichRequest()); err != nil {
		t.Fatalf("代码块与尾逗号应被修复: %v", err)
	}
}

func TestParseEnrichInvalid(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(map[string]any, *ai.PipelineRequest)
		wantCode apperr.Code
	}{
		{"schema_version 不符", func(doc map[string]any, _ *ai.PipelineRequest) {
			doc["schema_version"] = "0.9"
		}, apperr.CodeSplitUnparsable},
		{"items 缺失", func(doc map[string]any, _ *ai.PipelineRequest) {
			delete(doc, "items")
		}, apperr.CodeSplitInvalid},
		{"items 数量不符", func(doc map[string]any, _ *ai.PipelineRequest) {
			doc["items"] = []any{enrichItem(), enrichItem()}
		}, apperr.CodeSplitInvalid},
		{"title 缺失", func(doc map[string]any, _ *ai.PipelineRequest) {
			delete(itemOf(doc), "title")
		}, apperr.CodeSplitInvalid},
		{"segment_index 越界", func(doc map[string]any, _ *ai.PipelineRequest) {
			itemOf(doc)["segment_index"] = 9
		}, apperr.CodeSplitInvalid},
		{"segment_index 重复", func(doc map[string]any, req *ai.PipelineRequest) {
			req.Segments = append(req.Segments, req.Segments[0])
			doc["items"] = []any{enrichItem(), enrichItem()}
		}, apperr.CodeSplitInvalid},
		{"目录不在树内", func(doc map[string]any, _ *ai.PipelineRequest) {
			itemOf(doc)["category_ids"] = []int{999}
		}, apperr.CodeSplitInvalid},
		{"目录层级超过 3", func(doc map[string]any, _ *ai.PipelineRequest) {
			itemOf(doc)["category_ids"] = []int{5}
		}, apperr.CodeSplitInvalid},
		{"intent 非法", func(doc map[string]any, _ *ai.PipelineRequest) {
			itemOf(doc)["intent"] = "unknown"
		}, apperr.CodeSplitInvalid},
		{"confidence 越界", func(doc map[string]any, _ *ai.PipelineRequest) {
			itemOf(doc)["confidence"] = 1.2
		}, apperr.CodeSplitInvalid},
		{"关键词少于 3 个", func(doc map[string]any, _ *ai.PipelineRequest) {
			itemOf(doc)["keywords"] = []string{"go", "泛型"}
		}, apperr.CodeSplitInvalid},
		{"fallback 非法值", func(doc map[string]any, _ *ai.PipelineRequest) {
			itemOf(doc)["fallback"] = "other"
		}, apperr.CodeSplitInvalid},
		{"新目录超出预算", func(doc map[string]any, req *ai.PipelineRequest) {
			req.Budget.MaxNewCategories = 0
			itemOf(doc)["new_categories"] = []any{newCategory("Rust", 1)}
		}, apperr.CodeSplitInvalid},
		{"新目录名含标点", func(doc map[string]any, _ *ai.PipelineRequest) {
			itemOf(doc)["new_categories"] = []any{newCategory("Rust!", 1)}
		}, apperr.CodeSplitInvalid},
		{"新目录父节点不在树内", func(doc map[string]any, _ *ai.PipelineRequest) {
			itemOf(doc)["new_categories"] = []any{newCategory("Rust", 999)}
		}, apperr.CodeSplitInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := enrichRequest()
			doc := enrichDoc(enrichItem())
			tt.mutate(doc, &req)
			_, _, err := schema.ParseEnrichAndValidate(encode(t, doc), req)
			if !apperr.Is(err, tt.wantCode) {
				t.Fatalf("期望 %d，实际 %v", tt.wantCode, err)
			}
		})
	}
}

func TestParseEnrichNormalize(t *testing.T) {
	req := enrichRequest()
	doc := enrichDoc(enrichItem())
	item := itemOf(doc)
	item["title"] = strings.Repeat("超长标题", 20)
	item["summary"] = strings.Repeat("摘要内容", 80)
	item["keywords"] = []string{"Go Lang", "泛型", "comparable", "GO LANG", "约束", "go", "any", "类型", "接口", "协变"}
	item["category_ids"] = []int{1, 2, 3}

	result, normalized, err := schema.ParseEnrichAndValidate(encode(t, doc), req)
	if err != nil {
		t.Fatalf("可归一化输入不应失败: %v", err)
	}
	if normalized == 0 {
		t.Fatalf("应记录归一化次数")
	}
	got := result[0]
	if utf8.RuneCountInString(got.Title) > 40 {
		t.Fatalf("标题未截断: %q", got.Title)
	}
	if utf8.RuneCountInString(got.Summary) > 200 {
		t.Fatalf("摘要未截断: %d", utf8.RuneCountInString(got.Summary))
	}
	if len(got.CategoryIDs) != 2 {
		t.Fatalf("目录未截断到 2 个: %v", got.CategoryIDs)
	}
	if len(got.Keywords) > 8 || len(got.Keywords) < 3 {
		t.Fatalf("关键词未截断到 3~8: %v", got.Keywords)
	}
	for _, kw := range got.Keywords {
		if kw != strings.ToLower(kw) || strings.ContainsAny(kw, " \t") {
			t.Fatalf("关键词未规范化: %q", kw)
		}
		if utf8.RuneCountInString(kw) > 32 {
			t.Fatalf("关键词过长: %q", kw)
		}
	}
}

func TestParseEnrichTitleFallback(t *testing.T) {
	cases := []string{"", "短", "Gin 中间件", "如何学习 Go？", "12345"}
	for _, title := range cases {
		doc := enrichDoc(enrichItem())
		itemOf(doc)["title"] = title
		result, _, err := schema.ParseEnrichAndValidate(encode(t, doc), enrichRequest())
		if err != nil {
			t.Fatalf("标题 %q 应走兜底而非失败: %v", title, err)
		}
		if !result[0].TitleFallback {
			t.Fatalf("标题 %q 未标记 TitleFallback", title)
		}
		if !enrichTitleUsable(result[0].Title) {
			t.Fatalf("兜底标题不可用: %q", result[0].Title)
		}
	}
}

func TestParseEnrichUncategorized(t *testing.T) {
	doc := enrichDoc(enrichItem())
	itemOf(doc)["fallback"] = "uncategorized"
	result, normalized, err := schema.ParseEnrichAndValidate(encode(t, doc), enrichRequest())
	if err != nil {
		t.Fatalf("uncategorized 不应失败: %v", err)
	}
	if len(result[0].CategoryIDs) != 0 {
		t.Fatalf("uncategorized 应清空目录: %v", result[0].CategoryIDs)
	}
	if normalized == 0 {
		t.Fatalf("应记录归一化次数")
	}
}

func TestParseEnrichNewCategoryParentDowngrade(t *testing.T) {
	doc := enrichDoc(enrichItem())
	itemOf(doc)["category_ids"] = []int{}
	itemOf(doc)["new_categories"] = []any{newCategory("Rust", 4)} // 4 是 level 3
	result, normalized, err := schema.ParseEnrichAndValidate(encode(t, doc), enrichRequest())
	if err != nil {
		t.Fatalf("父节点降级不应失败: %v", err)
	}
	if len(result[0].NewCategories) != 1 || result[0].NewCategories[0].ParentID != 3 {
		t.Fatalf("父节点未降级: %+v", result[0].NewCategories)
	}
	if normalized == 0 {
		t.Fatalf("应记录归一化次数")
	}
}

func itemOf(doc map[string]any) map[string]any {
	return doc["items"].([]any)[0].(map[string]any)
}

func newCategory(name string, parent int) map[string]any {
	return map[string]any{"name": name, "parent_id": parent, "reason": "测试"}
}

// enrichTitleUsable 独立复核标题规则，避免直接复用被测实现。
func enrichTitleUsable(title string) bool {
	n := utf8.RuneCountInString(title)
	if n < 4 || n > 40 {
		return false
	}
	if strings.ContainsAny(title, "?？") {
		return false
	}
	for _, prefix := range []string{"如何", "怎么", "请问", "帮我", "我想"} {
		if strings.HasPrefix(title, prefix) {
			return false
		}
	}
	han, digits := 0, 0
	for _, r := range title {
		if r >= 0x4E00 && r <= 0x9FFF {
			han++
		}
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	if han > 0 && han < 4 {
		return false
	}
	if han == 0 && len(strings.Fields(title)) < 2 {
		return false
	}
	return digits != n
}
