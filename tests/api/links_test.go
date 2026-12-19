// Q3-01：A-22 移出片段（detach）与 A-23 重新关联（relink）黑盒用例。
//
// 前置数据：同步 q302- 前缀的自建会话 → worker 用 Mock 拆出 3 个单片段问题；
// 因当前 Mock 归并尚未产生 merged 片段，用 SQL 夹具把其中一个片段归并进主问题（只动本用例自建数据），
// 模拟自动归并后的状态（merge_score=0.870、merged_at 非空），再验证：
//
//	A-22 移出 → A-22 重复移出幂等 → A-23 指回原问题（清 merge_score、写 merged_at、源问题空壳删除）
//	→ 再次 A-22 移出成功 → 30016/30017/30019/30001 → 重名移出标题规则。
package api_test

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ai-conversation-lens/tests/api"
)

type linkQuestion struct {
	qid      uint64
	occID    uint64
	startSeq int
	endSeq   int
}

type linkMeta struct {
	Title       string
	TitleSource string
	HasSummary  bool
	Summary     string
	Keywords    []string
	CatIDs      []uint64
	CatSource   []string
	CatPrimary  []bool
}

func snapshotLinkMeta(d questionDetailData) linkMeta {
	m := linkMeta{Title: d.Title, TitleSource: d.TitleSource, Keywords: append([]string(nil), d.Keywords...)}
	if d.Summary != nil {
		m.HasSummary = true
		m.Summary = *d.Summary
	}
	for _, c := range d.Categories {
		m.CatIDs = append(m.CatIDs, c.ID)
		m.CatSource = append(m.CatSource, c.Source)
		m.CatPrimary = append(m.CatPrimary, c.IsPrimary)
	}
	return m
}

func requireSameMeta(t *testing.T, label string, before, after linkMeta) {
	t.Helper()
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("%s 元数据被改动：\nbefore=%+v\n after=%+v", label, before, after)
	}
}

// linkSetup 同步 6 条消息（3 问 3 答），等 worker 终态，返回按 start_seq_no 索引的 3 个单片段问题。
func linkSetup(t *testing.T, c *api.Client, prefix, title string) (uint64, map[int]linkQuestion) {
	t.Helper()
	data, jobID := syncWithJob(t, c, prefix, title, 6)
	convID := data.ConversationID
	_, job := waitJobTerminal(t, c, jobID, 60*time.Second)
	if job.Status != "succeeded" {
		t.Fatalf("前置同步 job %d 终态=%q，期望 succeeded；error=%v", jobID, job.Status, ptrText(job.ErrorMessage))
	}
	items := questionsOfConversation(t, c, convID)
	byStart := map[int]linkQuestion{}
	for _, it := range items {
		d := detailOf(t, c, it.ID)
		if len(d.Occurrences) != 1 {
			t.Fatalf("前置问题 %d 片段数=%d，期望 Mock 单片段", it.ID, len(d.Occurrences))
		}
		o := d.Occurrences[0]
		byStart[o.StartSeqNo] = linkQuestion{qid: it.ID, occID: o.ID, startSeq: o.StartSeqNo, endSeq: o.EndSeqNo}
	}
	for _, start := range []int{0, 2, 4} {
		if _, ok := byStart[start]; !ok {
			t.Fatalf("前置同步未得到从 seq=%d 开始的问题；实际起点=%v", start, mapKeysInt(byStart))
		}
	}
	if len(byStart) != 3 {
		t.Fatalf("6 条消息应拆成 3 个问题，实际 %d（%v）", len(byStart), mapKeysInt(byStart))
	}
	return convID, byStart
}

func mapKeysInt(m map[int]linkQuestion) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func occDBState(t *testing.T, occID uint64) (questionID uint64, merged bool, score string) {
	t.Helper()
	raw := sqlScalar(t, fmt.Sprintf(
		"SELECT CONCAT(question_id,'|',(merged_at IS NOT NULL),'|',COALESCE(CAST(merge_score AS CHAR),'NULL')) FROM question_occurrences WHERE id=%d", occID))
	var qid uint64
	var m int
	if _, err := fmt.Sscanf(strings.TrimSpace(raw), "%d|%d|", &qid, &m); err != nil {
		t.Fatalf("解析片段 %d 的 DB 状态失败：%q（%v）", occID, raw, err)
	}
	parts := strings.Split(strings.TrimSpace(raw), "|")
	if len(parts) != 3 {
		t.Fatalf("片段 %d DB 状态格式异常：%q", occID, raw)
	}
	return qid, parts[1] == "1", parts[2]
}

