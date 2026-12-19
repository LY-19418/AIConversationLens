package api_test

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ai-conversation-lens/tests/api"
)

// TestA22A23_ErrorCodes 覆盖 A-22/A-23 的 30016/30017/30019/30001/10001 分支及状态不变性。
func TestA22A23_ErrorCodes(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)
	requireWorkerRunning(t, c)

	prefix := "q302-err-" + api.UniqueSuffix()
	convID, qs := linkSetup(t, c, prefix, "Q3-01 移出接回异常分支 "+prefix)
	main, other, donor := qs[0], qs[2], qs[4]
	mergeOccurrenceFixture(t, main.qid, donor.qid, donor.occID, 0.870)

	known := []uint64{main.qid, other.qid, donor.qid}
	t.Cleanup(func() { cleanupConversationData(t, convID, known) })

	detachPath := func(q, occ uint64) string {
		return fmt.Sprintf("/api/v1/questions/%d/occurrences/%d/detach", q, occ)
	}
	relinkPath := func(q, occ uint64) string {
		return fmt.Sprintf("/api/v1/questions/%d/occurrences/%d/relink", q, occ)
	}
	occMain := main.occID
	occOther := other.occID
	occDonor := donor.occID

	assertUntouched := func(t *testing.T, label string) {
		t.Helper()
		if q, merged, _ := occDBState(t, occDonor); q != main.qid || !merged {
			t.Fatalf("[%s] 片段 %d 归属被改动：%d/%v，期望 %d/true", label, occDonor, q, merged, main.qid)
		}
		if q, merged, _ := occDBState(t, occOther); q != other.qid || merged {
			t.Fatalf("[%s] 片段 %d 归属被改动：%d/%v，期望 %d/false", label, occOther, q, merged, other.qid)
		}
		if l := logsOfOcc(t, occDonor); len(l) != 0 {
			t.Fatalf("[%s] 错误分支不应写日志：%v", label, l)
		}
	}

	cases := []struct {
		name   string
		status int
		code   int
		call   func() api.Response
	}{
		// ---- A-22 detach ----
		{"detach 30016：片段属于 main，路径写 other", http.StatusConflict, 30016, func() api.Response {
			return doJSON(t, c, http.MethodPost, detachPath(other.qid, occDonor), map[string]any{})
		}},
		{"detach 30016：路径 main，片段属于 other", http.StatusConflict, 30016, func() api.Response {
			return doJSON(t, c, http.MethodPost, detachPath(main.qid, occOther), map[string]any{})
		}},
		{"detach 30017：片段未归并（merged_at=null）", http.StatusConflict, 30017, func() api.Response {
			return doJSON(t, c, http.MethodPost, detachPath(main.qid, occMain), map[string]any{})
		}},
		{"detach 30001：片段不存在", http.StatusNotFound, 30001, func() api.Response {
			return doJSON(t, c, http.MethodPost, detachPath(main.qid, 999999999), map[string]any{})
		}},
		{"detach 30001：路径问题不存在", http.StatusNotFound, 30001, func() api.Response {
			return doJSON(t, c, http.MethodPost, detachPath(999999999, occDonor), map[string]any{})
		}},
		{"detach 10001：问题 id 非数字", http.StatusBadRequest, 10001, func() api.Response {
			return doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/questions/abc/occurrences/%d/detach", occDonor), map[string]any{})
		}},
		{"detach 10001：片段 id 非数字", http.StatusBadRequest, 10001, func() api.Response {
			return doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/questions/%d/occurrences/abc/detach", main.qid), map[string]any{})
		}},
		// ---- A-23 relink ----
		{"relink 30001：片段不存在", http.StatusNotFound, 30001, func() api.Response {
			return doJSON(t, c, http.MethodPost, relinkPath(other.qid, 999999999), map[string]any{"target_question_id": main.qid})
		}},
		{"relink 30001：目标问题不存在且无历史归属", http.StatusNotFound, 30001, func() api.Response {
			return doJSON(t, c, http.MethodPost, relinkPath(main.qid, occDonor), map[string]any{"target_question_id": 999999999})
		}},
		{"relink 10001：缺 target_question_id", http.StatusBadRequest, 10001, func() api.Response {
			return doJSON(t, c, http.MethodPost, relinkPath(main.qid, occDonor), map[string]any{})
		}},
		{"relink 10001：空请求体", http.StatusBadRequest, 10001, func() api.Response {
			return doJSON(t, c, http.MethodPost, relinkPath(main.qid, occDonor), nil)
		}},
		{"relink 10001：target=0", http.StatusBadRequest, 10001, func() api.Response {
			return doJSON(t, c, http.MethodPost, relinkPath(main.qid, occDonor), map[string]any{"target_question_id": 0})
		}},
		{"relink 10001：target 为负数", http.StatusBadRequest, 10001, func() api.Response {
			return doJSON(t, c, http.MethodPost, relinkPath(main.qid, occDonor), map[string]any{"target_question_id": -5})
		}},
		{"relink 10001：target 为字符串", http.StatusBadRequest, 10001, func() api.Response {
			return doJSON(t, c, http.MethodPost, relinkPath(main.qid, occDonor), map[string]any{"target_question_id": "abc"})
		}},
		{"relink 10001：问题 id 非数字", http.StatusBadRequest, 10001, func() api.Response {
			return doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/questions/abc/occurrences/%d/relink", occDonor), map[string]any{"target_question_id": main.qid})
		}},
		{"relink 30016：片段属于 main，路径写 other、target 写 other", http.StatusConflict, 30016, func() api.Response {
			return doJSON(t, c, http.MethodPost, relinkPath(other.qid, occDonor), map[string]any{"target_question_id": other.qid})
		}},
		{"relink 30016：片段属于 other，路径写 main、target 写 main", http.StatusConflict, 30016, func() api.Response {
			return doJSON(t, c, http.MethodPost, relinkPath(main.qid, occOther), map[string]any{"target_question_id": main.qid})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireAPIErr(t, tc.call(), tc.status, tc.code)
			assertUntouched(t, tc.name)
		})
	}

	// 30017 第二分支：merged_at 非空但问题是唯一片段（单片段问题不能移出）。
	t.Run("detach 30017：已归并片段但是唯一片段", func(t *testing.T) {
		sqlExec(t, fmt.Sprintf("UPDATE question_occurrences SET merged_at=UTC_TIMESTAMP(3), merge_score=0.900 WHERE id=%d", occOther))
		defer sqlExecBestEffort(t, fmt.Sprintf("UPDATE question_occurrences SET merged_at=NULL, merge_score=NULL WHERE id=%d", occOther))
		requireAPIErr(t, doJSON(t, c, http.MethodPost, detachPath(other.qid, occOther), map[string]any{}), http.StatusConflict, 30017)
		if q, _, _ := occDBState(t, occOther); q != other.qid {
			t.Fatalf("30017 后片段归属被改动：%d", q)
		}
		if l := logsOfOcc(t, occOther); len(l) != 0 {
			t.Fatalf("30017 不应写日志：%v", l)
		}
	})

	// 30019：撤销目标已删（TC-240）与源问题已删优先于幂等（TC-231）。
	// 先把 occDonor 从 main 移出到 newQ（main 剩 1 片段），再用 A-11 删除 main。
	var detach struct {
		NewQuestionID   uint64 `json:"new_question_id"`
		AlreadyDetached bool   `json:"already_detached"`
	}
	requireAPIOK(t, doJSON(t, c, http.MethodPost, detachPath(main.qid, occDonor), map[string]any{}), &detach)
	if detach.AlreadyDetached || detach.NewQuestionID == 0 {
		t.Fatalf("准备 30019 场景的 detach 失败：%+v", detach)
	}
	newQ := detach.NewQuestionID
	known = append(known, newQ)
	delResp := doJSON(t, c, http.MethodDelete, fmt.Sprintf("/api/v1/questions/%d", main.qid), nil)
	var del struct {
		DeletedOccurrences int `json:"deleted_occurrences"`
	}
	requireAPIOK(t, delResp, &del)
	if del.DeletedOccurrences != 1 {
		t.Fatalf("A-11 删 main deleted_occurrences=%d，期望 1", del.DeletedOccurrences)
	}
	requireAPIErr(t, doJSON(t, c, http.MethodGet, fmt.Sprintf("/api/v1/questions/%d", main.qid), nil), http.StatusNotFound, 30001)
	logsBefore := logsOfOcc(t, occDonor)
	if countLogs(logsBefore, "detach|manual|") != 1 || countLogs(logsBefore, "relink|manual|") != 0 {
		t.Fatalf("A-11 删 main 后 detach 日志应保留（另一端 newQ 仍在）：%v", logsBefore)
	}

	t.Run("relink 30019：目标原问题已删且有 detach 历史（TC-240）", func(t *testing.T) {
		requireAPIErr(t, doJSON(t, c, http.MethodPost, relinkPath(newQ, occDonor), map[string]any{"target_question_id": main.qid}), http.StatusConflict, 30019)
	})
	t.Run("relink 30019：源问题已删，即使片段已在 target=newQ（TC-231，优先于幂等）", func(t *testing.T) {
		requireAPIErr(t, doJSON(t, c, http.MethodPost, relinkPath(main.qid, occDonor), map[string]any{"target_question_id": newQ}), http.StatusConflict, 30019)
	})
	t.Run("relink 30019：源问题已删，target 为其他存在问题", func(t *testing.T) {
		requireAPIErr(t, doJSON(t, c, http.MethodPost, relinkPath(main.qid, occDonor), map[string]any{"target_question_id": other.qid}), http.StatusConflict, 30019)
	})
	if q, merged, score := occDBState(t, occDonor); q != newQ || merged || !strings.HasPrefix(score, "0.870") {
		t.Fatalf("30019 后片段状态被改动：%d/%v/%s，期望 %d/false/0.870", q, merged, score, newQ)
	}
	if logsAfter := logsOfOcc(t, occDonor); !reflect.DeepEqual(logsBefore, logsAfter) {
		t.Fatalf("30019 不应写日志：before=%v after=%v", logsBefore, logsAfter)
	}
	if ids := itemIDs(questionsOfConversation(t, c, convID)); len(ids) != 2 {
		t.Fatalf("30019 后会话问题数=%d（%v），期望 2（other+newQ，main 已删）", len(ids), ids)
	}

	// 契约步骤 6：片段已在 target 且源问题存在（路径写 other，target=newQ）→ 200 already_linked=true，不写日志。
	t.Run("relink 200 already_linked：片段已在 target，路径源问题存在", func(t *testing.T) {
		raw := requireAPIOK(t, doJSON(t, c, http.MethodPost, relinkPath(other.qid, occDonor), map[string]any{"target_question_id": newQ}), nil)
		requireExactKeys(t, "A-23 already data", raw, contractKeysAt(t, "a23-relink.already.response.json", "data"))
		if raw["already_linked"] != true || raw["source_question_deleted"] != false ||
			raw["from_question_id"] != float64(other.qid) || raw["to_question_id"] != float64(newQ) || raw["target_occurrence_count"] != float64(1) {
			t.Fatalf("already_linked 响应异常：%v", raw)
		}
		if logsAfter := logsOfOcc(t, occDonor); !reflect.DeepEqual(logsBefore, logsAfter) {
			t.Fatalf("already_linked 不应写日志：before=%v after=%v", logsBefore, logsAfter)
		}
	})
	t.Logf("A-22/A-23 错误分支通过：conv=%d main=%d other=%d donor=%d newQ=%d", convID, main.qid, other.qid, donor.qid, newQ)
}

