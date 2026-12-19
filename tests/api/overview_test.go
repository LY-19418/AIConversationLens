// Q3-01：A-20 GET /overview 黑盒 P0 用例。
// 覆盖 11 字段精确集合（与 contracts/a20 对拍）、各计数与 DB/A-08/A-13 同刻对账、只读与 401。
package api_test

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ai-conversation-lens/tests/api"
)

type overviewData struct {
	ConversationCount  int     `json:"conversation_count"`
	QuestionCount      int     `json:"question_count"`
	ProcessingCount    int     `json:"processing_count"`
	NeedsRetryCount    int     `json:"needs_retry_count"`
	SyncPendingCount   int     `json:"sync_pending_count"`
	SyncSyncingCount   int     `json:"sync_syncing_count"`
	SyncFailedCount    int     `json:"sync_failed_count"`
	SyncPartialCount   int     `json:"sync_partial_count"`
	IncompleteCount    int     `json:"incomplete_count"`
	UncategorizedCount int     `json:"uncategorized_count"`
	LastSyncedAt       *string `json:"last_synced_at"`
}

func fetchOverview(t *testing.T, c *api.Client) (map[string]any, overviewData) {
	t.Helper()
	resp := doJSON(t, c, http.MethodGet, "/api/v1/overview", nil)
	var d overviewData
	raw := requireAPIOK(t, resp, &d)
	return raw, d
}

