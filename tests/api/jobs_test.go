// Q3-01：A-17 GET /jobs/{id}、A-18 GET /jobs、A-19 POST /jobs/{id}/retry 黑盒 P0 用例。
//
// 数据纪律：所有写操作用 q301- 前缀的自建会话；结束按会话清理（含归并日志）；
// 不重试、不改动库内既有的 failed job（他人/历史数据）。失败重试闭环只用自建 job 的 SQL 夹具。
package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ai-conversation-lens/tests/api"
)

// TestA17_JobDetailShapeAndNotFound 覆盖 A-17 字段集合（与 contracts/a17 样例逐键对拍）与 404+30012 等错误。
func TestA17_JobDetailShapeAndNotFound(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)

	wantKeys := contractKeysAt(t, "a17-job.response.json", "data")
	if len(wantKeys) != 20 {
		t.Fatalf("contracts/a17-job.response.json data 字段数=%d，期望 20：%v", len(wantKeys), wantKeys)
	}

	prefix := "q301-a17-" + api.UniqueSuffix()
	data, jobID := syncWithJob(t, c, prefix, "Q3-01 A-17 字段集合 "+prefix, 4)
	if data.Batch.Inserted != 4 || data.SplitJob == nil {
		t.Fatalf("同步结果异常：inserted=%d split_job=%+v", data.Batch.Inserted, data.SplitJob)
	}
	if data.ConversationID == 0 || data.SplitJob.ID == 0 {
		t.Fatalf("同步未返回 conversation_id/split_job.id")
	}

	requireWorkerRunning(t, c)
	raw, d := waitJobTerminal(t, c, jobID, 60*time.Second)
	if d.Status != "succeeded" && d.Status != "partial" {
		t.Fatalf("自建会话 job %d 终态=%q，期望 succeeded/partial；error=%v", jobID, d.Status, ptrText(d.ErrorMessage))
	}
	requireExactKeys(t, "A-17 job", raw, wantKeys)

	if d.ID != jobID || d.ConversationID != data.ConversationID {
		t.Fatalf("A-17 id/conversation_id=%d/%d，期望 %d/%d", d.ID, d.ConversationID, jobID, data.ConversationID)
	}
	if d.JobType != "split" {
		t.Fatalf("A-17 job_type=%q，期望 split", d.JobType)
	}
	if d.MaxAttempts != 3 || d.Attempt < 1 || d.Attempt > d.MaxAttempts {
		t.Fatalf("A-17 attempt/max_attempts=%d/%d，期望 1..3/3", d.Attempt, d.MaxAttempts)
	}
	if d.FromSeqNo != 0 || d.ToSeqNo != 3 {
		t.Fatalf("A-17 from/to=%d/%d，期望 0/3", d.FromSeqNo, d.ToSeqNo)
	}
	if wantRetry := d.Status == "failed" || d.Status == "partial"; d.CanRetry != wantRetry {
		t.Fatalf("can_retry=%v，status=%q 时期望 %v", d.CanRetry, d.Status, wantRetry)
	}
	requireRFC3339(t, "created_at", d.CreatedAt)
	if d.StartedAt == nil || d.FinishedAt == nil {
		t.Fatalf("终态 job 缺 started_at/finished_at：%v/%v", d.StartedAt, d.FinishedAt)
	}
	started := requireRFC3339(t, "started_at", *d.StartedAt)
	finished := requireRFC3339(t, "finished_at", *d.FinishedAt)
	if finished.Before(started) {
		t.Fatalf("finished_at=%s 早于 started_at=%s", finished, started)
	}
	if d.DurationMS == nil || *d.DurationMS < 0 {
		t.Fatalf("终态 job duration_ms=%v，期望 ≥0", d.DurationMS)
	}
	if d.Provider == nil || d.Model == nil || d.PromptVersion == nil || d.SkillVersion == nil {
		t.Fatalf("终态 job provider/model/prompt_version/skill_version 有 null：%v/%v/%v/%v",
			ptrText(d.Provider), ptrText(d.Model), ptrText(d.PromptVersion), ptrText(d.SkillVersion))
	}
	if d.ErrorCode != nil || d.ErrorMessage != nil {
		// succeeded/partial 允许 partial 带 error_code（如降级 40004），仅当 succeeded 时要求为 null。
		if d.Status == "succeeded" {
			t.Fatalf("succeeded job 的 error_* 应为 null，实际 %q/%q", ptrText(d.ErrorCode), ptrText(d.ErrorMessage))
		}
	}
	if raw["stats"] == nil {
		t.Fatalf("终态 job stats 为 null，期望对象")
	}
	t.Logf("A-17 字段集合通过：id=%d status=%s attempt=%d duration_ms=%d keys=%d", d.ID, d.Status, d.Attempt, *d.DurationMS, len(raw))

	errCases := []struct {
		name   string
		method string
		path   string
		status int
		code   int
	}{
		{"任务不存在 → 404+30012", http.MethodGet, "/api/v1/jobs/999999999", http.StatusNotFound, 30012},
		{"id 非数字 → 400+10001", http.MethodGet, "/api/v1/jobs/abc", http.StatusBadRequest, 10001},
		{"id 为 0 → 400+10001", http.MethodGet, "/api/v1/jobs/0", http.StatusBadRequest, 10001},
		{"id 为负 → 400+10001", http.MethodGet, "/api/v1/jobs/-1", http.StatusBadRequest, 10001},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			resp := doJSON(t, c, tc.method, tc.path, nil)
			requireAPIErr(t, resp, tc.status, tc.code)
		})
	}

	t.Run("无 token → 401+20001", func(t *testing.T) {
		ctxResp := doAnonGet(t, c, fmt.Sprintf("/api/v1/jobs/%d", jobID))
		requireAPIErr(t, ctxResp, http.StatusUnauthorized, api.CodeMissingToken)
	})
}

