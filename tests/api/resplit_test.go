// Q3-01：A-12 POST /questions/{id}/resplit 黑盒 P0 用例。
// 覆盖 queued/running 幂等 idempotent=true、终态 job 复用同一行 idempotent=false 且重置 queued、
// 30008/30013/30001，以及 A-10 人工标题/分类在 resplit 重建后保留。
package api_test

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ai-conversation-lens/tests/api"
)

type resplitJobRef struct {
	ID             uint64 `json:"id"`
	ConversationID uint64 `json:"conversation_id"`
	JobType        string `json:"job_type"`
	Status         string `json:"status"`
	FromSeqNo      int    `json:"from_seq_no"`
	ToSeqNo        int    `json:"to_seq_no"`
	Attempt        int    `json:"attempt"`
	MaxAttempts    int    `json:"max_attempts"`
	CreatedAt      string `json:"created_at"`
}

type resplitData struct {
	Idempotent       bool          `json:"idempotent"`
	Job              resplitJobRef `json:"job"`
	RemovedQuestions int64         `json:"removed_questions"`
	KeptQuestions    int64         `json:"kept_questions"`
}

var (
	resplitDataKeys = []string{"idempotent", "job", "kept_questions", "removed_questions"}
	resplitJobKeys  = []string{"attempt", "conversation_id", "created_at", "from_seq_no", "id", "job_type", "max_attempts", "status", "to_seq_no"}
)

// doResplit 调用 A-12 并严格校验 200/code 0/data 与 job 字段集合（docs/03 A-12 v1.3.3）。
func doResplit(t *testing.T, c *api.Client, questionID uint64) (resplitData, map[string]any) {
	t.Helper()
	resp := doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/questions/%d/resplit", questionID), map[string]any{})
	var out resplitData
	raw := requireAPIOK(t, resp, &out)
	requireExactKeys(t, "A-12 data", raw, resplitDataKeys)
	jobMap, ok := raw["job"].(map[string]any)
	if !ok {
		t.Fatalf("A-12 data.job 不是对象：%v", raw["job"])
	}
	requireExactKeys(t, "A-12 data.job", jobMap, resplitJobKeys)
	return out, raw
}

