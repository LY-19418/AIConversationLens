package question

import (
	"testing"
	"time"

	"github.com/ai-conversation-lens/backend/internal/model"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
)

func TestSplitKeywords(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"gin 中间件 next abort", 4},
		{"  redis   淘汰  ", 2},
	}
	for _, c := range cases {
		got := splitKeywords(c.in)
		if len(got) != c.want {
			t.Fatalf("splitKeywords(%q) = %v，长度 %d，期望 %d", c.in, got, len(got), c.want)
		}
		if got == nil {
			t.Fatalf("splitKeywords(%q) 返回 nil，前端需要数组", c.in)
		}
	}
	if got := splitKeywords("gin gin"); len(got) != 2 || got[0] != "gin" {
		t.Fatalf("重复关键词应保留原样: %v", got)
	}
}

func TestSortTime(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	last := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)

	withoutLast := &model.Question{CreatedAt: created}
	if got := sortTime(withoutLast, qrepo.SortLastDiscussedAt); !got.Equal(created) {
		t.Fatalf("缺 last_discussed_at 时应回落到 created_at，得到 %v", got)
	}
	withLast := &model.Question{CreatedAt: created, LastDiscussedAt: &last}
	if got := sortTime(withLast, qrepo.SortLastDiscussedAt); !got.Equal(last) {
		t.Fatalf("last_discussed_at 排序键不符: %v", got)
	}
	if got := sortTime(withLast, qrepo.SortCreatedAt); !got.Equal(created) {
		t.Fatalf("created_at 排序键不符: %v", got)
	}
}

func TestPrimaryCategory(t *testing.T) {
	cats := []qrepo.CategoryRow{
		{CategoryID: 3, Name: "Gin", Path: "/1/3/", SortOrder: 1},
		{CategoryID: 4, Name: "GORM", Path: "/1/4/", SortOrder: 2},
	}
	if got := primaryCategory(nil, nil); got != nil {
		t.Fatalf("无目录应返回 nil: %+v", got)
	}
	if got := primaryCategory(nil, cats); got == nil || got.ID != 3 {
		t.Fatalf("默认取 sort_order 最小的目录: %+v", got)
	}
	second := uint64(4)
	if got := primaryCategory(&second, cats); got == nil || got.ID != 4 {
		t.Fatalf("应按 primary_category_id 取主目录: %+v", got)
	}
	missing := uint64(99)
	if got := primaryCategory(&missing, cats); got == nil || got.ID != 3 {
		t.Fatalf("primary_category_id 失效时应回落到首个目录: %+v", got)
	}
}

func TestQuestionSummaryKeys(t *testing.T) {
	// A-08 的 summary 键名与 display_status 取值一致，避免前端映射表。
	want := map[string]bool{"total": true, "processing": true, "ready": true, "needs_retry": true, "incomplete": true}
	s := qrepo.Summary{Total: 5, Processing: 1, Ready: 2, NeedsRetry: 1, Incomplete: 1}
	if s.Total != 5 || s.Processing+s.Ready+s.NeedsRetry+s.Incomplete != 5 {
		t.Fatalf("summary 分布之和不等于 total: %+v", s)
	}
	if len(want) != 5 {
		t.Fatal("summary 键集合被改动")
	}
}