// TestA22_DetachTitleDuplicateRule 覆盖 docs/03 v1.3.4 A-22 标题继承规则：
// 默认逐字继承；仅同用户存在同名问题时追加会话标题简称，总长 ≤40 rune，禁止“移出/拆分”动作词。
func TestA22_DetachTitleDuplicateRule(t *testing.T) {
	c := newClient(t)
	requireMySQL(t)
	requireWorkerRunning(t, c)

	convTitle := "Q3-01 重名会话标题"
	prefix := "q302-title-" + api.UniqueSuffix()
	convID, qs := linkSetup(t, c, prefix, convTitle)
	main, other, donor := qs[0], qs[2], qs[4]
	mergeOccurrenceFixture(t, main.qid, donor.qid, donor.occID, 0.900)

	known := []uint64{main.qid, other.qid, donor.qid}
	t.Cleanup(func() { cleanupConversationData(t, convID, known) })

	origTitle := detailOf(t, c, main.qid).Title
	if strings.TrimSpace(origTitle) == "" || utf8.RuneCountInString(origTitle)+10 > 40 {
		t.Fatalf("前置标题 %q 不适合验证 ≤40 rune 追加规则", origTitle)
	}
	// 用 A-10 把 other 改成同名（人工标题允许与已有问题重名）。
	patchResp := doJSON(t, c, http.MethodPatch, fmt.Sprintf("/api/v1/questions/%d", other.qid), map[string]any{"title": origTitle})
	var patched struct {
		ID          uint64 `json:"id"`
		Title       string `json:"title"`
		TitleSource string `json:"title_source"`
	}
	rawPatch := requireAPIOK(t, patchResp, &patched)
	if patched.Title != origTitle || patched.TitleSource != "manual" {
		t.Fatalf("A-10 改 other 标题失败：%+v", patched)
	}
	if _, hasDetails := rawPatch["details"]; hasDetails {
		t.Logf("A-10 重名提示 details=%v", rawPatch["details"])
	}

	// 现在同用户除 main 外存在同名（other）→ 移出时新标题必须可区分。
	resp := doJSON(t, c, http.MethodPost, fmt.Sprintf("/api/v1/questions/%d/occurrences/%d/detach", main.qid, donor.occID), map[string]any{})
	var detach struct {
		NewQuestionID uint64 `json:"new_question_id"`
		Inherited     struct {
			Title bool `json:"title"`
		} `json:"inherited"`
	}
	requireAPIOK(t, resp, &detach)
	if detach.NewQuestionID == 0 {
		t.Fatalf("移出未返回 new_question_id")
	}
	known = append(known, detach.NewQuestionID)
	newD := detailOf(t, c, detach.NewQuestionID)
	newTitle := newD.Title
	t.Logf("重名移出新标题=%q（原题=%q，会话=%q）", newTitle, origTitle, convTitle)

	if newTitle == origTitle {
		t.Fatalf("存在同名问题时新标题仍逐字等于原标题 %q（无法区分）", newTitle)
	}
	if !strings.HasPrefix(newTitle, origTitle) {
		t.Fatalf("新标题 %q 应以原标题 %q 开头（仅追加会话标题简称）", newTitle, origTitle)
	}
	suffix := strings.TrimPrefix(newTitle, origTitle)
	if !strings.HasPrefix(suffix, "（") || !strings.HasSuffix(suffix, "）") {
		t.Fatalf("新标题后缀 %q 应为全角括号包裹的会话标题简称", suffix)
	}
	if !strings.Contains(suffix, "Q3-01") {
		t.Fatalf("新标题后缀 %q 未包含会话标题简称（会话标题=%q）", suffix, convTitle)
	}
	if n := utf8.RuneCountInString(newTitle); n > 40 {
		t.Fatalf("新标题 rune 数=%d > 40：%q", n, newTitle)
	}
	for _, bad := range []string{"移出", "拆分"} {
		if strings.Contains(newTitle, bad) {
			t.Fatalf("新标题 %q 不得包含动作词 %q", newTitle, bad)
		}
	}
	if newD.TitleSource != "ai" && newD.TitleSource != "fallback" {
		t.Fatalf("新问题 title_source=%q，期望继承 ai/fallback", newD.TitleSource)
	}
	if d := detailOf(t, c, main.qid); d.Title != origTitle {
		t.Fatalf("原问题标题被改写：%q → %q", origTitle, d.Title)
	}
	if d := detailOf(t, c, other.qid); d.Title != origTitle {
		t.Fatalf("重名问题 other 标题被改写：%q", d.Title)
	}
	// A-10 把 other 改名回唯一标题，避免影响后续用例对库内统计的读取（清理也会兜底）。
	doJSON(t, c, http.MethodPatch, fmt.Sprintf("/api/v1/questions/%d", other.qid), map[string]any{"title": "重名恢复" + fmt.Sprintf("%06d", time.Now().UnixNano()%1000000)})
}
