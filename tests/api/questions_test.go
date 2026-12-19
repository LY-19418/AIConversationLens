// Q2-02：A-08 / A-09 / A-13 真实接口 P0 用例。
//
// 原则：
//   - 不依赖固定 id、固定总数；只依赖契约（docs/03 4.2.3/4.2.4）与库内自洽性；
//   - 只读，不写业务数据；跨接口对拍（A-13 计数 ↔ A-08 total）以同一时刻的响应为准；
//   - 失败信息带上 body 片段，便于定位契约偏离。
package api_test

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ai-conversation-lens/tests/api"
)

// ---------- 响应结构（只抄 docs/03，不 import 后端） ----------

type categoryRef struct {
	ID   uint64 `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

type questionItem struct {
	ID                    uint64       `json:"id"`
	Title                 string       `json:"title"`
	Summary               *string      `json:"summary"`
	DisplayStatus         string       `json:"display_status"`
	PrimaryCategory       *categoryRef `json:"primary_category"`
	CategoryIDs           []uint64     `json:"category_ids"`
	Keywords              []string     `json:"keywords"`
	OccurrenceCount       int          `json:"occurrence_count"`
	MergedOccurrenceCount int          `json:"merged_occurrence_count"`
	SourcePlatforms       []string     `json:"source_platforms"`
	LastDiscussedAt       *string      `json:"last_discussed_at"`
	TitleIsManual         bool         `json:"title_is_manual"`
	CategoryIsManual      bool         `json:"category_is_manual"`
	CreatedAt             string       `json:"created_at"`
}

type summaryCounts struct {
	Total      int `json:"total"`
	Processing int `json:"processing"`
	Ready      int `json:"ready"`
	NeedsRetry int `json:"needs_retry"`
	Incomplete int `json:"incomplete"`
}

type questionPage struct {
	PageSize   int     `json:"page_size"`
	NextCursor *string `json:"next_cursor"`
	HasMore    bool    `json:"has_more"`
	Total      int     `json:"total"`
}

type questionListData struct {
	Items   []questionItem `json:"items"`
	Summary summaryCounts  `json:"summary"`
	Page    questionPage   `json:"page"`
}

type detailCategory struct {
	ID        uint64 `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Level     int    `json:"level"`
	IsPrimary bool   `json:"is_primary"`
	Source    string `json:"source"`
}

type occurrence struct {
	ID                     uint64   `json:"id"`
	ConversationID         uint64   `json:"conversation_id"`
	ConversationTitle      string   `json:"conversation_title"`
	ConversationURL        string   `json:"conversation_url"`
	Platform               string   `json:"platform"`
	StartSeqNo             int      `json:"start_seq_no"`
	EndSeqNo               int      `json:"end_seq_no"`
	QuestionContent        string   `json:"question_content"`
	AnswerPreview          string   `json:"answer_preview"`
	AnswerPreviewCharCount int      `json:"answer_preview_char_count"`
	AnswerPreviewTruncated bool     `json:"answer_preview_truncated"`
	AnswerStatus           string   `json:"answer_status"`
	ContentChangedAt       *string  `json:"content_changed_at"`
	MergedAt               *string  `json:"merged_at"`
	MergeScore             *float64 `json:"merge_score"`
	CanDetach              bool     `json:"can_detach"`
	DiscussedAt            string   `json:"discussed_at"`
}

type questionDetailData struct {
	ID                    uint64           `json:"id"`
	Title                 string           `json:"title"`
	TitleSource           string           `json:"title_source"`
	Summary               *string          `json:"summary"`
	Keywords              []string         `json:"keywords"`
	DisplayStatus         string           `json:"display_status"`
	Categories            []detailCategory `json:"categories"`
	OccurrenceCount       int              `json:"occurrence_count"`
	MergedOccurrenceCount int              `json:"merged_occurrence_count"`
	FirstDiscussedAt      *string          `json:"first_discussed_at"`
	LastDiscussedAt       *string          `json:"last_discussed_at"`
	Occurrences           []occurrence     `json:"occurrences"`
	OccurrencesHasMore    *bool            `json:"occurrences_has_more"`
	CreatedAt             string           `json:"created_at"`
	UpdatedAt             string           `json:"updated_at"`
}

type deleteImpact struct {
	SubtreeCount          int `json:"subtree_count"`
	AffectedQuestionCount int `json:"affected_question_count"`
}