func logsOfOcc(t *testing.T, occID uint64) []string {
	t.Helper()
	raw := sqlScalar(t, fmt.Sprintf(
		"SELECT COALESCE(GROUP_CONCAT(CONCAT(action,'|',actor,'|',from_question_id,'|',to_question_id,'|',COALESCE(CAST(score AS CHAR),'NULL')) ORDER BY id SEPARATOR ';'),'') FROM question_merge_logs WHERE occurrence_id=%d", occID))
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "NULL" {
		return nil
	}
	return strings.Split(raw, ";")
}

func countLogs(logs []string, prefix string) int {
	n := 0
	for _, l := range logs {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

func detailIDSet(t *testing.T, c *api.Client, convID uint64) map[uint64]questionDetailData {
	t.Helper()
	out := map[uint64]questionDetailData{}
	for _, it := range questionsOfConversation(t, c, convID) {
		out[it.ID] = detailOf(t, c, it.ID)
	}
	return out
}

// TestA22A23_DetachRelinkRoundTrip 覆盖 A-22/A-23 主闭环与字段/日志/元数据不变量。
func TestA22A23_DetachRelinkRoundTrip(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)
	requireWorkerRunning(t, c)

	wantA22Keys := contractKeysAt(t, "a22-detach.response.json", "data")
	wantA22AlreadyKeys := contractKeysAt(t, "a22-detach.already.response.json", "data")
	wantA22InheritedKeys := contractKeysAt(t, "a22-detach.response.json", "data", "inherited")
	wantA23Keys := contractKeysAt(t, "a23-relink.response.json", "data")
	wantA23AlreadyKeys := contractKeysAt(t, "a23-relink.already.response.json", "data")

	prefix := "q302-loop-" + api.UniqueSuffix()
	convID, qs := linkSetup(t, c, prefix, "Q3-01 移出接回闭环 "+prefix)
	main, other, donor := qs[0], qs[2], qs[4]

	var rootCatID uint64
	known := []uint64{main.qid, other.qid, donor.qid}
	t.Cleanup(func() {
		if rootCatID != 0 {
			delCatBestEffort(t, c, rootCatID)
		}
		cleanupConversationData(t, convID, known)
	})

	// 给主问题一个人工目录，验证移出继承/复制与 relink 不改目标目录。
	suffix := fmt.Sprintf("%06d", time.Now().UnixNano()%1000000)
	cat, catResp := createCategory(t, c, "R"+suffix, 0)
	if catResp.Status != http.StatusCreated {
		t.Fatalf("A-14 建目录 HTTP=%d body=%s", catResp.Status, catResp.Body)
	}
	rootCatID = cat.ID
	// 同时把主问题标题改为本次运行唯一的标题：库内已有历史数据可能占用 Mock 默认标题，
	// 用唯一标题才能验证「无同名时默认逐字继承」。
	mainTitle := "Q3-01 移出接回主问题 " + suffix
	patch := doJSON(t, c, http.MethodPatch, fmt.Sprintf("/api/v1/questions/%d", main.qid), map[string]any{
		"title": mainTitle, "category_ids": []uint64{rootCatID},
	})
	var patched mainPatchResult
	requireAPIOK(t, patch, &patched)
	if patched.Title != mainTitle || patched.TitleSource != "manual" {
		t.Fatalf("A-10 设置主问题标题失败：%+v", patched)
	}

	// SQL 夹具：donor 的片段并入 main，删除空壳 donor（只动本用例自建的 3 个问题）。
	mergeOccurrenceFixture(t, main.qid, donor.qid, donor.occID, 0.870)

	mainBefore := detailOf(t, c, main.qid)
	requireRFC := func(label string, p *string) {
		t.Helper()
		if p == nil {
			t.Fatalf("%s 为 null", label)
		}
		parseTS(t, label, *p)
	}
	if mainBefore.OccurrenceCount != 2 || mainBefore.MergedOccurrenceCount != 1 {
		t.Fatalf("夹具后 main 计数=%d/%d，期望 2/1", mainBefore.OccurrenceCount, mainBefore.MergedOccurrenceCount)
	}
	occMain := occurrenceByStartSeq(t, mainBefore, 0)
	occDonor := occurrenceByStartSeq(t, mainBefore, 4)
	if occDonor.ID != donor.occID || occDonor.MergedAt == nil || occDonor.MergeScore == nil || !approx(*occDonor.MergeScore, 0.870) || !occDonor.CanDetach {
		t.Fatalf("夹具后 merged 片段标记异常：%+v", occDonor)
	}
	if occMain.MergedAt != nil || occMain.MergeScore != nil || occMain.CanDetach {
		t.Fatalf("未归并片段标记异常：%+v", occMain)
	}
	metaMain := snapshotLinkMeta(mainBefore)
	if len(metaMain.CatIDs) != 1 || metaMain.CatIDs[0] != rootCatID {
		t.Fatalf("main 目录夹具未生效：%+v", metaMain)
	}
	metaOther := snapshotLinkMeta(detailOf(t, c, other.qid))

	convBefore := questionsOfConversation(t, c, convID)
	if len(convBefore) != 2 {
		t.Fatalf("夹具后会话问题数=%d，期望 2（main+other）", len(convBefore))
	}

	// ---- 1) A-22 移出 occDonor：新建问题，原问题 -1，标题/摘要/目录继承 ----
	detachPath := fmt.Sprintf("/api/v1/questions/%d/occurrences/%d/detach", main.qid, occDonor.ID)
	resp := doJSON(t, c, http.MethodPost, detachPath, map[string]any{})
	var detach struct {
		NewQuestionID   uint64 `json:"new_question_id"`
		OccurrenceID    uint64 `json:"occurrence_id"`
		FromQuestionID  uint64 `json:"from_question_id"`
		AlreadyDetached bool   `json:"already_detached"`
		Inherited       struct {
			Title      bool `json:"title"`
			Summary    bool `json:"summary"`
			Categories int  `json:"categories"`
		} `json:"inherited"`
		FromQuestionOccurrenceCount int `json:"from_question_occurrence_count"`
	}
	rawDetach := requireAPIOK(t, resp, &detach)
	requireExactKeys(t, "A-22 data", rawDetach, wantA22Keys)
	requireExactKeys(t, "A-22 inherited", rawDetach["inherited"].(map[string]any), wantA22InheritedKeys)
	if detach.OccurrenceID != occDonor.ID || detach.FromQuestionID != main.qid || detach.AlreadyDetached {
		t.Fatalf("A-22 响应字段异常：%+v", detach)
	}
	if detach.NewQuestionID == 0 || detach.NewQuestionID == main.qid || detach.NewQuestionID == other.qid || detach.NewQuestionID == donor.qid {
		t.Fatalf("A-22 new_question_id=%d 异常", detach.NewQuestionID)
	}
	if detach.FromQuestionOccurrenceCount != 1 {
		t.Fatalf("A-22 from_question_occurrence_count=%d，期望 1", detach.FromQuestionOccurrenceCount)
	}
	if !detach.Inherited.Title || detach.Inherited.Summary != metaMain.HasSummary || detach.Inherited.Categories != 1 {
		t.Fatalf("A-22 inherited=%+v，期望 title=true summary=%v categories=1", detach.Inherited, metaMain.HasSummary)
	}
	newQ := detach.NewQuestionID
	known = append(known, newQ)

	mainAfter := detailOf(t, c, main.qid)
	if mainAfter.OccurrenceCount != 1 || mainAfter.MergedOccurrenceCount != 0 {
		t.Fatalf("移出后 main 计数=%d/%d，期望 1/0", mainAfter.OccurrenceCount, mainAfter.MergedOccurrenceCount)
	}
	requireSameMeta(t, "移出后 main 元数据", metaMain, snapshotLinkMeta(mainAfter))
	if o := occurrenceByStartSeq(t, mainAfter, 0); o.MergedAt != nil || o.CanDetach {
		t.Fatalf("移出后 main 剩余片段标记异常：%+v", o)
	}

	newDetail := detailOf(t, c, newQ)
	if newDetail.OccurrenceCount != 1 || newDetail.MergedOccurrenceCount != 0 {
		t.Fatalf("新问题计数=%d/%d，期望 1/0", newDetail.OccurrenceCount, newDetail.MergedOccurrenceCount)
	}
	if newDetail.Title != metaMain.Title {
		t.Fatalf("A-22 默认标题应逐字继承：new=%q main=%q", newDetail.Title, metaMain.Title)
	}
	if (newDetail.Summary == nil) != !metaMain.HasSummary || (newDetail.Summary != nil && *newDetail.Summary != metaMain.Summary) {
		t.Fatalf("A-22 未继承摘要：new=%v main=%q", newDetail.Summary, metaMain.Summary)
	}
	if !reflect.DeepEqual(newDetail.Keywords, metaMain.Keywords) {
		t.Fatalf("A-22 未继承关键词：new=%v main=%v", newDetail.Keywords, metaMain.Keywords)
	}
	requireSameMeta(t, "新问题继承的标题/摘要/关键词/目录", metaMain, snapshotLinkMeta(newDetail))
	newOcc := newDetail.Occurrences[0]
	if newOcc.ID != occDonor.ID || newOcc.ConversationID != convID || newOcc.StartSeqNo != occDonor.StartSeqNo || newOcc.EndSeqNo != occDonor.EndSeqNo {
		t.Fatalf("移出后片段定位被改动：%+v", newOcc)
	}
	if newOcc.MergedAt != nil || newOcc.MergeScore == nil || !approx(*newOcc.MergeScore, 0.870) || newOcc.CanDetach {
		t.Fatalf("移出后片段应 merged_at=null、保留 merge_score=0.870、can_detach=false：%+v", newOcc)
	}

	// A-08 列表与 DB 状态对齐：main + other + 新建 newQ = 3。
	listAfterDetach := questionsOfConversation(t, c, convID)
	if len(listAfterDetach) != 3 {
		t.Fatalf("移出后会话问题数=%d，期望 3（main+other+newQ）", len(listAfterDetach))
	}
	for _, it := range listAfterDetach {
		if it.ID == main.qid && (it.OccurrenceCount != 1 || it.MergedOccurrenceCount != 0) {
			t.Fatalf("移出后 A-08 main 计数=%d/%d，期望 1/0", it.OccurrenceCount, it.MergedOccurrenceCount)
		}
		if it.ID == newQ && (it.OccurrenceCount != 1 || it.MergedOccurrenceCount != 0 || it.Title != metaMain.Title) {
			t.Fatalf("移出后 A-08 新问题字段异常：%+v", it)
		}
	}
	// 分类计数与 A-08 子树对拍（目录现挂 main + newQ 各 1）。
	if got := questionTotal(t, c, fmt.Sprintf("?category_id=%d&include_children=true", rootCatID)); got != 2 {
		t.Fatalf("移出后目录 %d 子树问题数=%d，期望 2（main + 新问题均继承目录）", rootCatID, got)
	}
	if qid, merged, score := occDBState(t, occDonor.ID); qid != newQ || merged || !strings.HasPrefix(score, "0.870") {
		t.Fatalf("移出后 DB 片段状态=%d/%v/%s，期望 %d/false/0.870", qid, merged, score, newQ)
	}
	logs := logsOfOcc(t, occDonor.ID)
	wantDetachLog := fmt.Sprintf("detach|manual|%d|%d|0.870", main.qid, newQ)
	if len(logs) != 1 || logs[0] != wantDetachLog {
		t.Fatalf("移出后归并日志=%v，期望恰 1 条 %q", logs, wantDetachLog)
	}

	// ---- 2) A-22 重复移出：200 + already_detached=true，不新建问题、不写第二条日志 ----
	resp = doJSON(t, c, http.MethodPost, detachPath, map[string]any{})
	detach = struct {
		NewQuestionID   uint64 `json:"new_question_id"`
		OccurrenceID    uint64 `json:"occurrence_id"`
		FromQuestionID  uint64 `json:"from_question_id"`
		AlreadyDetached bool   `json:"already_detached"`
		Inherited       struct {
			Title      bool `json:"title"`
			Summary    bool `json:"summary"`
			Categories int  `json:"categories"`
		} `json:"inherited"`
		FromQuestionOccurrenceCount int `json:"from_question_occurrence_count"`
	}{}
	rawDetach = requireAPIOK(t, resp, &detach)
	requireExactKeys(t, "A-22 already data", rawDetach, wantA22AlreadyKeys)
	if !detach.AlreadyDetached || detach.NewQuestionID != newQ || detach.OccurrenceID != occDonor.ID || detach.FromQuestionID != main.qid {
		t.Fatalf("重复移出响应异常：%+v", detach)
	}
	if detach.Inherited.Title || detach.Inherited.Summary || detach.Inherited.Categories != 0 {
		t.Fatalf("重复移出 inherited 应全为 false/0：%+v", detach.Inherited)
	}
	if detach.FromQuestionOccurrenceCount != 1 {
		t.Fatalf("重复移出 from_question_occurrence_count=%d，期望 1", detach.FromQuestionOccurrenceCount)
	}
	if l := logsOfOcc(t, occDonor.ID); len(l) != 1 {
		t.Fatalf("重复移出不写日志：实际 %v", l)
	}
	if n := len(questionsOfConversation(t, c, convID)); n != 3 {
		t.Fatalf("重复移出后会话问题数=%d，期望 3（未新建）", n)
	}

	// ---- 3) A-23 指回原问题：源空壳删除、目标恢复 2 片段、merged_at 非空、merge_score 清空 ----
	relink := func(fromQ, targetQ uint64, wantAlready bool) map[string]any {
		t.Helper()
		r := doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/questions/%d/occurrences/%d/relink", fromQ, occDonor.ID), map[string]any{"target_question_id": targetQ})
		var out struct {
			OccurrenceID          uint64 `json:"occurrence_id"`
			FromQuestionID        uint64 `json:"from_question_id"`
			ToQuestionID          uint64 `json:"to_question_id"`
			AlreadyLinked         bool   `json:"already_linked"`
			SourceQuestionDeleted bool   `json:"source_question_deleted"`
			TargetOccurrenceCount int    `json:"target_occurrence_count"`
		}
		raw := requireAPIOK(t, r, &out)
		if wantAlready {
			requireExactKeys(t, "A-23 already data", raw, wantA23AlreadyKeys)
		} else {
			requireExactKeys(t, "A-23 data", raw, wantA23Keys)
		}
		if out.OccurrenceID != occDonor.ID || out.FromQuestionID != fromQ || out.ToQuestionID != targetQ || out.AlreadyLinked != wantAlready {
			t.Fatalf("A-23 响应字段异常：%+v（期望 from=%d to=%d already=%v）", out, fromQ, targetQ, wantAlready)
		}
		raw["_source_question_deleted"] = out.SourceQuestionDeleted
		raw["_target_occurrence_count"] = float64(out.TargetOccurrenceCount)
		raw["_already_linked"] = out.AlreadyLinked
		return raw
	}
	assertRelink := func(raw map[string]any, wantDeleted bool, wantTargetCount int) {
		t.Helper()
		if raw["_source_question_deleted"] != wantDeleted {
			t.Fatalf("source_question_deleted=%v，期望 %v", raw["_source_question_deleted"], wantDeleted)
		}
		if raw["_target_occurrence_count"] != float64(wantTargetCount) {
			t.Fatalf("target_occurrence_count=%v，期望 %d", raw["_target_occurrence_count"], wantTargetCount)
		}
	}
	assertRelink(relink(newQ, main.qid, false), true, 2)

	mainBack := detailOf(t, c, main.qid)
	if mainBack.OccurrenceCount != 2 || mainBack.MergedOccurrenceCount != 1 {
		t.Fatalf("relink 回 main 后计数=%d/%d，期望 2/1", mainBack.OccurrenceCount, mainBack.MergedOccurrenceCount)
	}
	requireSameMeta(t, "relink 后目标 main 元数据（标题/摘要/关键词/目录不变）", metaMain, snapshotLinkMeta(mainBack))
	backOcc := occurrenceByStartSeq(t, mainBack, 4)
	requireRFC("relink 后 merged_at", backOcc.MergedAt)
	if backOcc.MergeScore != nil {
		t.Fatalf("relink 后 merge_score 应清空为 null，实际 %v", *backOcc.MergeScore)
	}
	if !backOcc.CanDetach {
		t.Fatalf("relink 后片段应可再次移出（can_detach=true）")
	}
	if o := occurrenceByStartSeq(t, mainBack, 0); o.MergedAt != nil || o.CanDetach {
		t.Fatalf("relink 不应改动另一片段：%+v", o)
	}
	// 源问题 newQ 已删：A-09 404+30001，A-08 不再返回。
	requireAPIErr(t, doJSON(t, c, http.MethodGet, fmt.Sprintf("/api/v1/questions/%d", newQ), nil), http.StatusNotFound, 30001)
	listBack := questionsOfConversation(t, c, convID)
	if len(listBack) != 2 {
		t.Fatalf("relink 后会话问题数=%d，期望 2（空壳已删）", len(listBack))
	}
	for _, it := range listBack {
		if it.ID == newQ {
			t.Fatalf("A-08 仍返回已删空壳问题 %d", newQ)
		}
		if it.ID == main.qid && (it.OccurrenceCount != 2 || it.MergedOccurrenceCount != 1) {
			t.Fatalf("relink 后 A-08 main 计数=%d/%d，期望 2/1", it.OccurrenceCount, it.MergedOccurrenceCount)
		}
	}
	if qid, merged, score := occDBState(t, occDonor.ID); qid != main.qid || !merged || score != "NULL" {
		t.Fatalf("relink 后 DB 片段状态=%d/%v/%s，期望 %d/true/NULL", qid, merged, score, main.qid)
	}
	logs = logsOfOcc(t, occDonor.ID)
	if countLogs(logs, "detach|manual|") != 1 || countLogs(logs, "relink|manual|") != 1 {
		t.Fatalf("relink 后日志=%v，期望 1 detach + 1 relink", logs)
	}
	wantRelinkLog := fmt.Sprintf("relink|manual|%d|%d|NULL", newQ, main.qid)
	if countLogs(logs, wantRelinkLog) != 1 {
		t.Fatalf("relink 日志缺 %q：%v", wantRelinkLog, logs)
	}

	// ---- 4) 再次 A-22 移出成功（relink 后的片段仍可纠正） ----
	resp = doJSON(t, c, http.MethodPost, detachPath, map[string]any{})
	detach = struct {
		NewQuestionID   uint64 `json:"new_question_id"`
		OccurrenceID    uint64 `json:"occurrence_id"`
		FromQuestionID  uint64 `json:"from_question_id"`
		AlreadyDetached bool   `json:"already_detached"`
		Inherited       struct {
			Title      bool `json:"title"`
			Summary    bool `json:"summary"`
			Categories int  `json:"categories"`
		} `json:"inherited"`
		FromQuestionOccurrenceCount int `json:"from_question_occurrence_count"`
	}{}
	rawDetach = requireAPIOK(t, resp, &detach)
	requireExactKeys(t, "A-22 二次移出 data", rawDetach, wantA22Keys)
	if detach.AlreadyDetached || detach.FromQuestionID != main.qid || detach.FromQuestionOccurrenceCount != 1 {
		t.Fatalf("二次移出响应异常：%+v", detach)
	}
	if detach.NewQuestionID == 0 || detach.NewQuestionID == newQ || detach.NewQuestionID == main.qid || detach.NewQuestionID == other.qid {
		t.Fatalf("二次移出应新建不同问题：newQ2=%d（旧 newQ=%d）", detach.NewQuestionID, newQ)
	}
	newQ2 := detach.NewQuestionID
	known = append(known, newQ2)
	if detach.Inherited.Title != true || detach.Inherited.Categories != 1 {
		t.Fatalf("二次移出未继承标题/目录：%+v", detach.Inherited)
	}
	newQ2Detail := detailOf(t, c, newQ2)
	requireSameMeta(t, "二次移出新问题继承元数据", metaMain, snapshotLinkMeta(newQ2Detail))
	if o := newQ2Detail.Occurrences[0]; o.ID != occDonor.ID || o.MergedAt != nil || o.MergeScore != nil || o.CanDetach {
		t.Fatalf("二次移出后片段应 merged_at=null、merge_score=null、can_detach=false：%+v", o)
	}
	if qid, merged, _ := occDBState(t, occDonor.ID); qid != newQ2 || merged {
		t.Fatalf("二次移出后 DB 片段状态=%d/%v，期望 %d/false", qid, merged, newQ2)
	}
	// 同一路径再调用 → 幂等命中，返回现归属 newQ2。
	resp = doJSON(t, c, http.MethodPost, detachPath, map[string]any{})
	detach = struct {
		NewQuestionID   uint64 `json:"new_question_id"`
		OccurrenceID    uint64 `json:"occurrence_id"`
		FromQuestionID  uint64 `json:"from_question_id"`
		AlreadyDetached bool   `json:"already_detached"`
		Inherited       struct {
			Title      bool `json:"title"`
			Summary    bool `json:"summary"`
			Categories int  `json:"categories"`
		} `json:"inherited"`
		FromQuestionOccurrenceCount int `json:"from_question_occurrence_count"`
	}{}
	requireAPIOK(t, resp, &detach)
	if !detach.AlreadyDetached || detach.NewQuestionID != newQ2 || detach.FromQuestionID != main.qid {
		t.Fatalf("二次移出后重复调用幂等响应异常：%+v", detach)
	}
	logs = logsOfOcc(t, occDonor.ID)
	if countLogs(logs, "detach|manual|"+fmt.Sprint(main.qid)+"|") != 2 {
		t.Fatalf("两次成功移出应各有 1 条 detach 日志：%v", logs)
	}

	// ---- 5) 再次 relink 回 main（第二次移出 → 指回）：源 newQ2 删除，目标仍 2 片段 ----
	assertRelink(relink(newQ2, main.qid, false), true, 2)
	requireSameMeta(t, "二次 relink 后 main 元数据", metaMain, snapshotLinkMeta(detailOf(t, c, main.qid)))
	if qid, merged, score := occDBState(t, occDonor.ID); qid != main.qid || !merged || score != "NULL" {
		t.Fatalf("二次 relink 后片段状态=%d/%v/%s，期望 %d/true/NULL", qid, merged, score, main.qid)
	}

	// ---- 6) 已归还 main 后，把片段 relink 到另一已存在问题 other（人工重新关联） ----
	assertRelink(relink(main.qid, other.qid, false), false, 2)
	mainOne := detailOf(t, c, main.qid)
	if mainOne.OccurrenceCount != 1 || mainOne.MergedOccurrenceCount != 0 {
		t.Fatalf("移出片段到 other 后 main 计数=%d/%d，期望 1/0", mainOne.OccurrenceCount, mainOne.MergedOccurrenceCount)
	}
	requireSameMeta(t, "relink 后源 main 元数据不变", metaMain, snapshotLinkMeta(mainOne))
	otherTwo := detailOf(t, c, other.qid)
	if otherTwo.OccurrenceCount != 2 || otherTwo.MergedOccurrenceCount != 1 {
		t.Fatalf("relink 后 other 计数=%d/%d，期望 2/1", otherTwo.OccurrenceCount, otherTwo.MergedOccurrenceCount)
	}
	requireSameMeta(t, "relink 不修改目标 other 的标题/摘要/关键词/目录", metaOther, snapshotLinkMeta(otherTwo))
	moved := occurrenceByStartSeq(t, otherTwo, 4)
	requireRFC("relink 到 other 后 merged_at", moved.MergedAt)
	if moved.MergeScore != nil || !moved.CanDetach {
		t.Fatalf("relink 到 other 后片段 merge_score=%v can_detach=%v，期望 null/true", moved.MergeScore, moved.CanDetach)
	}
	beforeLogs := len(logsOfOcc(t, occDonor.ID))

	// ---- 7) 原样重复同一 relink（源 main 仍存在）→ 200 already_linked=true，不写日志不改计数 ----
	assertRelink(relink(main.qid, other.qid, true), false, 2)
	if after := len(logsOfOcc(t, occDonor.ID)); after != beforeLogs {
		t.Fatalf("already_linked 不得写日志：before=%d after=%d", beforeLogs, after)
	}
	otherAgain := detailOf(t, c, other.qid)
	if otherAgain.OccurrenceCount != 2 || otherAgain.MergedOccurrenceCount != 1 {
		t.Fatalf("already_linked 后 other 计数=%d/%d，期望 2/1", otherAgain.OccurrenceCount, otherAgain.MergedOccurrenceCount)
	}
	// target == 当前归属（且等于路径 {id}）→ 200 already_linked=true（TC-227）。
	assertRelink(relink(other.qid, other.qid, true), false, 2)

	// ---- 8) 把片段从 other relink 回 main：other 仍有 1 片段不删壳；最终再 detach 仍成功 ----
	assertRelink(relink(other.qid, main.qid, false), false, 2)
	if qid, merged, score := occDBState(t, occDonor.ID); qid != main.qid || !merged || score != "NULL" {
		t.Fatalf("回 main 后片段状态=%d/%v/%s，期望 %d/true/NULL", qid, merged, score, main.qid)
	}
	if d := detailOf(t, c, other.qid); d.OccurrenceCount != 1 || d.MergedOccurrenceCount != 0 {
		t.Fatalf("other 剩余片段计数=%d/%d，期望 1/0", d.OccurrenceCount, d.MergedOccurrenceCount)
	}
	requireSameMeta(t, "回 main 后目标元数据", metaMain, snapshotLinkMeta(detailOf(t, c, main.qid)))

	resp = doJSON(t, c, http.MethodPost, detachPath, map[string]any{})
	detach = struct {
		NewQuestionID   uint64 `json:"new_question_id"`
		OccurrenceID    uint64 `json:"occurrence_id"`
		FromQuestionID  uint64 `json:"from_question_id"`
		AlreadyDetached bool   `json:"already_detached"`
		Inherited       struct {
			Title      bool `json:"title"`
			Summary    bool `json:"summary"`
			Categories int  `json:"categories"`
		} `json:"inherited"`
		FromQuestionOccurrenceCount int `json:"from_question_occurrence_count"`
	}{}
	requireAPIOK(t, resp, &detach)
	if detach.AlreadyDetached || detach.NewQuestionID == 0 || detach.NewQuestionID == newQ || detach.NewQuestionID == newQ2 || detach.FromQuestionOccurrenceCount != 1 {
		t.Fatalf("最终再次移出异常：%+v", detach)
	}
	newQ3 := detach.NewQuestionID
	known = append(known, newQ3)
	if qid, merged, _ := occDBState(t, occDonor.ID); qid != newQ3 || merged {
		t.Fatalf("最终移出后片段状态=%d/%v，期望 %d/false", qid, merged, newQ3)
	}

	// 会话级不变量：3 个问题（main、other、newQ3），各 1 片段覆盖 seq 0..5。
	finalDetails := detailIDSet(t, c, convID)
	if len(finalDetails) != 3 {
		t.Fatalf("最终会话问题数=%d，期望 3（main/other/newQ3）", len(finalDetails))
	}
	covered := map[int]bool{}
	for qid, d := range finalDetails {
		if d.OccurrenceCount != len(d.Occurrences) {
			t.Fatalf("最终问题 %d occurrence_count=%d 与返回片段=%d 不一致", qid, d.OccurrenceCount, len(d.Occurrences))
		}
		for _, o := range d.Occurrences {
			for seq := o.StartSeqNo; seq <= o.EndSeqNo; seq++ {
				if covered[seq] {
					t.Fatalf("seq=%d 在多个片段重复覆盖", seq)
				}
				covered[seq] = true
			}
		}
	}
	if len(covered) != 6 {
		t.Fatalf("最终片段覆盖 seq 数=%d，期望 6（0..5）", len(covered))
	}
	// 目录计数与 A-08 子树对拍（main 与 newQ3 各继承 1 个目录关联）。
	tree := categoryTree(t, c, "")
	var catNode *categoryNode
	for i := range tree.Tree {
		if tree.Tree[i].ID == rootCatID {
			catNode = &tree.Tree[i]
		}
	}
	if catNode == nil {
		t.Fatalf("A-13 找不到自建目录 %d", rootCatID)
	}
	if catNode.QuestionCountWithChildren != 2 {
		t.Fatalf("最终目录 %d with_children=%d，期望 2（main + newQ3）", rootCatID, catNode.QuestionCountWithChildren)
	}
	if a08 := questionTotal(t, c, fmt.Sprintf("?category_id=%d&include_children=true", rootCatID)); a08 != catNode.QuestionCountWithChildren {
		t.Fatalf("目录 %d A-08 子树 total=%d 与 A-13=%d 不一致", rootCatID, a08, catNode.QuestionCountWithChildren)
	}

	// 收尾：A-16 删自建目录（目录下有 main/newQ3，问题迁移到未分类但保留），再清会话。
	delResp := doJSON(t, c, http.MethodDelete, fmt.Sprintf("/api/v1/categories/%d", rootCatID), nil)
	var del categoryDeleteResult
	requireAPIOK(t, delResp, &del)
	rootCatID = 0
	cleanupConversationData(t, convID, known)
	if left := questionTotal(t, c, fmt.Sprintf("?conversation_id=%d", convID)); left != 0 {
		t.Fatalf("清理后 A-08 仍返回 %d 个本会话问题", left)
	}
	logsLeft := sqlInt(t, fmt.Sprintf("SELECT COUNT(*) FROM question_merge_logs WHERE occurrence_id=%d", occDonor.ID))
	if logsLeft != 0 {
		t.Fatalf("清理后仍残留本用例归并日志 %d 条", logsLeft)
	}
	t.Logf("A-22/A-23 闭环通过：conv=%d main=%d other=%d occ=%d newQ=%d newQ2=%d newQ3=%d", convID, main.qid, other.qid, occDonor.ID, newQ, newQ2, newQ3)
}