// TestA12_ResplitIdempotentAndTerminalReuse 覆盖 A-12 幂等与终态复用规则。
func TestA12_ResplitIdempotentAndTerminalReuse(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)
	requireWorkerRunning(t, c)

	prefix := "q304-idem-" + api.UniqueSuffix()
	data, jobSplit := syncWithJob(t, c, prefix, "Q3-01 A-12 幂等 "+prefix, 4)
	convID := data.ConversationID
	_, splitDone := waitJobTerminal(t, c, jobSplit, 60*time.Second)
	if splitDone.Status != "succeeded" {
		t.Fatalf("初始 split job 终态=%q，期望 succeeded", splitDone.Status)
	}
	items := questionsOfConversation(t, c, convID)
	if len(items) != 2 {
		t.Fatalf("4 条消息应产生 2 个问题，实际 %d", len(items))
	}
	qA, qB := items[0].ID, items[1].ID

	// 让 qA 成为人工值问题（A-10 标题），它会在 resplit 中被保留并作为再次调用 A-12 的入口。
	suffix := fmt.Sprintf("%06d", time.Now().UnixNano()%1000000)
	manualTitle := "人工标题Q3" + suffix
	patch := doJSON(t, c, http.MethodPatch, fmt.Sprintf("/api/v1/questions/%d", qA), map[string]any{"title": manualTitle})
	var patched mainPatchResult
	requireAPIOK(t, patch, &patched)
	if patched.Title != manualTitle || patched.TitleSource != "manual" {
		t.Fatalf("A-10 设置人工标题失败：%+v", patched)
	}

	// ---- 1) 终态 split job 之后首次 A-12：新建 resplit job，idempotent=false，删除 1/保留 1 ----
	first, _ := doResplit(t, c, qB)
	if first.Idempotent {
		t.Fatalf("首次 resplit 应 idempotent=false，实际 true")
	}
	if first.Job.ID == 0 || first.Job.ID == jobSplit {
		t.Fatalf("首次 resplit job.id=%d，应新建且不同于 split job %d", first.Job.ID, jobSplit)
	}
	if first.Job.ConversationID != convID || first.Job.JobType != "resplit" || first.Job.Status != "queued" {
		t.Fatalf("首次 resplit job 字段异常：%+v", first.Job)
	}
	if first.Job.FromSeqNo != 0 || first.Job.ToSeqNo != 3 || first.Job.Attempt != 0 || first.Job.MaxAttempts != 3 {
		t.Fatalf("首次 resplit job 边界/次数异常：%+v", first.Job)
	}
	requireRFC3339(t, "A-12 job.created_at", first.Job.CreatedAt)
	if first.RemovedQuestions != 1 || first.KeptQuestions != 1 {
		t.Fatalf("首次 resplit removed/kept=%d/%d，期望 1/1", first.RemovedQuestions, first.KeptQuestions)
	}
	jobID := first.Job.ID
	createdAt := first.Job.CreatedAt
	jobCount := func() int {
		return sqlInt(t, fmt.Sprintf("SELECT COUNT(*) FROM split_jobs WHERE conversation_id=%d", convID))
	}
	resplitRows := func() int {
		return sqlInt(t, fmt.Sprintf("SELECT COUNT(*) FROM split_jobs WHERE conversation_id=%d AND job_type='resplit'", convID))
	}
	baseJobRows := jobCount()
	if resplitRows() != 1 {
		t.Fatalf("首次 resplit 后 resplit 行数=%d，期望 1", resplitRows())
	}

	// 立即把 job 固定为 queued + next_retry_at 未来（worker 不会领取；即使已领取，本 UPDATE 后状态也确定）。
	pinJobQueuedFuture(t, jobID, 1, "40001", "fixture waiting retry")
	// 人工值问题 qA 必须仍在（被保留），可作为再次调用 A-12 的入口。
	if d := detailOf(t, c, qA); d.Title != manualTitle || d.TitleSource != "manual" {
		t.Fatalf("resplit 删除后人工值问题 qA 被改动：%+v", d)
	}

	// ---- 2) queued 幂等：返回同一 job，idempotent=true，不重置 attempt/error，不删除不计数 ----
	second, _ := doResplit(t, c, qA)
	if !second.Idempotent {
		t.Fatalf("queued 时 A-12 应 idempotent=true，实际 false：%+v", second)
	}
	if second.Job.ID != jobID || second.Job.Status != "queued" || second.Job.Attempt != 1 || second.Job.JobType != "resplit" {
		t.Fatalf("queued 幂等返回 job 异常：%+v", second.Job)
	}
	if second.Job.CreatedAt != createdAt || second.Job.FromSeqNo != 0 || second.Job.ToSeqNo != 3 || second.Job.MaxAttempts != 3 {
		t.Fatalf("queued 幂等改写了 job 字段：%+v", second.Job)
	}
	if second.RemovedQuestions != 0 || second.KeptQuestions != 0 {
		t.Fatalf("queued 幂等 removed/kept=%d/%d，期望 0/0", second.RemovedQuestions, second.KeptQuestions)
	}
	if jobCount() != baseJobRows || resplitRows() != 1 {
		t.Fatalf("queued 幂等后 job 行数变化：总=%d（期望 %d） resplit=%d（期望 1）", jobCount(), baseJobRows, resplitRows())
	}
	if d := detailOf(t, c, qA); d.Title != manualTitle || d.OccurrenceCount < 1 {
		t.Fatalf("queued 幂等不应删除问题：qA=%+v", d)
	}

	// ---- 3) running 幂等：返回当前 running job，idempotent=true，不做写入 ----
	pinJobRunningFixture(t, jobID, 1)
	third, _ := doResplit(t, c, qA)
	if !third.Idempotent {
		t.Fatalf("running 时 A-12 应 idempotent=true，实际 false：%+v", third)
	}
	if third.Job.ID != jobID || third.Job.Status != "running" || third.Job.Attempt != 1 || third.Job.CreatedAt != createdAt {
		t.Fatalf("running 幂等返回 job 异常：%+v", third.Job)
	}
	if third.RemovedQuestions != 0 || third.KeptQuestions != 0 {
		t.Fatalf("running 幂等 removed/kept=%d/%d，期望 0/0", third.RemovedQuestions, third.KeptQuestions)
	}
	if state := sqlScalar(t, fmt.Sprintf("SELECT CONCAT(status,'|',attempt,'|',COALESCE(lease_owner,'NULL')) FROM split_jobs WHERE id=%d", jobID)); state != "running|1|q304-fixture" {
		t.Fatalf("running 幂等后 DB 行被改动：%q", state)
	}
	if d := detailOf(t, c, qA); d.Title != manualTitle {
		t.Fatalf("running 幂等不应改动问题：%+v", d)
	}

	// ---- 4) 终态 job 复用同一行：failed → queued、attempt=0、idempotent=false、清 error/lease/时间/统计 ----
	// worker 每秒领取一次 queued job，响应返回后可能已被领取；因此循环最多 6 次，直到某次在 DB 中
	// 直接观察到重置后的 queued 行（状态在响应事务提交时确定；worker 若抢先领取则等终态后重来）。
	var fourth resplitData
	observedReset := false
	var lastRowState string
	for attempt := 1; attempt <= 6; attempt++ {
		sqlExec(t, fmt.Sprintf(
			"UPDATE split_jobs SET status='failed', attempt=3, error_code='40001', error_message='fixture failed', "+
				"lease_owner=NULL, lease_expires_at=NULL, next_retry_at=NULL, started_at=UTC_TIMESTAMP(3) - INTERVAL 2 SECOND, "+
				"finished_at=UTC_TIMESTAMP(3), duration_ms=2000, stats='{\"segments\":1}' WHERE id=%d", jobID))
		rowsBefore := jobCount()

		fourth, _ = doResplit(t, c, qA)
		if fourth.Idempotent {
			t.Fatalf("终态 job 复用应 idempotent=false，实际 true")
		}
		if fourth.Job.ID != jobID {
			t.Fatalf("终态复用必须返回同一 job.id=%d，实际 %d（不得新增行）", jobID, fourth.Job.ID)
		}
		if fourth.Job.Status != "queued" || fourth.Job.Attempt != 0 || fourth.Job.MaxAttempts != 3 {
			t.Fatalf("终态复用后 job 应为 queued/attempt=0/max=3：%+v", fourth.Job)
		}
		if fourth.Job.JobType != "resplit" || fourth.Job.ConversationID != convID || fourth.Job.FromSeqNo != 0 || fourth.Job.ToSeqNo != 3 {
			t.Fatalf("终态复用改写了 job 边界/类型：%+v", fourth.Job)
		}
		if fourth.Job.CreatedAt != createdAt {
			t.Fatalf("终态复用不应改 created_at：原 %s → 现 %s", createdAt, fourth.Job.CreatedAt)
		}
		if fourth.KeptQuestions != 1 {
			t.Fatalf("终态复用 kept_questions=%d，期望 1（人工值 qA）", fourth.KeptQuestions)
		}
		if fourth.RemovedQuestions < 0 {
			t.Fatalf("removed_questions=%d 非法", fourth.RemovedQuestions)
		}
		if jobCount() != rowsBefore || resplitRows() != 1 {
			t.Fatalf("终态复用后 job 行数变化：总=%d（期望 %d） resplit=%d（期望 1）", jobCount(), rowsBefore, resplitRows())
		}

		lastRowState = strings.TrimSpace(sqlScalar(t, fmt.Sprintf(
			"SELECT CONCAT(status,'|',attempt,'|',COALESCE(error_code,'NULL'),'|',COALESCE(error_message,'NULL'),'|',"+
				"COALESCE(lease_owner,'NULL'),'|',COALESCE(lease_expires_at,'NULL'),'|',COALESCE(started_at,'NULL'),'|',"+
				"COALESCE(finished_at,'NULL'),'|',COALESCE(duration_ms,'NULL'),'|',COALESCE(CAST(stats AS CHAR),'NULL'),'|',priority,'|',"+
				"(next_retry_at IS NULL OR next_retry_at <= UTC_TIMESTAMP(3))) FROM split_jobs WHERE id=%d", jobID)))
		if lastRowState == "queued|0|NULL|NULL|NULL|NULL|NULL|NULL|NULL|NULL|3|1" {
			observedReset = true
			break
		}
		// 已被 worker 领取：等它跑完再重做 failed 夹具（只动本用例自建的同一行）。
		t.Logf("第 %d 次复用探针：响应已确认重置，DB 行已被 worker 领取（%s），等终态后重试观察 queued 行", attempt, lastRowState)
		_, term := waitJobTerminal(t, c, jobID, 60*time.Second)
		if term.Status != "succeeded" {
			t.Fatalf("重试 resplit job 终态=%q，期望 succeeded", term.Status)
		}
	}
	if !observedReset {
		t.Logf("未直接观察到 queued 行（worker 领取太快）；响应已证明同一行被重置为 queued，最后一次 DB 行=%s", lastRowState)
	}

	// 等 worker 领取并真正重建；验证仍复用同一行、终态成功、人工值保留。
	_, rebuilt := waitJobTerminal(t, c, jobID, 60*time.Second)
	if rebuilt.Status != "succeeded" {
		t.Fatalf("复用后的 resplit job 终态=%q，期望 succeeded；error=%v", rebuilt.Status, ptrText(rebuilt.ErrorMessage))
	}
	if rebuilt.ID != jobID || rebuilt.JobType != "resplit" || rebuilt.Attempt < 1 || rebuilt.CreatedAt != createdAt {
		t.Fatalf("复用 job 重建后字段异常：%+v（created_at 应为 %s）", rebuilt, createdAt)
	}
	dA := detailOf(t, c, qA)
	if dA.Title != manualTitle || dA.TitleSource != "manual" {
		t.Fatalf("resplit 重建后人工标题/来源丢失：%+v", dA)
	}
	finalItems := questionsOfConversation(t, c, convID)
	ids := itemIDs(finalItems)
	if len(finalItems) != 2 {
		t.Fatalf("resplit 重建后会话问题数=%d（%v），期望 2（人工值 qA + 重建的 1 个自动问题）", len(finalItems), ids)
	}
	for _, id := range ids {
		if id == qB {
			t.Fatalf("旧自动问题 %d 应被删除后重建为新 id，实际仍存在（ids=%v）", qB, ids)
		}
	}
	t.Logf("A-12 幂等/复用通过：conv=%d resplit job=%d（queued/running 幂等、failed 复用同一行后重建 succeeded），removed=%d kept=%d，最终问题=%v",
		convID, jobID, fourth.RemovedQuestions, fourth.KeptQuestions, ids)
}