type categoryNode struct {
	ID                        uint64         `json:"id"`
	Name                      string         `json:"name"`
	ParentID                  uint64         `json:"parent_id"`
	Level                     int            `json:"level"`
	Path                      string         `json:"path"`
	SortOrder                 int            `json:"sort_order"`
	IsSystem                  bool           `json:"is_system"`
	Source                    string         `json:"source"`
	QuestionCount             int            `json:"question_count"`
	QuestionCountWithChildren int            `json:"question_count_with_children"`
	DeleteImpact              *deleteImpact  `json:"delete_impact"`
	Children                  []categoryNode `json:"children"`
}

type categoryTreeData struct {
	Tree            []categoryNode `json:"tree"`
	UncategorizedID uint64         `json:"uncategorized_id"`
}

// ---------- 取数辅助 ----------

func getOK(t *testing.T, c *api.Client, path string, out any) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, err := c.Get(ctx, path)
	if err != nil {
		t.Fatalf("GET %s：%v", path, err)
	}
	api.RequireStatus(t, resp, http.StatusOK)
	api.RequireCode(t, resp, api.CodeOK)
	api.RequireRequestID(t, resp)
	raw := resp.RawObject(t)
	if out != nil {
		resp.DecodeData(t, out)
	}
	return raw
}

func listQuestions(t *testing.T, c *api.Client, query string) questionListData {
	t.Helper()
	var data questionListData
	getOK(t, c, "/api/v1/questions"+query, &data)
	return data
}

func detailOf(t *testing.T, c *api.Client, id uint64) questionDetailData {
	t.Helper()
	var data questionDetailData
	getOK(t, c, fmt.Sprintf("/api/v1/questions/%d", id), &data)
	return data
}

func categoryTree(t *testing.T, c *api.Client, query string) categoryTreeData {
	t.Helper()
	var data categoryTreeData
	getOK(t, c, "/api/v1/categories"+query, &data)
	return data
}

func parseTS(t *testing.T, label, value string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatalf("%s 不是合法 RFC3339：%q（%v）", label, value, err)
	}
	return ts
}

// questionTotal 只取 A-08 的 total，避免翻页。
func questionTotal(t *testing.T, c *api.Client, query string) int {
	t.Helper()
	return listQuestions(t, c, query).Page.Total
}

// treeTotals 返回「业务顶层 + 未分类」的 with_children 总和。
func treeTotals(tree categoryTreeData) int {
	sum := 0
	for _, n := range tree.Tree {
		sum += n.QuestionCountWithChildren
	}
	return sum
}

// rootsByID 便于按 id 找顶层节点。
func rootsByID(tree categoryTreeData) map[uint64]categoryNode {
	out := make(map[uint64]categoryNode, len(tree.Tree))
	for _, n := range tree.Tree {
		out[n.ID] = n
	}
	return out
}

// ---------- A-08 ----------