// TestA18_JobListFiltersAndCursor 覆盖 A-18 过滤、page_size=1 游标翻页不重不漏、坏游标 10005、坏 status 10001。
func TestA18_JobListFiltersAndCursor(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)

	wantDataKeys := contractKeysAt(t, "a18-jobs.response.json", "data")
	wantPageKeys := contractKeysAt(t, "a18-jobs.response.json", "data", "page")
	wantJobKeys := contractKeysAt(t, "a17-job.response.json", "data")

	prefix := "q301-a18-" + api.UniqueSuffix()
	data, jobSplit := syncWithJob(t, c, prefix, "Q3-01 A-18 任务列表 "+prefix, 4)
	convID := data.ConversationID
	requireWorkerRunning(t, c)
	_, d1 := waitJobStatus(t, c, jobSplit, "succeeded", "partial")
	if d1.Status != "succeeded" {
		t.Fatalf("sync job %d 终态=%q，期望 succeeded", jobSplit, d1.Status)
	}

	// 对该会话唯一问题执行 A-12，产生第二条任务（resplit）→ 本会话恰有 2 个 job。
	items := questionsOfConversation(t, c, convID)
	if len(items) != 2 {
		t.Fatalf("4 条消息（2 问）应产生 2 个问题，实际 %d：%v", len(items), itemIDs(items))
	}
	resp := doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/questions/%d/resplit", items[0].ID), map[string]any{})
	api.RequireStatus(t, resp, http.StatusOK)
	api.RequireCode(t, resp, api.CodeOK)
	var rs struct {
		Idempotent bool `json:"idempotent"`
		Job        struct {
			ID uint64 `json:"id"`
		} `json:"job"`
	}
	resp.DecodeData(t, &rs)
	jobResplit := rs.Job.ID
	if rs.Idempotent || jobResplit == 0 || jobResplit == jobSplit {
		t.Fatalf("A-12 应新建 resplit job：idempotent=%v job=%d split=%d", rs.Idempotent, jobResplit, jobSplit)
	}
	_, d2 := waitJobTerminal(t, c, jobResplit, 60*time.Second)
	if d2.Status != "succeeded" {
		t.Fatalf("resplit job %d 终态=%q，期望 succeeded；error=%v", jobResplit, d2.Status, ptrText(d2.ErrorMessage))
	}

	// 与 DB 同口径的期望顺序：created_at DESC, id DESC。（sqlScalar 只取首行，故用 GROUP_CONCAT 单行返回）
	wantOrder := make([]uint64, 0, 2)
	for _, part := range strings.Split(sqlScalar(t, fmt.Sprintf(
		"SELECT COALESCE(GROUP_CONCAT(id ORDER BY created_at DESC, id DESC), '') FROM split_jobs WHERE conversation_id = %d", convID)), ",") {
		var id uint64
		if _, err := fmt.Sscanf(strings.TrimSpace(part), "%d", &id); err == nil && id > 0 {
			wantOrder = append(wantOrder, id)
		}
	}
	if len(wantOrder) != 2 {
		t.Fatalf("会话 %d 期望恰有 2 个 job 行，DB 返回 %v", convID, wantOrder)
	}

	// ---- page_size=1 游标翻页：两页不重不漏 ----
	page1Resp := doJSON(t, c, http.MethodGet, fmt.Sprintf("/api/v1/jobs?conversation_id=%d&page_size=1", convID), nil)
	var page1 struct {
		Items []map[string]any `json:"items"`
		Page  map[string]any   `json:"page"`
	}
	raw1 := requireAPIOK(t, page1Resp, &page1)
	requireExactKeys(t, "A-18 data", raw1, wantDataKeys)
	requireExactKeys(t, "A-18 page", page1.Page, wantPageKeys)
	if len(page1.Items) != 1 {
		t.Fatalf("第 1 页 items=%d，page_size=1 期望 1", len(page1.Items))
	}
	requireExactKeys(t, "A-18 items[0]", page1.Items[0], wantJobKeys)
	if page1.Page["page_size"] != float64(1) || page1.Page["has_more"] != true || page1.Page["total"] != float64(2) {
		t.Fatalf("第 1 页 page=%v，期望 page_size=1 has_more=true total=2", page1.Page)
	}
	cursor1, _ := page1.Page["next_cursor"].(string)
	if cursor1 == "" {
		t.Fatalf("第 1 页 has_more=true 但 next_cursor 为空：%v", page1.Page)
	}
	firstID := mapID(t, page1.Items[0])
	if firstID != wantOrder[0] {
		t.Fatalf("第 1 页 id=%d，按 created_at DESC,id DESC 期望 %d（wantOrder=%v）", firstID, wantOrder[0], wantOrder)
	}

	page2Resp := doJSON(t, c, http.MethodGet, fmt.Sprintf("/api/v1/jobs?conversation_id=%d&page_size=1&cursor=%s", convID, url.QueryEscape(cursor1)), nil)
	var page2 struct {
		Items []map[string]any `json:"items"`
		Page  map[string]any   `json:"page"`
	}
	raw2 := requireAPIOK(t, page2Resp, &page2)
	requireExactKeys(t, "A-18 data(第 2 页)", raw2, wantDataKeys)
	requireExactKeys(t, "A-18 items[0](第 2 页)", page2.Items[0], wantJobKeys)
	if len(page2.Items) != 1 {
		t.Fatalf("第 2 页 items=%d，期望 1", len(page2.Items))
	}
	if page2.Page["has_more"] != false || page2.Page["next_cursor"] != nil {
		t.Fatalf("第 2 页 page=%v，期望 has_more=false next_cursor=null", page2.Page)
	}
	if _, hasTotal := page2.Page["total"]; hasTotal {
		t.Fatalf("后续页 page.total 应省略，实际出现：%v", page2.Page)
	}
	secondID := mapID(t, page2.Items[0])
	if secondID != wantOrder[1] {
		t.Fatalf("第 2 页 id=%d，期望 %d（不重不漏，两页=%d,%d）", secondID, wantOrder[1], firstID, secondID)
	}
	if firstID == secondID {
		t.Fatalf("page_size=1 翻页出现重复 id=%d", firstID)
	}
	// 列表项与 A-17 单查同口径。
	for _, rawItem := range []map[string]any{page1.Items[0], page2.Items[0]} {
		id := mapID(t, rawItem)
		_, detail := getJob(t, c, id)
		if detail.Status != rawItem["status"] || detail.CreatedAt != rawItem["created_at"] || detail.CanRetry != rawItem["can_retry"] {
			t.Fatalf("job %d 的 A-18 列表项与 A-17 详情不一致：item=%v detail=%+v", id, rawItem, detail)
		}
	}

	// ---- conversation_id + 重复 status 过滤 ----
	filtered := listJobsRaw(t, c, fmt.Sprintf("?conversation_id=%d&page_size=10&status=succeeded&status=succeeded", convID), wantDataKeys)
	if filtered.Page["total"] != float64(2) || len(filtered.Items) != 2 {
		t.Fatalf("status=succeeded 重复两次过滤：total=%v items=%d，期望 2/2（重复 status 去重）", filtered.Page["total"], len(filtered.Items))
	}
	for _, it := range filtered.Items {
		if it["status"] != "succeeded" || mapID(t, it) == 0 {
			t.Fatalf("status 过滤返回了非 succeeded 项：%v", it)
		}
		if uint64(it["conversation_id"].(float64)) != convID {
			t.Fatalf("conversation_id 过滤返回了其他会话 job：%v", it)
		}
	}
	none := listJobsRaw(t, c, fmt.Sprintf("?conversation_id=%d&status=failed", convID), wantDataKeys)
	if none.Page["total"] != float64(0) || len(none.Items) != 0 {
		t.Fatalf("status=failed 过滤 total=%v items=%d，期望 0/0", none.Page["total"], len(none.Items))
	}
	if none.Items == nil {
		t.Fatalf("空结果 items 应为 [] 而不是 null")
	}
	// 全局 status 过滤：每条都命中，total 与 DB 同刻计数一致（只对拍总数，不假设库内静态）。
	global := listJobsRaw(t, c, "?status=succeeded&status=partial&page_size=100", wantDataKeys)
	for _, it := range global.Items {
		if it["status"] != "succeeded" && it["status"] != "partial" {
			t.Fatalf("status=succeeded|partial 返回了 %v", it["status"])
		}
	}
	dbCount := sqlInt(t, "SELECT COUNT(*) FROM split_jobs WHERE status IN ('succeeded','partial')")
	if int(global.Page["total"].(float64)) != dbCount {
		// 允许一次并发写入导致的瞬时差；重取一次再对拍。
		global = listJobsRaw(t, c, "?status=succeeded&status=partial&page_size=100", wantDataKeys)
		dbCount = sqlInt(t, "SELECT COUNT(*) FROM split_jobs WHERE status IN ('succeeded','partial')")
	}
	if int(global.Page["total"].(float64)) != dbCount {
		t.Fatalf("全局 status 过滤 total=%v 与 DB 计数=%d 不一致", global.Page["total"], dbCount)
	}

	// ---- 非法参数 ----
	badCases := []struct {
		name   string
		query  string
		status int
		code   int
	}{
		{"坏游标 not-a-cursor", "?cursor=not-a-cursor", http.StatusBadRequest, 10005},
		{"坏游标 base64 后内容非法", "?cursor=" + url.QueryEscape("YWJj"), http.StatusBadRequest, 10005},
		{"page_size=0", "?page_size=0", http.StatusBadRequest, 10005},
		{"page_size=101", "?page_size=101", http.StatusBadRequest, 10005},
		{"page_size 非数字", "?page_size=abc", http.StatusBadRequest, 10005},
		{"status 非法", "?status=bogus", http.StatusBadRequest, 10001},
		{"status 混合非法", "?status=succeeded&status=bogus", http.StatusBadRequest, 10001},
		{"status 大小写敏感", "?status=SUCCEEDED", http.StatusBadRequest, 10001},
		{"conversation_id 非数字", "?conversation_id=abc", http.StatusBadRequest, 10001},
		{"conversation_id=0", "?conversation_id=0", http.StatusBadRequest, 10001},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			resp := doJSON(t, c, http.MethodGet, "/api/v1/jobs"+tc.query, nil)
			requireAPIErr(t, resp, tc.status, tc.code)
		})
	}

	t.Run("无 token → 401+20001", func(t *testing.T) {
		resp := doAnonGet(t, c, "/api/v1/jobs?page_size=1")
		requireAPIErr(t, resp, http.StatusUnauthorized, api.CodeMissingToken)
	})
	t.Logf("A-18 通过：会话 %d 两个 job（split=%d resplit=%d），page_size=1 翻页顺序=%v", convID, jobSplit, jobResplit, wantOrder)
}