// TestA12_ResplitPreservesManualValuesAndRebuilds 覆盖 A-10 人工标题/分类在 resplit 后保留、自动值问题从 0 重建。
func TestA12_ResplitPreservesManualValuesAndRebuilds(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)
	requireWorkerRunning(t, c)

	prefix := "q304-manual-" + api.UniqueSuffix()
	data, jobSplit := syncWithJob(t, c, prefix, "Q3-01 A-12 保留人工值 "+prefix, 6)
	convID := data.ConversationID
	_, splitDone := waitJobTerminal(t, c, jobSplit, 60*time.Second)
	if splitDone.Status != "succeeded" {
		t.Fatalf("初始 split job 终态=%q，期望 succeeded", splitDone.Status)
	}
	items := questionsOfConversation(t, c, convID)
	if len(items) != 3 {
		t.Fatalf("6 条消息应产生 3 个问题，实际 %d", len(items))
	}
	q1, q2, q3 := items[0].ID, items[1].ID, items[2].ID
	known := []uint64{q1, q2, q3}

	var catID uint64
	t.Cleanup(func() {
		if catID != 0 {
			delCatBestEffort(t, c, catID)
		}
		cleanupConversationData(t, convID, known)
	})

	suffix := fmt.Sprintf("%06d", time.Now().UnixNano()%1000000)
	cat, catResp := createCategory(t, c, "R"+suffix, 0)
	if catResp.Status != http.StatusCreated {
		t.Fatalf("A-14 建目录 HTTP=%d body=%s", catResp.Status, catResp.Body)
	}
	catID = cat.ID
	titleA := "人工标题甲" + suffix
	titleB := "人工标题乙" + suffix

	// q1：人工标题 + 人工分类；q2：仅人工标题（分类仍为自动）；q3：保持自动值（应被删除重建）。
	p1 := doJSON(t, c, http.MethodPatch, fmt.Sprintf("/api/v1/questions/%d", q1), map[string]any{"title": titleA, "category_ids": []uint64{catID}})
	var patchA mainPatchResult
	requireAPIOK(t, p1, &patchA)
	if patchA.Title != titleA || patchA.TitleSource != "manual" {
		t.Fatalf("A-10 q1 设置失败：%+v", patchA)
	}
	p2 := doJSON(t, c, http.MethodPatch, fmt.Sprintf("/api/v1/questions/%d", q2), map[string]any{"title": titleB})
	var patchB mainPatchResult
	requireAPIOK(t, p2, &patchB)
	if patchB.Title != titleB || patchB.TitleSource != "manual" {
		t.Fatalf("A-10 q2 设置失败：%+v", patchB)
	}

	beforeA := detailOf(t, c, q1)
	beforeB := detailOf(t, c, q2)
	metaA := snapshotLinkMeta(beforeA)
	metaB := snapshotLinkMeta(beforeB)
	if len(beforeA.Categories) != 1 || beforeA.Categories[0].ID != catID || beforeA.Categories[0].Source != "manual" || !beforeA.Categories[0].IsPrimary {
		t.Fatalf("q1 人工分类夹具未生效：%+v", beforeA.Categories)
	}
	occA := beforeA.Occurrences[0].ID
	occB := beforeB.Occurrences[0].ID
	if utf8.RuneCountInString(titleA) > 40 || utf8.RuneCountInString(titleB) > 40 {
		t.Fatalf("人工标题夹具超长")
	}

	// 调 A-12（以自动值问题 q3 为入口）：删除 q3，保留 q1/q2，入队 resplit。
	rs, _ := doResplit(t, c, q3)
	if rs.Idempotent {
		t.Fatalf("初始 resplit 应 idempotent=false")
	}
	if rs.Job.JobType != "resplit" || rs.Job.Status != "queued" || rs.Job.FromSeqNo != 0 || rs.Job.ToSeqNo != 5 || rs.Job.Attempt != 0 || rs.Job.MaxAttempts != 3 {
		t.Fatalf("A-12 响应 job 异常：%+v", rs.Job)
	}
	if rs.RemovedQuestions != 1 || rs.KeptQuestions != 2 {
		t.Fatalf("A-12 removed/kept=%d/%d，期望 1/2（删 q3，保留 q1 与 q2）", rs.RemovedQuestions, rs.KeptQuestions)
	}
	requireRFC3339(t, "A-12 job.created_at", rs.Job.CreatedAt)
	if rs.Job.ID == 0 || rs.Job.ConversationID != convID {
		t.Fatalf("A-12 job id/conversation_id 异常：%+v", rs.Job)
	}

	_, done := waitJobTerminal(t, c, rs.Job.ID, 60*time.Second)
	if done.Status != "succeeded" {
		t.Fatalf("resplit job %d 终态=%q，期望 succeeded；error=%v", rs.Job.ID, done.Status, ptrText(done.ErrorMessage))
	}

	// q1：人工标题 + 人工分类 + 原片段整套保留。
	afterA := detailOf(t, c, q1)
	requireSameMeta(t, "resplit 后人工标题+分类问题 q1", metaA, snapshotLinkMeta(afterA))
	if afterA.Title != titleA || afterA.TitleSource != "manual" {
		t.Fatalf("resplit 后 q1 人工标题丢失：title=%q source=%q", afterA.Title, afterA.TitleSource)
	}
	if len(afterA.Occurrences) != 1 || afterA.Occurrences[0].ID != occA {
		t.Fatalf("resplit 后 q1 片段被替换：before=%d after=%v", occA, occurrenceRanges(afterA.Occurrences))
	}
	// q2：人工标题保留、原片段保留、自动分类不变。
	afterB := detailOf(t, c, q2)
	requireSameMeta(t, "resplit 后人工标题问题 q2", metaB, snapshotLinkMeta(afterB))
	if afterB.Title != titleB || afterB.TitleSource != "manual" {
		t.Fatalf("resplit 后 q2 人工标题丢失：title=%q source=%q", afterB.Title, afterB.TitleSource)
	}
	if len(afterB.Occurrences) != 1 || afterB.Occurrences[0].ID != occB {
		t.Fatalf("resplit 后 q2 片段被替换：before=%d after=%v", occB, occurrenceRanges(afterB.Occurrences))
	}
	// q3：自动值问题已删除，旧 id 404+30001。
	requireAPIErr(t, doJSON(t, c, http.MethodGet, fmt.Sprintf("/api/v1/questions/%d", q3), nil), http.StatusNotFound, 30001)

	// 重建出的自动问题覆盖原 q3 的区间 [4,5]，是新 id。
	finalItems := questionsOfConversation(t, c, convID)
	if len(finalItems) != 3 {
		t.Fatalf("resplit 后会话问题数=%d，期望 3（q1+q2+重建 1）", len(finalItems))
	}
	var newAuto *questionItem
	for i := range finalItems {
		switch finalItems[i].ID {
		case q1, q2:
		case q3:
			t.Fatalf("旧自动问题 q3=%d 仍出现在 A-08", q3)
		default:
			newAuto = &finalItems[i]
		}
	}
	if newAuto == nil {
		t.Fatalf("resplit 未重建被删除的自动问题（ids=%v）", itemIDs(finalItems))
	}
	known = append(known, newAuto.ID)
	dNew := detailOf(t, c, newAuto.ID)
	if len(dNew.Occurrences) != 1 || dNew.Occurrences[0].StartSeqNo != 4 || dNew.Occurrences[0].EndSeqNo != 5 {
		t.Fatalf("重建问题片段=%v，期望 1 段 [4-5]", occurrenceRanges(dNew.Occurrences))
	}
	if dNew.TitleSource == "manual" || newAuto.TitleIsManual {
		t.Fatalf("重建出的自动问题不应是 manual：title_source=%q", dNew.TitleSource)
	}
	// 全量覆盖：3 个问题片段连续覆盖 seq 0..5，不重叠不留缝。
	type seg struct{ start, end int }
	segs := make([]seg, 0, 3)
	for _, id := range []uint64{q1, q2, newAuto.ID} {
		for _, o := range detailOf(t, c, id).Occurrences {
			segs = append(segs, seg{o.StartSeqNo, o.EndSeqNo})
		}
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].start < segs[j].start })
	if len(segs) != 3 || segs[0].start != 0 || segs[0].end != 1 || segs[1].start != 2 || segs[1].end != 3 || segs[2].start != 4 || segs[2].end != 5 {
		t.Fatalf("resplit 后片段覆盖=%v，期望 [0-1][2-3][4-5]", segs)
	}

	// 目录计数：自建目录仍只挂 q1；A-13 与 A-08 对拍；全局 total 与 A-13 合计一致。
	if got := questionTotal(t, c, fmt.Sprintf("?category_id=%d&include_children=true", catID)); got != 1 {
		t.Fatalf("resplit 后目录 %d 子树问题数=%d，期望 1（仅 q1）", catID, got)
	}
	if got := questionTotal(t, c, fmt.Sprintf("?category_id=%d&include_children=false", catID)); got != 1 {
		t.Fatalf("resplit 后目录 %d 直接问题数=%d，期望 1", catID, got)
	}
	tree := categoryTree(t, c, "")
	var catNode *categoryNode
	for i := range tree.Tree {
		if tree.Tree[i].ID == catID {
			catNode = &tree.Tree[i]
		}
	}
	if catNode == nil || catNode.QuestionCount != 1 || catNode.QuestionCountWithChildren != 1 {
		t.Fatalf("A-13 自建目录计数异常：%+v", catNode)
	}
	all := listQuestions(t, c, "?page_size=1")
	if all.Page.Total != treeTotals(tree) {
		t.Fatalf("resplit 后 A-08 全量 total=%d 与 A-13 合计=%d 不一致", all.Page.Total, treeTotals(tree))
	}

	// 收尾：A-16 删自建目录（q1 迁未分类），清会话数据并确认无残留。
	delResp := doJSON(t, c, http.MethodDelete, fmt.Sprintf("/api/v1/categories/%d", catID), nil)
	var del categoryDeleteResult
	requireAPIOK(t, delResp, &del)
	catID = 0
	if del.AffectedQuestions != 1 {
		t.Fatalf("A-16 删目录 affected_questions=%d，期望 1（仅 q1）", del.AffectedQuestions)
	}
	cleanupConversationData(t, convID, known)
	if left := questionTotal(t, c, fmt.Sprintf("?conversation_id=%d", convID)); left != 0 {
		t.Fatalf("清理后仍残留本会话问题 %d 个", left)
	}
	t.Logf("A-12 保留人工值/重建通过：conv=%d q1=%d(标题+分类 manual) q2=%d(标题 manual) 旧q3=%d 新自动问题=%d",
		convID, q1, q2, q3, newAuto.ID)
}