// TestA08_PaginationNoGaps 覆盖 page_size=10 连翻多页：无重复、无遗漏、游标终止正确。
func TestA08_PaginationNoGaps(t *testing.T) {
	c := api.NewClient(api.LoadConfig())
	api.SkipIfUnavailable(t, c)

	const pageSize = 10
	const maxPages = 12

	first := listQuestions(t, c, fmt.Sprintf("?page_size=%d", pageSize))
	if first.Page.Total == 0 {
		t.Skip("库内没有问题数据，无法验证翻页；先用 A-03 同步一个会话")
	}
	total := first.Page.Total
	if total != first.Summary.Total {
		t.Fatalf("summary.total=%d 与 page.total=%d 不一致", first.Summary.Total, total)
	}

	seen := map[uint64]bool{}
	items := make([]questionItem, 0, total)
	var lastTS time.Time
	var cursor *string
	pages := 0

	for pages < maxPages {
		query := fmt.Sprintf("?page_size=%d", pageSize)
		if cursor != nil {
			query += "&cursor=" + url.QueryEscape(*cursor)
		}
		page := listQuestions(t, c, query)
		pages++
		// docs/03 4.1.3：total 仅首页返回，后续页允许缺省。
		if page.Page.Total != 0 && page.Page.Total != total {
			t.Fatalf("第 %d 页 page.total=%d，与首页 total=%d 不一致（翻页期间数据变化？）", pages, page.Page.Total, total)
		}
		if page.Page.HasMore && len(page.Items) != pageSize {
			t.Fatalf("第 %d 页 has_more=true 但返回 %d 条，应为 %d", pages, len(page.Items), pageSize)
		}
		for _, it := range page.Items {
			if seen[it.ID] {
				t.Fatalf("问题 id=%d 在翻页中重复出现（第 %d 页）", it.ID, pages)
			}
			seen[it.ID] = true
			if it.LastDiscussedAt != nil {
				ts := parseTS(t, "last_discussed_at", *it.LastDiscussedAt)
				if !lastTS.IsZero() && ts.After(lastTS) {
					t.Fatalf("默认排序非降序：id=%d 的 last_discussed_at=%s 晚于上一项 %s", it.ID, ts, lastTS)
				}
				lastTS = ts
			}
			items = append(items, it)
		}
		if !page.Page.HasMore {
			cursor = nil
			break
		}
		if page.Page.NextCursor == nil || strings.TrimSpace(*page.Page.NextCursor) == "" {
			t.Fatalf("第 %d 页 has_more=true 但 next_cursor 为空", pages)
		}
		cursor = page.Page.NextCursor
	}

	if cursor == nil {
		// 翻到底：不重复且条数不少于首页 total。若期间有并发新增，条数可能略多。
		if len(items) < total {
			t.Fatalf("翻到底共收集 %d 条，少于首页 total=%d（有遗漏）", len(items), total)
		}
		if len(items) > total {
			t.Logf("翻页期间出现并发新增：收集 %d 条 > 首页 total=%d", len(items), total)
		}
	} else if len(items) >= total {
		t.Fatalf("已收集 %d 条 ≥ total=%d，但 has_more 仍为 true", len(items), total)
	}

	if total >= 21 {
		p1 := listQuestions(t, c, fmt.Sprintf("?page_size=%d", pageSize))
		p2 := listQuestions(t, c, fmt.Sprintf("?page_size=%d&cursor=%s", pageSize, url.QueryEscape(*p1.Page.NextCursor)))
		if len(p1.Items) != 10 || len(p2.Items) != 10 {
			t.Fatalf("前两页条数 = %d/%d，期望 10/10", len(p1.Items), len(p2.Items))
		}
		if !p1.Page.HasMore || !p2.Page.HasMore {
			t.Fatalf("total=%d 时前两页 has_more 应为 true，实际 %v/%v", total, p1.Page.HasMore, p2.Page.HasMore)
		}
	}

	t.Logf("翻页：pages=%d items=%d total=%d unique=%d", pages, len(items), total, len(seen))
}