// TestA19_RetryErrorsAndIdempotency 覆盖 A-19：succeeded→409+30013、不存在→404+30012、queued/running 幂等不写入。
func TestA19_RetryErrorsAndIdempotency(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)
	requireWorkerRunning(t, c)

	wantDataKeys := contractKeysAt(t, "a19-job-retry.response.json", "data")
	wantJobKeys := contractKeysAt(t, "a19-job-retry.response.json", "data", "job")
	wantIdemJobKeys := contractKeysAt(t, "a19-job-retry.idempotent.response.json", "data", "job")
	if fmt.Sprint(wantDataKeys) != fmt.Sprint([]string{"idempotent", "job"}) {
		t.Fatalf("contracts/a19 data 键=%v，期望 [idempotent job]", wantDataKeys)
	}

	prefix := "q301-a19-" + api.UniqueSuffix()
	data, jobID := syncWithJob(t, c, prefix, "Q3-01 A-19 重试 "+prefix, 2)
	if data.ConversationID == 0 || jobID == 0 {
		t.Fatalf("同步未返回会话/job")
	}
	_, before := waitJobTerminal(t, c, jobID, 60*time.Second)
	if before.Status != "succeeded" {
		t.Fatalf("自建 job 终态=%q，期望 succeeded", before.Status)
	}

	// 1) succeeded → 409 + 30013，状态不变。
	resp := doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/jobs/%d/retry", jobID), nil)
	requireAPIErr(t, resp, http.StatusConflict, 30013)
	rawAfter, after := getJob(t, c, jobID)
	requireExactKeys(t, "A-17 job(重试被拒后)", rawAfter, wantJobKeys)
	if after.Status != "succeeded" || after.Attempt != before.Attempt || ptrText(after.FinishedAt) != ptrText(before.FinishedAt) {
		t.Fatalf("409 后 job 被改动：before=%+v after=%+v", before, after)
	}

	// 2) 不存在/坏 id/未授权。
	errCases := []struct {
		name   string
		method string
		path   string
		status int
		code   int
	}{
		{"任务不存在 → 404+30012（不是 30001）", http.MethodPost, "/api/v1/jobs/999999999/retry", http.StatusNotFound, 30012},
		{"id 非数字 → 400+10001", http.MethodPost, "/api/v1/jobs/abc/retry", http.StatusBadRequest, 10001},
		{"id 为 0 → 400+10001", http.MethodPost, "/api/v1/jobs/0/retry", http.StatusBadRequest, 10001},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			r := doJSON(t, c, tc.method, tc.path, nil)
			requireAPIErr(t, r, tc.status, tc.code)
		})
	}
	t.Run("无 token → 401+20001", func(t *testing.T) {
		ctxResp := doAnonPost(t, c, fmt.Sprintf("/api/v1/jobs/%d/retry", jobID))
		requireAPIErr(t, ctxResp, http.StatusUnauthorized, api.CodeMissingToken)
	})

	// 3) queued 幂等：固定 next_retry_at 在未来，worker 不会领取；attempt/error_* 不得被重置。
	sqlExec(t, fmt.Sprintf(
		"UPDATE split_jobs SET status='queued', attempt=2, error_code='40001', error_message='fixture wait', "+
			"lease_owner=NULL, lease_expires_at=NULL, started_at=NULL, finished_at=NULL, duration_ms=NULL, stats=NULL, "+
			"next_retry_at=UTC_TIMESTAMP(3) + INTERVAL 1 HOUR WHERE id=%d", jobID))
	rawQ, queuedBefore := getJob(t, c, jobID)
	if queuedBefore.Status != "queued" || queuedBefore.Attempt != 2 || ptrText(queuedBefore.ErrorCode) != "40001" || queuedBefore.CanRetry {
		t.Fatalf("queued 夹具未生效：%+v", queuedBefore)
	}
	resp = doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/jobs/%d/retry", jobID), nil)
	var idem struct {
		Idempotent bool      `json:"idempotent"`
		Job        jobDetail `json:"job"`
	}
	rawIdem := requireAPIOK(t, resp, &idem)
	requireExactKeys(t, "A-19 data(queued 幂等)", rawIdem, wantDataKeys)
	requireExactKeys(t, "A-19 data.job(queued 幂等)", rawIdem["job"].(map[string]any), wantIdemJobKeys)
	if !idem.Idempotent {
		t.Fatalf("queued job 重试应 idempotent=true，实际 false")
	}
	if idem.Job.ID != jobID || idem.Job.Status != "queued" || idem.Job.Attempt != 2 ||
		ptrText(idem.Job.ErrorCode) != "40001" || idem.Job.CreatedAt != queuedBefore.CreatedAt {
		t.Fatalf("queued 幂等响应改写了 job：got=%+v before=%+v", idem.Job, queuedBefore)
	}
	_, queuedAfter := getJob(t, c, jobID)
	if queuedAfter.Status != "queued" || queuedAfter.Attempt != 2 || ptrText(queuedAfter.ErrorCode) != "40001" {
		t.Fatalf("queued 幂等命中后库内 job 被写入：%+v", queuedAfter)
	}
	_ = rawQ

	// 4) running 幂等：租约未过期且 lease_owner 为夹具，worker 不会回收/续租；返回当前 running，不重置。
	sqlExec(t, fmt.Sprintf(
		"UPDATE split_jobs SET status='running', attempt=1, error_code=NULL, error_message=NULL, "+
			"lease_owner='q301-fixture', lease_expires_at=UTC_TIMESTAMP(3) + INTERVAL 10 MINUTE, started_at=UTC_TIMESTAMP(3), "+
			"finished_at=NULL, duration_ms=NULL, stats=NULL, next_retry_at=NULL WHERE id=%d", jobID))
	_, runningBefore := getJob(t, c, jobID)
	if runningBefore.Status != "running" || runningBefore.Attempt != 1 || runningBefore.CanRetry {
		t.Fatalf("running 夹具未生效：%+v", runningBefore)
	}
	resp = doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/jobs/%d/retry", jobID), nil)
	idem = struct {
		Idempotent bool      `json:"idempotent"`
		Job        jobDetail `json:"job"`
	}{}
	rawIdem = requireAPIOK(t, resp, &idem)
	requireExactKeys(t, "A-19 data(running 幂等)", rawIdem, wantDataKeys)
	requireExactKeys(t, "A-19 data.job(running 幂等)", rawIdem["job"].(map[string]any), wantIdemJobKeys)
	if !idem.Idempotent || idem.Job.Status != "running" || idem.Job.Attempt != 1 ||
		idem.Job.StartedAt == nil || ptrText(idem.Job.StartedAt) != ptrText(runningBefore.StartedAt) {
		t.Fatalf("running 幂等响应异常：got=%+v before=%+v", idem.Job, runningBefore)
	}
	if idem.Job.CanRetry {
		t.Fatalf("running job 的 can_retry 应为 false")
	}
	_, runningAfter := getJob(t, c, jobID)
	if runningAfter.Status != "running" || runningAfter.Attempt != 1 || ptrText(runningAfter.StartedAt) != ptrText(runningBefore.StartedAt) {
		t.Fatalf("running 幂等命中后 job 被写入：before=%+v after=%+v", runningBefore, runningAfter)
	}
	t.Logf("A-19 通过：succeeded→409/30013、不存在→404/30012、queued/running 幂等不写入（job=%d）", jobID)
}