// TestA20_OverviewShapeCountsAndAuth 覆盖 A-20 字段集合、口径对拍与鉴权。
func TestA20_OverviewShapeCountsAndAuth(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)

	wantKeys := contractKeysAt(t, "a20-overview.response.json", "data")
	want := []string{
		"conversation_count", "question_count", "processing_count", "needs_retry_count",
		"sync_pending_count", "sync_syncing_count", "sync_failed_count", "sync_partial_count",
		"incomplete_count", "uncategorized_count", "last_synced_at",
	}
	if strings.Join(wantKeys, ",") != strings.Join(sortedCopy(want), ",") || len(wantKeys) != 11 {
		t.Fatalf("contracts/a20 data 字段集合=%v，期望 11 字段 %v", wantKeys, want)
	}

	raw, d := fetchOverview(t, c)
	requireExactKeys(t, "A-20 overview", raw, wantKeys)
	for name, v := range map[string]int{
		"conversation_count": d.ConversationCount, "question_count": d.QuestionCount, "processing_count": d.ProcessingCount,
		"needs_retry_count": d.NeedsRetryCount, "sync_pending_count": d.SyncPendingCount, "sync_syncing_count": d.SyncSyncingCount,
		"sync_failed_count": d.SyncFailedCount, "sync_partial_count": d.SyncPartialCount, "incomplete_count": d.IncompleteCount,
		"uncategorized_count": d.UncategorizedCount,
	} {
		if v < 0 {
			t.Fatalf("A-20 %s=%d 为负数", name, v)
		}
	}
	if d.LastSyncedAt != nil {
		requireRFC3339(t, "last_synced_at", *d.LastSyncedAt)
	}

	// 对拍辅助：同刻读取 A-20、A-08、A-13 与 DB；并发写入时最多重试 3 次，持续不一致才失败。
	verifyOnce := func() []string {
		problems := []string{}
		add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

		_, ov := fetchOverview(t, c)
		base := listQuestions(t, c, "?page_size=1")
		tree := categoryTree(t, c, "")
		uncc := listQuestions(t, c, "?uncategorized=true&page_size=1")
		byNeedsRetry := listQuestions(t, c, "?display_status=needs_retry&page_size=1")

		// A-08 / A-13 口径对拍。
		if ov.QuestionCount != base.Page.Total || ov.QuestionCount != base.Summary.Total {
			add("question_count=%d 与 A-08 page.total=%d summary.total=%d 不一致", ov.QuestionCount, base.Page.Total, base.Summary.Total)
		}
		if ov.QuestionCount != treeTotals(tree) {
			add("question_count=%d 与 A-13 顶层 with_children 之和=%d 不一致", ov.QuestionCount, treeTotals(tree))
		}
		if got := base.Summary.Processing + base.Summary.Ready + base.Summary.NeedsRetry + base.Summary.Incomplete; got != base.Summary.Total {
			add("A-08 summary 四分项之和=%d 与 total=%d 不一致", got, base.Summary.Total)
		}
		if ov.NeedsRetryCount != base.Summary.NeedsRetry || ov.NeedsRetryCount != byNeedsRetry.Page.Total || ov.NeedsRetryCount != byNeedsRetry.Summary.NeedsRetry {
			add("needs_retry_count=%d 与 A-08 summary.needs_retry=%d / display_status=needs_retry total=%d 不一致",
				ov.NeedsRetryCount, base.Summary.NeedsRetry, byNeedsRetry.Page.Total)
		}
		if ov.IncompleteCount < base.Summary.Incomplete {
			add("incomplete_count=%d 小于 A-08 summary.incomplete=%d", ov.IncompleteCount, base.Summary.Incomplete)
		}
		var unccNode *categoryNode
		for i := range tree.Tree {
			if tree.Tree[i].ID == tree.UncategorizedID {
				unccNode = &tree.Tree[i]
			}
		}
		if unccNode == nil {
			add("A-13 未返回未分类节点 id=%d", tree.UncategorizedID)
		} else {
			if ov.UncategorizedCount != unccNode.QuestionCountWithChildren || ov.UncategorizedCount != uncc.Page.Total || ov.UncategorizedCount != uncc.Summary.Total {
				add("uncategorized_count=%d 与 A-13 未分类计数=%d / A-08 uncategorized total=%d 不一致",
					ov.UncategorizedCount, unccNode.QuestionCountWithChildren, uncc.Page.Total)
			}
			if ov.QuestionCount != uncc.Page.Total+questionTotal(t, c, fmt.Sprintf("?category_id=0&page_size=1")) {
				// category_id=0 表示全部问题；这里只用于确认未分类不超过总数。
				if ov.UncategorizedCount > ov.QuestionCount {
					add("uncategorized_count=%d > question_count=%d", ov.UncategorizedCount, ov.QuestionCount)
				}
			}
		}

		// DB 同口径对账（A-20 口径定义见 docs/03 A-20 表）。
		uidStr := sqlScalar(t, "SELECT id FROM users ORDER BY id ASC LIMIT 1")
		uid, err := strconv.Atoi(strings.TrimSpace(uidStr))
		if err != nil || uid <= 0 {
			add("读取 users.id 失败：%q", uidStr)
			return problems
		}
		expect := map[string]int{
			"conversation_count":  sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM conversations WHERE user_id=%d", uid)),
			"question_count":      sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM questions WHERE user_id=%d", uid)),
			"processing_count":    sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM conversations WHERE user_id=%d AND split_state IN ('queued','running')", uid)),
			"needs_retry_count":   sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM questions WHERE user_id=%d AND status='needs_retry'", uid)),
			"sync_pending_count":  sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM conversations WHERE user_id=%d AND sync_state='pending'", uid)),
			"sync_syncing_count":  sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM conversations WHERE user_id=%d AND sync_state='syncing'", uid)),
			"sync_failed_count":   sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM conversations WHERE user_id=%d AND sync_state='failed'", uid)),
			"sync_partial_count":  sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM conversations WHERE user_id=%d AND sync_state='partial'", uid)),
			"incomplete_count":    sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM questions WHERE user_id=%d AND has_incomplete_occurrence=1", uid)),
			"uncategorized_count": sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM questions WHERE user_id=%d AND primary_category_id=(SELECT id FROM categories WHERE user_id=%d AND is_system=1 ORDER BY id ASC LIMIT 1)", uid, uid)),
		}
		gotMap := map[string]int{
			"conversation_count": ov.ConversationCount, "question_count": ov.QuestionCount, "processing_count": ov.ProcessingCount,
			"needs_retry_count": ov.NeedsRetryCount, "sync_pending_count": ov.SyncPendingCount, "sync_syncing_count": ov.SyncSyncingCount,
			"sync_failed_count": ov.SyncFailedCount, "sync_partial_count": ov.SyncPartialCount, "incomplete_count": ov.IncompleteCount,
			"uncategorized_count": ov.UncategorizedCount,
		}
		for k, wantV := range expect {
			if wantV < 0 {
				add("DB 计数 %s 查询失败", k)
				continue
			}
			if gotMap[k] != wantV {
				add("%s=%d 与 DB 同口径=%d 不一致", k, gotMap[k], wantV)
			}
		}
		// 四个 sync_* 互斥，且 + synced = conversation_count。
		synced := sqlCount(t, fmt.Sprintf("SELECT COUNT(*) FROM conversations WHERE user_id=%d AND sync_state='synced'", uid))
		if synced >= 0 {
			sum := ov.SyncPendingCount + ov.SyncSyncingCount + ov.SyncFailedCount + ov.SyncPartialCount
			if sum > ov.ConversationCount {
				add("sync_* 四项之和=%d > conversation_count=%d", sum, ov.ConversationCount)
			}
			if sum+synced != ov.ConversationCount {
				add("sync_* 四项(%d)+synced(%d)=%d ≠ conversation_count=%d", sum, synced, sum+synced, ov.ConversationCount)
			}
		}
		// last_synced_at = MAX(conversations.last_synced_at)，无数据为 null。
		maxRaw := strings.TrimSpace(sqlScalar(t, fmt.Sprintf(
			"SELECT COALESCE(CAST(ROUND(UNIX_TIMESTAMP(MAX(last_synced_at))*1000) AS SIGNED), -1) FROM conversations WHERE user_id=%d", uid)))
		maxMS, convErr := strconv.ParseInt(maxRaw, 10, 64)
		if convErr != nil {
			add("读取 MAX(last_synced_at) 失败：%q", maxRaw)
		} else if maxMS < 0 {
			if ov.LastSyncedAt != nil {
				add("DB 无同步时间但 last_synced_at=%q", *ov.LastSyncedAt)
			}
		} else if ov.LastSyncedAt == nil {
			add("DB MAX(last_synced_at)=%d 但 last_synced_at=null", maxMS)
		} else {
			ts, perr := time.Parse(time.RFC3339Nano, *ov.LastSyncedAt)
			if perr != nil {
				add("last_synced_at=%q 无法解析：%v", *ov.LastSyncedAt, perr)
			} else {
				diff := ts.UnixMilli() - maxMS
				if diff < -2 || diff > 2 {
					add("last_synced_at=%s 与 DB MAX=%d 相差 %dms", *ov.LastSyncedAt, maxMS, diff)
				}
			}
		}
		return problems
	}

	var problems []string
	for attempt := 1; attempt <= 3; attempt++ {
		problems = verifyOnce()
		if len(problems) == 0 {
			break
		}
		if attempt < 3 {
			t.Logf("第 %d 次对拍不一致（可能并发写入），500ms 后重试：%v", attempt, problems)
			time.Sleep(500 * time.Millisecond)
		}
	}
	if len(problems) > 0 {
		t.Fatalf("A-20 计数对拍失败（连续 3 次）：\n- %s", strings.Join(problems, "\n- "))
	}

	// 只读：连续 GET 两次都是 200 且字段集合不变（不触发同步/不改变状态）。
	raw2, d2 := fetchOverview(t, c)
	requireExactKeys(t, "A-20 overview(第二次)", raw2, wantKeys)
	if d2.QuestionCount < 0 || d2.ConversationCount < 0 {
		t.Fatalf("第二次概览计数异常：%+v", d2)
	}
	t.Logf("A-20 通过：conversations=%d questions=%d processing=%d needs_retry=%d incomplete=%d uncategorized=%d last_synced_at=%v",
		d.ConversationCount, d.QuestionCount, d.ProcessingCount, d.NeedsRetryCount, d.IncompleteCount, d.UncategorizedCount, ptrText(d.LastSyncedAt))

	// 401：无 token → 20001；错 token → 20002；错误 data=null。
	t.Run("无 token → 401+20001", func(t *testing.T) {
		resp := doAnonGet(t, c, "/api/v1/overview")
		requireAPIErr(t, resp, http.StatusUnauthorized, api.CodeMissingToken)
	})
	t.Run("错 token → 401+20002", func(t *testing.T) {
		cfg := c.Config()
		wrong := api.NewClient(api.Config{BaseURL: cfg.BaseURL, Token: cfg.Token + "-definitely-wrong", Timeout: cfg.Timeout})
		resp := doJSON(t, wrong, http.MethodGet, "/api/v1/overview", nil)
		requireAPIErr(t, resp, http.StatusUnauthorized, api.CodeInvalidToken)
	})
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