// TestA08_CategoryUncategorizedAndSummary 覆盖目录（含子目录）、未分类、关键词、状态与 summary 口径。
func TestA08_CategoryUncategorizedAndSummary(t *testing.T) {
	c := api.NewClient(api.LoadConfig())
	api.SkipIfUnavailable(t, c)

	// Q3-01：A-08 顶层 data.summary 五键与 contracts/a08 样例逐键对拍（事实来源：contracts/a08-questions.response.json）。
	contractSummaryKeys := contractKeysAt(t, "a08-questions.response.json", "data", "summary")
	wantSummaryKeys := []string{"incomplete", "needs_retry", "processing", "ready", "total"}
	if !reflect.DeepEqual(contractSummaryKeys, wantSummaryKeys) {
		t.Fatalf("contracts/a08 data.summary 字段集合=%v，期望五键 %v", contractSummaryKeys, wantSummaryKeys)
	}
	contractSample := loadContractFile(t, "a08-questions.response.json")
	sampleSummary := contractSample["data"].(map[string]any)["summary"].(map[string]any)
	if got, want := int(sampleSummary["processing"].(float64)+sampleSummary["ready"].(float64)+sampleSummary["needs_retry"].(float64)+sampleSummary["incomplete"].(float64)), int(sampleSummary["total"].(float64)); got != want {
		t.Fatalf("contracts/a08 样例 summary 分项之和=%d 与 total=%d 不一致", got, want)
	}
	summaryResp := doJSON(t, c, http.MethodGet, "/api/v1/questions?page_size=1", nil)
	summaryRaw := requireAPIOK(t, summaryResp, nil)
	liveSummary, ok := summaryRaw["summary"].(map[string]any)
	if !ok {
		t.Fatalf("A-08 data.summary 不是对象：%v", summaryRaw["summary"])
	}
	requireExactKeys(t, "A-08 data.summary", liveSummary, contractSummaryKeys)
	for _, k := range contractSummaryKeys {
		if _, isNum := liveSummary[k].(float64); !isNum {
			t.Fatalf("A-08 data.summary.%s=%v 不是数字", k, liveSummary[k])
		}
	}

	tree := categoryTree(t, c, "")
	base := listQuestions(t, c, "?page_size=1")
	if base.Page.Total != treeTotals(tree) {
		t.Fatalf("A-08 total=%d 与 A-13 顶层 with_children 之和=%d 不一致", base.Page.Total, treeTotals(tree))
	}
	if got, want := base.Summary.Processing+base.Summary.Ready+base.Summary.NeedsRetry+base.Summary.Incomplete, base.Summary.Total; got != want {
		t.Fatalf("summary 分项之和=%d 与 total=%d 不一致", got, want)
	}

	// 未分类：必须与 A-13 的未分类计数一致，且每条都属于未分类。
	uncc := listQuestions(t, c, "?uncategorized=true&page_size=100")
	roots := rootsByID(tree)
	unccNode, ok := roots[tree.UncategorizedID]
	if !ok {
		t.Fatalf("A-13 未返回未分类节点 id=%d", tree.UncategorizedID)
	}
	if uncc.Page.Total != unccNode.QuestionCountWithChildren {
		t.Fatalf("A-08 未分类 total=%d，A-13 未分类计数=%d", uncc.Page.Total, unccNode.QuestionCountWithChildren)
	}
	if uncc.Page.Total != uncc.Summary.Total {
		t.Fatalf("未分类 summary.total=%d 与 page.total=%d 不一致", uncc.Summary.Total, uncc.Page.Total)
	}
	for _, it := range uncc.Items {
		if it.PrimaryCategory == nil || it.PrimaryCategory.ID != tree.UncategorizedID {
			t.Fatalf("未分类筛选返回了非未分类问题 id=%d primary=%+v", it.ID, it.PrimaryCategory)
		}
	}

	// 目录：选一个计数>0 的业务顶层，验证 include_children 两种口径与 A-13 对齐。
	var picked *categoryNode
	for i := range tree.Tree {
		n := tree.Tree[i]
		if n.IsSystem || n.QuestionCountWithChildren == 0 {
			continue
		}
		picked = &tree.Tree[i]
		break
	}
	if picked == nil {
		t.Skip("没有挂问题的业务目录，子目录口径改由闭环用例覆盖")
	}
	subtree := questionTotal(t, c, fmt.Sprintf("?category_id=%d&include_children=true", picked.ID))
	if subtree != picked.QuestionCountWithChildren {
		t.Fatalf("category_id=%d include_children=true total=%d，A-13 with_children=%d", picked.ID, subtree, picked.QuestionCountWithChildren)
	}
	direct := questionTotal(t, c, fmt.Sprintf("?category_id=%d&include_children=false", picked.ID))
	if direct != picked.QuestionCount {
		t.Fatalf("category_id=%d include_children=false total=%d，A-13 question_count=%d", picked.ID, direct, picked.QuestionCount)
	}
	if direct > subtree {
		t.Fatalf("目录 %d 直接计数 %d 大于含子目录计数 %d", picked.ID, direct, subtree)
	}

	// 关键词：取一条问题做包含性断言（不假设唯一命中数）。
	sample := base.Items
	if len(sample) == 0 {
		sample = listQuestions(t, c, "?page_size=5").Items
	}
	if len(sample) > 0 {
		item := sample[0]
		var q string
		if len(item.Keywords) > 0 {
			q = item.Keywords[0]
		} else if rs := []rune(item.Title); len(rs) >= 2 {
			q = string(rs[:2])
		}
		if q != "" {
			got := listQuestions(t, c, "?page_size=100&q="+url.QueryEscape(q))
			if got.Page.Total == 0 {
				t.Fatalf("q=%q 命中 0 条，但样本 id=%d 的标题/关键词包含它", q, item.ID)
			}
			lower := strings.ToLower(q)
			for _, it := range got.Items {
				hit := strings.Contains(strings.ToLower(it.Title), lower)
				for _, kw := range it.Keywords {
					if strings.Contains(strings.ToLower(kw), lower) {
						hit = true
					}
				}
				if !hit {
					t.Fatalf("q=%q 返回了标题/关键词都不含它的问题 id=%d title=%q", q, it.ID, it.Title)
				}
			}
			t.Logf("关键词 %q 命中 %d 条", q, got.Page.Total)
		}
	}

	// 不存在的关键词：空数组而不是 null，total=0。
	empty := listQuestions(t, c, "?page_size=10&q="+url.QueryEscape("q202-不可能命中的关键词-"+api.UniqueSuffix()))
	if empty.Page.Total != 0 || len(empty.Items) != 0 {
		t.Fatalf("不存在关键词应返回 0 条，实际 total=%d items=%d", empty.Page.Total, len(empty.Items))
	}

	// 状态筛选：total 跟随筛选，分项分布不受 display_status 影响（D-08 口径）。
	statuses := []struct {
		name  string
		count int
	}{
		{"processing", base.Summary.Processing},
		{"ready", base.Summary.Ready},
		{"needs_retry", base.Summary.NeedsRetry},
		{"incomplete", base.Summary.Incomplete},
	}
	checked := 0
	for _, st := range statuses {
		if st.count == 0 {
			continue
		}
		got := listQuestions(t, c, "?page_size=100&display_status="+st.name)
		checked++
		if got.Page.Total != st.count || got.Summary.Total != st.count {
			t.Fatalf("display_status=%s total=%d summary.total=%d，期望 %d（基准 summary 分项）", st.name, got.Page.Total, got.Summary.Total, st.count)
		}
		if got.Summary.Processing != base.Summary.Processing ||
			got.Summary.Ready != base.Summary.Ready ||
			got.Summary.NeedsRetry != base.Summary.NeedsRetry ||
			got.Summary.Incomplete != base.Summary.Incomplete {
			t.Fatalf("display_status=%s 改写了分项分布：got=%+v base=%+v", st.name, got.Summary, base.Summary)
		}
		for _, it := range got.Items {
			if it.DisplayStatus != st.name {
				t.Fatalf("display_status=%s 返回了 %s 的问题 id=%d", st.name, it.DisplayStatus, it.ID)
			}
		}
	}
	if checked == 0 {
		t.Skip("四种状态计数都为 0，无法验证状态筛选")
	}
}