// TestA12_ResplitErrors 覆盖 A-12 的 30008（会话已删）、30013（无可整理消息）、30001（问题不存在）与 10001。
func TestA12_ResplitErrors(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)
	requireWorkerRunning(t, c)

	// 30001 / 10001：不依赖数据。
	errCases := []struct {
		name   string
		path   string
		status int
		code   int
	}{
		{"问题不存在 → 404+30001", "/api/v1/questions/999999999/resplit", http.StatusNotFound, 30001},
		{"问题 id 非数字 → 400+10001", "/api/v1/questions/abc/resplit", http.StatusBadRequest, 10001},
		{"问题 id 为 0 → 400+10001", "/api/v1/questions/0/resplit", http.StatusBadRequest, 10001},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			requireAPIErr(t, doJSON(t, c, http.MethodPost, tc.path, map[string]any{}), tc.status, tc.code)
		})
	}
	t.Run("无 token → 401+20001", func(t *testing.T) {
		requireAPIErr(t, doAnonPost(t, c, "/api/v1/questions/999999999/resplit"), http.StatusUnauthorized, api.CodeMissingToken)
	})

	// 30013：问题存在但已无片段（会话没有可整理的消息）→ 409+30013，不创建新 job。
	t.Run("30013 无片段 → 409+30013", func(t *testing.T) {
		prefix := "q304-nofrag-" + api.UniqueSuffix()
		data, jobID := syncWithJob(t, c, prefix, "Q3-01 A-12 无片段 "+prefix, 2)
		convID := data.ConversationID
		_, done := waitJobTerminal(t, c, jobID, 60*time.Second)
		if done.Status != "succeeded" {
			t.Fatalf("前置 job 终态=%q，期望 succeeded", done.Status)
		}
		items := questionsOfConversation(t, c, convID)
		if len(items) != 1 {
			t.Fatalf("前置会话应有 1 个问题，实际 %d", len(items))
		}
		qid := items[0].ID
		t.Cleanup(func() { cleanupConversationData(t, convID, []uint64{qid}) })
		jobsBefore := sqlInt(t, fmt.Sprintf("SELECT COUNT(*) FROM split_jobs WHERE conversation_id=%d", convID))
		sqlExec(t, fmt.Sprintf("DELETE FROM question_occurrences WHERE question_id=%d", qid))
		resp := doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/questions/%d/resplit", qid), map[string]any{})
		requireAPIErr(t, resp, http.StatusConflict, 30013)
		if got := sqlInt(t, fmt.Sprintf("SELECT COUNT(*) FROM split_jobs WHERE conversation_id=%d", convID)); got != jobsBefore {
			t.Fatalf("30013 不应入队新 job：before=%d after=%d", jobsBefore, got)
		}
	})

	// 30008：所属会话行已删除 → 404+30008，不创建新 job。
	t.Run("30008 会话已删 → 404+30008", func(t *testing.T) {
		prefix := "q304-noconv-" + api.UniqueSuffix()
		data, jobID := syncWithJob(t, c, prefix, "Q3-01 A-12 会话已删 "+prefix, 2)
		convID := data.ConversationID
		_, done := waitJobTerminal(t, c, jobID, 60*time.Second)
		if done.Status != "succeeded" {
			t.Fatalf("前置 job 终态=%q，期望 succeeded", done.Status)
		}
		items := questionsOfConversation(t, c, convID)
		if len(items) != 1 {
			t.Fatalf("前置会话应有 1 个问题，实际 %d", len(items))
		}
		qid := items[0].ID
		t.Cleanup(func() { cleanupConversationData(t, convID, []uint64{qid}) })
		sqlExec(t, fmt.Sprintf("DELETE FROM conversations WHERE id=%d", convID))
		resp := doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/questions/%d/resplit", qid), map[string]any{})
		requireAPIErr(t, resp, http.StatusNotFound, 30008)
		v := strings.TrimSpace(resp.Envelope.Message)
		if v == "" {
			t.Fatalf("30008 message 为空")
		}
		if got := sqlInt(t, fmt.Sprintf("SELECT COUNT(*) FROM split_jobs WHERE conversation_id=%d AND job_type='resplit'", convID)); got != 0 {
			t.Fatalf("30008 不应入队 resplit job，实际 %d 行", got)
		}
	})
}