// TestA19_RetryFailedJobReclaimedClosedLoop 验证 failed（及 partial）job 经 A-19 重试后被 worker 再次领取并终态成功。
// 用自建会话的 job + SQL 夹具模拟“重试耗尽失败/部分成功”，不触碰库内其他人的 failed job。
func TestA19_RetryFailedJobReclaimedClosedLoop(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)
	requireWorkerRunning(t, c)

	wantDataKeys := contractKeysAt(t, "a19-job-retry.response.json", "data")
	wantJobKeys := contractKeysAt(t, "a19-job-retry.response.json", "data", "job")

	prefix := "q301-a19loop-" + api.UniqueSuffix()
	data, jobID := syncWithJob(t, c, prefix, "Q3-01 A-19 失败重试闭环 "+prefix, 4)
	convID := data.ConversationID
	_, initial := waitJobTerminal(t, c, jobID, 60*time.Second)
	if initial.Status != "succeeded" {
		t.Fatalf("初始 job 终态=%q，期望 succeeded", initial.Status)
	}

	runPhase := func(t *testing.T, phase, fixtureStatus, errCode, errMsg string, fixtureAttempt int) {
		t.Helper()
		sqlExec(t, fmt.Sprintf(
			"UPDATE split_jobs SET status='%s', attempt=%d, error_code='%s', error_message='%s', finished_at=UTC_TIMESTAMP(3), "+
				"duration_ms=1234, stats='{\"segments\":1,\"degraded\":true}', lease_owner=NULL, lease_expires_at=NULL, next_retry_at=NULL "+
				"WHERE id=%d", fixtureStatus, fixtureAttempt, errCode, errMsg, jobID))

		rawBefore, failedJob := getJob(t, c, jobID)
		requireExactKeys(t, "A-17 job("+phase+")", rawBefore, wantJobKeys)
		if failedJob.Status != fixtureStatus || failedJob.Attempt != fixtureAttempt || !failedJob.CanRetry {
			t.Fatalf("[%s] 失败夹具未生效：status=%q attempt=%d can_retry=%v", phase, failedJob.Status, failedJob.Attempt, failedJob.CanRetry)
		}
		if ptrText(failedJob.ErrorCode) != errCode || failedJob.ErrorMessage == nil || failedJob.FinishedAt == nil {
			t.Fatalf("[%s] A-17 未回显 error_*/finished_at：%+v", phase, failedJob)
		}

		// A-19 人工重试：同一行重置为 queued，attempt=0，error_* 清空，统计/时间清空。
		resp := doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/jobs/%d/retry", jobID), nil)
		var retry struct {
			Idempotent bool      `json:"idempotent"`
			Job        jobDetail `json:"job"`
		}
		rawRetry := requireAPIOK(t, resp, &retry)
		requireExactKeys(t, "A-19 data("+phase+")", rawRetry, wantDataKeys)
		requireExactKeys(t, "A-19 data.job("+phase+")", rawRetry["job"].(map[string]any), wantJobKeys)
		if retry.Idempotent {
			t.Fatalf("[%s] 首次重试 %s job 应 idempotent=false", phase, fixtureStatus)
		}
		j := retry.Job
		if j.ID != jobID || j.Status != "queued" || j.Attempt != 0 || j.MaxAttempts != 3 {
			t.Fatalf("[%s] 重试响应 job 异常：id=%d status=%q attempt=%d max=%d", phase, j.ID, j.Status, j.Attempt, j.MaxAttempts)
		}
		if j.ErrorCode != nil || j.ErrorMessage != nil || j.StartedAt != nil || j.FinishedAt != nil || j.DurationMS != nil || string(j.Stats) != "null" {
			t.Fatalf("[%s] 重试响应未清空运行态字段：error=%v/%v started=%v finished=%v duration=%v stats=%s",
				phase, ptrText(j.ErrorCode), ptrText(j.ErrorMessage), j.StartedAt, j.FinishedAt, j.DurationMS, string(j.Stats))
		}
		if j.CanRetry {
			t.Fatalf("[%s] 重试后 queued job can_retry 应为 false", phase)
		}
		if j.CreatedAt != failedJob.CreatedAt {
			t.Fatalf("[%s] 重试用例应复用同一行（created_at 变化 %s → %s）", phase, failedJob.CreatedAt, j.CreatedAt)
		}
		if j.JobType != failedJob.JobType || j.ConversationID != convID || ptrText(j.Provider) != ptrText(failedJob.Provider) {
			t.Fatalf("[%s] 重试改写了不可变字段：got=%+v before=%+v", phase, j, failedJob)
		}

		// 等 worker 再次领取并到终态；记录是否亲眼看到 running。
		deadline := time.Now().Add(60 * time.Second)
		sawRunning := false
		var last jobDetail
		for {
			_, d := getJob(t, c, jobID)
			last = d
			if d.Status == "running" && d.Attempt >= 1 {
				sawRunning = true
			}
			if jobTerminalStatus(d.Status) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("[%s] 重试后等待 worker 终态超时（60s），最后 status=%q attempt=%d", phase, d.Status, d.Attempt)
			}
			time.Sleep(100 * time.Millisecond)
		}
		if last.Status != "succeeded" {
			t.Fatalf("[%s] 重试后终态=%q（期望 succeeded，error=%v/%v）", phase, last.Status, ptrText(last.ErrorCode), ptrText(last.ErrorMessage))
		}
		if last.ID != jobID || last.Attempt < 1 || last.Attempt > last.MaxAttempts {
			t.Fatalf("[%s] 重试后 job 身份/attempt 异常：id=%d attempt=%d/%d", phase, last.ID, last.Attempt, last.MaxAttempts)
		}
		if last.StartedAt == nil || last.FinishedAt == nil || last.DurationMS == nil || *last.DurationMS < 0 {
			t.Fatalf("[%s] 重试成功终态缺时间/耗时：%v/%v/%v", phase, last.StartedAt, last.FinishedAt, last.DurationMS)
		}
		if last.ErrorCode != nil || last.ErrorMessage != nil || last.CanRetry || string(last.Stats) == "null" {
			t.Fatalf("[%s] 重试成功终态异常：error=%v/%v can_retry=%v stats=%s", phase, ptrText(last.ErrorCode), ptrText(last.ErrorMessage), last.CanRetry, string(last.Stats))
		}
		if last.CreatedAt != failedJob.CreatedAt {
			t.Fatalf("[%s] 重试后 created_at 变化：%s → %s", phase, failedJob.CreatedAt, last.CreatedAt)
		}
		// 会话下仍只有同一行 job，没有重复入队新的 split job。
		if n := sqlInt(t, fmt.Sprintf("SELECT COUNT(*) FROM split_jobs WHERE conversation_id=%d AND job_type='split'", convID)); n != 1 {
			t.Fatalf("[%s] 会话 %d 的 split job 行数=%d，期望 1（同一行复用）", phase, convID, n)
		}
		// A-18 也能看到同一 job 已成功。
		list := listJobsRaw(t, c, fmt.Sprintf("?conversation_id=%d&status=succeeded", convID), contractKeysAt(t, "a18-jobs.response.json", "data"))
		if list.Page["total"] != float64(1) || len(list.Items) != 1 || mapID(t, list.Items[0]) != jobID {
			t.Fatalf("[%s] A-18 未返回重试成功的同一 job=%d：total=%v items=%d", phase, jobID, list.Page["total"], len(list.Items))
		}
		t.Logf("[%s] A-19 闭环通过：job=%d %s→retry(queued,attempt=0)→%s(attempt=%d,sawRunning=%v,duration_ms=%d)",
			phase, jobID, fixtureStatus, last.Status, last.Attempt, sawRunning, *last.DurationMS)
	}

	t.Run("failed→retry→worker再领取→succeeded", func(t *testing.T) {
		runPhase(t, "failed", "failed", "40001", "fixture failed after max attempts", 3)
	})
	t.Run("partial→retry→worker再领取→succeeded", func(t *testing.T) {
		runPhase(t, "partial", "partial", "40004", "fixture partial degraded", 1)
	})

	// 重试成功后片段仍完整覆盖会话消息，问题可查。
	items := questionsOfConversation(t, c, convID)
	if len(items) == 0 {
		t.Fatalf("重试成功后 A-08 按会话查不到问题")
	}
	d := detailOf(t, c, items[0].ID)
	if len(d.Occurrences) == 0 {
		t.Fatalf("重试成功后问题 %d 无片段", d.ID)
	}
}

// waitJobStatus 是 waitJob 的别名，便于语义化调用。
func waitJobStatus(t *testing.T, c *api.Client, id uint64, allowed ...string) (map[string]any, jobDetail) {
	t.Helper()
	return waitJob(t, c, id, 60*time.Second, allowed...)
}

func mapID(t *testing.T, obj map[string]any) uint64 {
	t.Helper()
	v, ok := obj["id"].(float64)
	if !ok || v <= 0 {
		t.Fatalf("对象缺少正整数 id：%v", obj)
	}
	return uint64(v)
}