// TestA08_BadParams 覆盖坏游标（10005）与坏参数（10001/30001）。
func TestA08_BadParams(t *testing.T) {
	c := api.NewClient(api.LoadConfig())
	api.SkipIfUnavailable(t, c)

	cases := []struct {
		name   string
		path   string
		status int
		code   int
	}{
		{"坏游标", "/api/v1/questions?page_size=10&cursor=not-a-cursor", http.StatusBadRequest, 10005},
		{"page_size=0", "/api/v1/questions?page_size=0", http.StatusBadRequest, 10005},
		{"page_size=101", "/api/v1/questions?page_size=101", http.StatusBadRequest, 10005},
		{"page_size 非数字", "/api/v1/questions?page_size=abc", http.StatusBadRequest, 10005},
		{"sort 非法", "/api/v1/questions?sort=bogus", http.StatusBadRequest, 10001},
		{"display_status 非法", "/api/v1/questions?display_status=bogus", http.StatusBadRequest, 10001},
		{"include_children 非法", "/api/v1/questions?include_children=maybe", http.StatusBadRequest, 10001},
		{"q 超长", "/api/v1/questions?q=" + url.QueryEscape(strings.Repeat("x", 101)), http.StatusBadRequest, 10001},
		{"category_id 不存在", "/api/v1/questions?category_id=999999999", http.StatusNotFound, 30001},
		{"问题 id 非数字", "/api/v1/questions/abc", http.StatusBadRequest, 10001},
		{"问题不存在", "/api/v1/questions/999999999", http.StatusNotFound, 30001},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			resp, err := c.Get(ctx, tc.path)
			if err != nil {
				t.Fatalf("GET %s：%v", tc.path, err)
			}
			api.RequireStatus(t, resp, tc.status)
			api.RequireCode(t, resp, tc.code)
			api.RequireRequestID(t, resp)
			api.RequireNoInternalLeak(t, resp)
			if string(resp.Envelope.Data) != "null" {
				t.Fatalf("错误响应 data 应为 null，实际 %s", resp.Envelope.Data)
			}
		})
	}
}

// ---------- A-09 ----------