// ---------- SQL 夹具（仅用于本用例自建 job 行） ----------

func pinJobQueuedFuture(t *testing.T, jobID uint64, attempt int, errCode, errMsg string) {
	t.Helper()
	sqlExec(t, fmt.Sprintf(
		"UPDATE split_jobs SET status='queued', attempt=%d, error_code='%s', error_message='%s', "+
			"lease_owner=NULL, lease_expires_at=NULL, started_at=NULL, finished_at=NULL, duration_ms=NULL, stats=NULL, "+
			"next_retry_at=UTC_TIMESTAMP(3) + INTERVAL 1 HOUR WHERE id=%d", attempt, errCode, errMsg, jobID))
	got := sqlScalar(t, fmt.Sprintf(
		"SELECT CONCAT(status,'|',attempt,'|',(next_retry_at > UTC_TIMESTAMP(3)),'|',COALESCE(error_code,'NULL')) FROM split_jobs WHERE id=%d", jobID))
	want := fmt.Sprintf("queued|%d|1|%s", attempt, errCode)
	if strings.TrimSpace(got) != want {
		t.Fatalf("queued 夹具未生效：got=%q want=%q", got, want)
	}
}

func pinJobRunningFixture(t *testing.T, jobID uint64, attempt int) {
	t.Helper()
	sqlExec(t, fmt.Sprintf(
		"UPDATE split_jobs SET status='running', attempt=%d, error_code=NULL, error_message=NULL, "+
			"lease_owner='q304-fixture', lease_expires_at=UTC_TIMESTAMP(3) + INTERVAL 10 MINUTE, "+
			"started_at=UTC_TIMESTAMP(3), finished_at=NULL, duration_ms=NULL, stats=NULL, next_retry_at=NULL WHERE id=%d", attempt, jobID))
	got := sqlScalar(t, fmt.Sprintf(
		"SELECT CONCAT(status,'|',attempt,'|',COALESCE(lease_owner,'NULL')) FROM split_jobs WHERE id=%d", jobID))
	want := fmt.Sprintf("running|%d|q304-fixture", attempt)
	if strings.TrimSpace(got) != want {
		t.Fatalf("running 夹具未生效：got=%q want=%q", got, want)
	}
}