// TestA09_DetailSchemaOrderAndMergeFlags 覆盖字段集合、occurrences 倒序与 merged/can_detach 不变量。
func TestA09_DetailSchemaOrderAndMergeFlags(t *testing.T) {
	c := api.NewClient(api.LoadConfig())
	api.SkipIfUnavailable(t, c)

	list := listQuestions(t, c, "?page_size=20")
	if len(list.Items) == 0 {
		t.Skip("库内没有问题数据，无法验证 A-09")
	}

	requiredTop := []string{
		"id", "title", "title_source", "summary", "keywords", "display_status", "categories",
		"occurrence_count", "merged_occurrence_count", "first_discussed_at", "last_discussed_at",
		"occurrences", "created_at", "updated_at",
	}
	requiredOcc := []string{
		"id", "conversation_id", "conversation_title", "conversation_url", "platform",
		"start_seq_no", "end_seq_no", "question_content", "answer_preview",
		"answer_preview_char_count", "answer_preview_truncated", "answer_status",
		"content_changed_at", "merged_at", "merge_score", "can_detach", "discussed_at",
	}
	validAnswerStatus := map[string]bool{"complete": true, "incomplete": true, "missing": true}

	checkedMergeable := 0
	for _, item := range list.Items {
		var d questionDetailData
		raw := getOK(t, c, fmt.Sprintf("/api/v1/questions/%d", item.ID), &d)
		allowed := map[string]bool{"occurrences_has_more": true}
		for _, k := range requiredTop {
			if _, ok := raw[k]; !ok {
				t.Fatalf("A-09 问题 %d 缺少字段 %q；实际键=%v", item.ID, k, mapKeys(raw))
			}
			allowed[k] = true
		}
		for k := range raw {
			if !allowed[k] {
				t.Fatalf("A-09 问题 %d 出现契约外字段 %q", item.ID, k)
			}
		}

		if len(d.Categories) > 2 {
			t.Fatalf("问题 %d 目录数=%d，超过 2", d.ID, len(d.Categories))
		}
		primaries := 0
		for _, cat := range d.Categories {
			if cat.IsPrimary {
				primaries++
			}
			if cat.Level < 1 || cat.Level > 3 {
				t.Fatalf("问题 %d 目录 %d level=%d 越界", d.ID, cat.ID, cat.Level)
			}
			if !strings.HasPrefix(cat.Path, "/") || !strings.HasSuffix(cat.Path, "/") {
				t.Fatalf("问题 %d 目录 %d path=%q 不是 /a/b/ 形式", d.ID, cat.ID, cat.Path)
			}
		}
		if len(d.Categories) > 0 && primaries != 1 {
			t.Fatalf("问题 %d 有 %d 个目录但 is_primary 数为 %d", d.ID, len(d.Categories), primaries)
		}

		if len(d.Occurrences) == 0 {
			t.Fatalf("问题 %d occurrence_count=%d 但 occurrences 为空", d.ID, d.OccurrenceCount)
		}
		if d.OccurrenceCount < len(d.Occurrences) {
			t.Fatalf("问题 %d occurrence_count=%d < 返回片段数=%d", d.ID, d.OccurrenceCount, len(d.Occurrences))
		}
		if d.MergedOccurrenceCount > d.OccurrenceCount {
			t.Fatalf("问题 %d merged_occurrence_count=%d > occurrence_count=%d", d.ID, d.MergedOccurrenceCount, d.OccurrenceCount)
		}

		rawOccurrences, ok := raw["occurrences"].([]any)
		if !ok {
			t.Fatalf("问题 %d 的 occurrences 不是数组", d.ID)
		}
		if len(rawOccurrences) != len(d.Occurrences) {
			t.Fatalf("问题 %d occurrences 原始条数=%d，解析条数=%d", d.ID, len(rawOccurrences), len(d.Occurrences))
		}

		var prev time.Time
		merged := 0
		for i, o := range d.Occurrences {
			occMap, ok := rawOccurrences[i].(map[string]any)
			if !ok {
				t.Fatalf("问题 %d 第 %d 个片段不是对象", d.ID, i)
			}
			for _, k := range requiredOcc {
				if _, exists := occMap[k]; !exists {
					t.Fatalf("问题 %d 片段 %d 缺少字段 %q", d.ID, o.ID, k)
				}
			}

			ts := parseTS(t, "discussed_at", o.DiscussedAt)
			if !prev.IsZero() && ts.After(prev) {
				t.Fatalf("问题 %d 的 occurrences 未按 discussed_at DESC：%s 晚于上一项 %s", d.ID, ts, prev)
			}
			prev = ts

			if o.StartSeqNo > o.EndSeqNo {
				t.Fatalf("问题 %d 片段 %d start=%d > end=%d", d.ID, o.ID, o.StartSeqNo, o.EndSeqNo)
			}
			if strings.TrimSpace(o.Platform) == "" {
				t.Fatalf("问题 %d 片段 %d platform 为空", d.ID, o.ID)
			}
			if !validAnswerStatus[o.AnswerStatus] {
				t.Fatalf("问题 %d 片段 %d answer_status=%q 不在 complete/incomplete/missing", d.ID, o.ID, o.AnswerStatus)
			}
			if o.AnswerPreviewCharCount < 0 {
				t.Fatalf("问题 %d 片段 %d answer_preview_char_count=%d 为负", d.ID, o.ID, o.AnswerPreviewCharCount)
			}
			previewRunes := utf8.RuneCountInString(o.AnswerPreview)
			if !o.AnswerPreviewTruncated && previewRunes != o.AnswerPreviewCharCount {
				t.Fatalf("问题 %d 片段 %d 未截断但 char_count=%d ≠ preview rune=%d", d.ID, o.ID, o.AnswerPreviewCharCount, previewRunes)
			}
			if o.AnswerPreviewTruncated && o.AnswerPreviewCharCount < previewRunes {
				t.Fatalf("问题 %d 片段 %d 截断但 char_count=%d < preview rune=%d", d.ID, o.ID, o.AnswerPreviewCharCount, previewRunes)
			}

			if o.MergedAt == nil {
				if o.MergeScore != nil || o.CanDetach {
					t.Fatalf("问题 %d 片段 %d merged_at=null 但 merge_score=%v can_detach=%v", d.ID, o.ID, o.MergeScore, o.CanDetach)
				}
			} else {
				merged++
				wantDetach := d.OccurrenceCount > 1
				if o.CanDetach != wantDetach {
					t.Fatalf("问题 %d 片段 %d can_detach=%v，期望 %v（occurrence_count=%d）", d.ID, o.ID, o.CanDetach, wantDetach, d.OccurrenceCount)
				}
				checkedMergeable++
			}
		}
		if merged != d.MergedOccurrenceCount {
			if d.OccurrencesHasMore != nil && *d.OccurrencesHasMore {
				t.Logf("问题 %d 片段被截断（>20），merged 计数跳过逐条对拍", d.ID)
			} else {
				t.Fatalf("问题 %d merged_occurrence_count=%d，实际非空 merged_at 片段=%d", d.ID, d.MergedOccurrenceCount, merged)
			}
		}
	}
	t.Logf("A-09 校验 %d 个问题；merged 片段样本=%d（M1 未接 A-22，可能为 0）", len(list.Items), checkedMergeable)
}

func mapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ---------- A-13 ----------

// TestA13_TreeShapeAndCounts 覆盖 9 个顶层、未分类末位、计数含子目录、层级 ≤3。
func TestA13_TreeShapeAndCounts(t *testing.T) {
	c := api.NewClient(api.LoadConfig())
	api.SkipIfUnavailable(t, c)

	tree := categoryTree(t, c, "?with_impact=true")
	if len(tree.Tree) == 0 {
		t.Fatal("A-13 返回空树")
	}

	systemCount := 0
	businessRoots := 0
	manualRoots := 0
	for i, node := range tree.Tree {
		if node.ParentID != 0 {
			t.Fatalf("顶层节点 %d parent_id=%d，应为 0", node.ID, node.ParentID)
		}
		if node.Level != 1 {
			t.Fatalf("顶层节点 %d level=%d，应为 1", node.ID, node.Level)
		}
		if node.IsSystem {
			systemCount++
			if i != len(tree.Tree)-1 {
				t.Fatalf("系统「未分类」不是末位：index=%d/%d", i, len(tree.Tree)-1)
			}
			if node.ID != tree.UncategorizedID {
				t.Fatalf("末位系统目录 id=%d 与 uncategorized_id=%d 不一致", node.ID, tree.UncategorizedID)
			}
			if node.SortOrder < math.MaxInt32 {
				t.Fatalf("未分类 sort_order=%d，应保留最大值", node.SortOrder)
			}
			if len(node.Children) != 0 {
				t.Fatalf("未分类下不应有子目录，实际 %d 个", len(node.Children))
			}
		} else {
			businessRoots++
			if node.Source == "manual" {
				manualRoots++
			}
		}
	}
	if systemCount != 1 {
		t.Fatalf("系统目录数=%d，应为 1", systemCount)
	}
	if businessRoots < 8 {
		t.Fatalf("业务顶层数=%d，种子目录应至少 8 个", businessRoots)
	}
	if manualRoots == 0 && len(tree.Tree) != 9 {
		t.Fatalf("无手工根目录时顶层应为 9（8 业务 + 未分类），实际 %d", len(tree.Tree))
	}
	if manualRoots > 0 {
		t.Logf("检测到 %d 个手工根目录，顶层=%d（≥9 合理）", manualRoots, len(tree.Tree))
	}

	// 递归结构、路径、层级与计数。
	var walk func(node categoryNode, depth int) (int, int)
	walk = func(node categoryNode, depth int) (withChildren, descendants int) {
		if depth > 3 {
			t.Fatalf("目录 %d 深度=%d，超过 3 层", node.ID, depth)
		}
		if node.Level != depth {
			t.Fatalf("目录 %d level=%d，按树深度应为 %d", node.ID, node.Level, depth)
		}
		if len(node.Children) > 0 && !strings.HasPrefix(node.Path, "/"+fmt.Sprint(node.ID)+"/") {
			t.Fatalf("目录 %d path=%q 不以 /id/ 开头", node.ID, node.Path)
		}
		sum := node.QuestionCount
		for _, child := range node.Children {
			if child.ParentID != node.ID {
				t.Fatalf("子目录 %d parent_id=%d，父节点=%d", child.ID, child.ParentID, node.ID)
			}
			if !strings.HasPrefix(child.Path, node.Path) {
				t.Fatalf("子目录 %d path=%q 不以父 path=%q 开头", child.ID, child.Path, node.Path)
			}
			childSum, childDesc := walk(child, depth+1)
			sum += childSum
			descendants += childDesc + 1
		}
		if sum != node.QuestionCountWithChildren {
			t.Fatalf("目录 %d question_count_with_children=%d，等于自身+子目录=%d", node.ID, node.QuestionCountWithChildren, sum)
		}
		return node.QuestionCountWithChildren, descendants
	}
	for _, root := range tree.Tree {
		_, descendants := walk(root, 1)
		if root.DeleteImpact == nil {
			t.Fatalf("with_impact=true 但目录 %d 没有 delete_impact", root.ID)
		}
		if root.DeleteImpact.SubtreeCount != descendants {
			t.Fatalf("目录 %d delete_impact.subtree_count=%d，实际后代=%d", root.ID, root.DeleteImpact.SubtreeCount, descendants)
		}
		if root.Children == nil {
			t.Fatalf("目录 %d children 为 null，应为数组", root.ID)
		}
	}

	// 计数与 A-08 对拍：每个顶层「含子目录」= A-08 该目录子树 total。
	for _, root := range tree.Tree {
		var total int
		if root.ID == tree.UncategorizedID {
			total = questionTotal(t, c, "?uncategorized=true")
		} else {
			total = questionTotal(t, c, fmt.Sprintf("?category_id=%d&include_children=true", root.ID))
		}
		if total != root.QuestionCountWithChildren {
			t.Fatalf("目录 %d with_children=%d，A-08 子树 total=%d", root.ID, root.QuestionCountWithChildren, total)
		}
		if root.DeleteImpact != nil && root.DeleteImpact.AffectedQuestionCount != total {
			t.Fatalf("目录 %d delete_impact.affected_question_count=%d，A-08 子树 total=%d（口径必须一致）", root.ID, root.DeleteImpact.AffectedQuestionCount, total)
		}
	}

	all := listQuestions(t, c, "?page_size=1")
	if all.Page.Total != treeTotals(tree) {
		t.Fatalf("A-08 全量 total=%d，A-13 顶层 with_children 之和=%d", all.Page.Total, treeTotals(tree))
	}
	t.Logf("A-13：顶层=%d（业务 %d + 系统 1），总问题=%d", len(tree.Tree), businessRoots, all.Page.Total)
}
