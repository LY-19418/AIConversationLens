// Q2-02 闭环用例：A-03 同步 → worker 拆分 → A-08 → A-09 → A-13。
//
// 数据纪律：
//   - 会话、分类名、平台消息 id 全部带运行期唯一前缀（q202-<nano>）；
//   - 结束按会话 id 清理 messages / question_occurrences / questions / question_categories / split_jobs / sync_batches / conversations；
//   - 分类用 A-14 建、A-16 删，名称为前缀数字，避免与种子目录重名；
//   - merged/can_detach 的 true 分支：M1 没有 A-22，用 SQL 在**本用例自己的会话**里插一条 merged 片段，断言后立即删除；
//   - 不依赖固定 id 与固定总数，只依赖 G-01 的 12 条样本与契约不变量。
package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ai-conversation-lens/tests/api"
)

type categoryCreateResult struct {
	ID                        uint64 `json:"id"`
	Name                      string `json:"name"`
	ParentID                  uint64 `json:"parent_id"`
	Level                     int    `json:"level"`
	Path                      string `json:"path"`
	IsSystem                  bool   `json:"is_system"`
	Source                    string `json:"source"`
	QuestionCount             int    `json:"question_count"`
	QuestionCountWithChildren int    `json:"question_count_with_children"`
}

type questionPatchResult struct {
	ID             uint64           `json:"id"`
	Title          string           `json:"title"`
	TitleSource    string           `json:"title_source"`
	Categories     []detailCategory `json:"categories"`
	CategorySource string           `json:"category_source"`
}

type categoryDeleteResult struct {
	DeletedCategories    int `json:"deleted_categories"`
	AffectedQuestions    int `json:"affected_questions"`
	MovedToUncategorized int `json:"moved_to_uncategorized"`
}

func postJSONOK(t *testing.T, c *api.Client, path string, payload any, out any) api.Response {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("序列化请求：%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, err := c.PostJSON(ctx, path, body, nil)
	if err != nil {
		t.Fatalf("POST %s：%v", path, err)
	}
	api.RequireRequestID(t, resp)
	if out != nil && resp.Envelope.Code == api.CodeOK {
		resp.DecodeData(t, out)
	}
	return resp
}

func patchJSONOK(t *testing.T, c *api.Client, path string, payload any, out any) api.Response {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("序列化请求：%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, err := c.Do(ctx, http.MethodPatch, path, body, api.AuthHeader(c.Config().Token))
	if err != nil {
		t.Fatalf("PATCH %s：%v", path, err)
	}
	api.RequireRequestID(t, resp)
	if out != nil && resp.Envelope.Code == api.CodeOK {
		resp.DecodeData(t, out)
	}
	return resp
}

func getRawOK(t *testing.T, c *api.Client, path string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := c.Get(ctx, path)
	if err != nil {
		t.Fatalf("GET %s：%v", path, err)
	}
	api.RequireStatus(t, resp, http.StatusOK)
	api.RequireCode(t, resp, api.CodeOK)
	return resp.RawObject(t)
}

// goldenRoom 取黄金集指定会话（默认 G-01，12 条消息）。
func goldenRoom(t *testing.T, id string) *api.GoldenRoom {
	t.Helper()
	set, err := api.LoadGoldenSet(api.GoldenDir())
	if err != nil {
		t.Fatalf("加载黄金集：%v", err)
	}
	for _, room := range set.Loaded {
		if room.ConversationID == id {
			return room
		}
	}
	t.Fatalf("黄金集里找不到 %s", id)
	return nil
}

// jobTerminal 返回 true 表示 job 已进入终态。
func jobTerminal(status string) bool {
	switch status {
	case "succeeded", "failed", "skipped", "cancelled":
		return true
	}
	return false
}

// TestClosedLoop_SyncToQuestions 是本轮的核心闭环：同步 12 条 → worker → 三个只读接口。
func TestClosedLoop_SyncToQuestions(t *testing.T) {
	c := api.NewClient(api.LoadConfig())
	api.SkipIfUnavailable(t, c)
	requireMySQL(t) // 闭环需要读 job 状态并清理

	ready := getRawOK(t, c, "/health/ready")
	worker, _ := ready["worker"].(string)
	if worker != "running" {
		t.Skipf("worker 未启用（health.worker=%q），闭环用例跳过；启动 worker 后重跑。启动方式见 tests/README.md §6", worker)
	}

	prefix := "q202-" + api.UniqueSuffix()
	now := time.Now().UTC()

	var (
		conversationID uint64
		questionIDs    []uint64
		rootCategoryID uint64
	)
	t.Cleanup(func() {
		// 先删本次建的目录（A-16 级联），再做会话级 SQL 清理；都是本用例自己的数据。
		if rootCategoryID != 0 {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			resp, err := c.Do(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/categories/%d", rootCategoryID), nil, api.AuthHeader(c.Config().Token))
			cancel()
			if err != nil || resp.Status >= 400 {
				t.Logf("清理目录 %d：err=%v status=%d", rootCategoryID, err, resp.Status)
			}
		}
		if conversationID != 0 {
			cleanupConversationData(t, conversationID, questionIDs)
		}
	})

	// 0. 基线。
	treeBefore := categoryTree(t, c, "")
	totalBefore := questionTotal(t, c, "")
	if totalBefore != treeTotals(treeBefore) {
		t.Fatalf("基线不一致：A-08 total=%d，A-13 合计=%d", totalBefore, treeTotals(treeBefore))
	}

	// 1. A-03 同步 G-01 的 12 条消息。
	room := goldenRoom(t, "G-01")
	if len(room.Messages) != 12 {
		t.Fatalf("G-01 消息数=%d，期望 12", len(room.Messages))
	}
	msgs := make([]syncMessage, 0, len(room.Messages))
	for _, m := range room.Messages {
		pm := fmt.Sprintf("%s-m%02d", prefix, m.SeqNo)
		ts := m.MessageTime
		msgs = append(msgs, syncMessage{
			ClientIndex:       m.SeqNo,
			Role:              m.Role,
			Content:           m.Content,
			ContentFormat:     m.ContentFormat,
			PlatformMessageID: &pm,
			MessageTime:       &ts,
			CollectedAt:       rfc3339(now),
		})
	}
	createJob := true
	req := syncRequest{
		ClientVersion:  clientVer,
		AdapterVersion: adapterVer,
		CollectedAt:    rfc3339(now),
		Conversation: syncConversation{
			Platform:               "deepseek",
			PlatformConversationID: prefix,
			Title:                  "Q2-02 闭环 " + prefix,
			URL:                    "https://chat.deepseek.com/a/chat/s/" + prefix,
		},
		Messages: msgs,
		Options:  syncOptions{CreateSplitJob: &createJob},
	}
	data := postSyncOK(t, c, prefix+"-idem", req)
	conversationID = data.ConversationID
	if data.ConversationID == 0 || data.Batch.Inserted != 12 {
		t.Fatalf("同步结果异常：conversation_id=%d inserted=%d", data.ConversationID, data.Batch.Inserted)
	}
	if data.SplitJob == nil {
		t.Fatalf("create_split_job=true 但 split_job=null")
	}
	t.Logf("同步完成：conversation_id=%d inserted=%d job=%d(%s)", data.ConversationID, data.Batch.Inserted, data.SplitJob.ID, data.SplitJob.Status)

	// 2. 等 worker：job 终态，最多 60s。
	deadline := time.Now().Add(60 * time.Second)
	status := ""
	for {
		status = sqlScalar(t, fmt.Sprintf(
			"SELECT status FROM split_jobs WHERE conversation_id = %d ORDER BY id DESC LIMIT 1", conversationID))
		if jobTerminal(status) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待 worker 超时（60s），job 状态=%q；检查 worker 是否在跑、队列是否卡住", status)
		}
		time.Sleep(1 * time.Second)
	}
	if status != "succeeded" {
		detail := sqlScalar(t, fmt.Sprintf(
			"SELECT COALESCE(error_message,'') FROM split_jobs WHERE conversation_id = %d ORDER BY id DESC LIMIT 1", conversationID))
		t.Fatalf("job 终态=%q（期望 succeeded），error=%q", status, detail)
	}
	elapsed := 60 - int(time.Until(deadline).Seconds())
	t.Logf("worker 处理完成：status=%s，约 %ds", status, elapsed)

	// 3. A-08：按 conversation_id 查得到，且片段覆盖 0..11。
	list := listQuestions(t, c, fmt.Sprintf("?conversation_id=%d&page_size=100", conversationID))
	if list.Page.Total == 0 || len(list.Items) == 0 {
		t.Fatalf("A-08 conversation_id=%d 未返回问题（worker 落库失败？）", conversationID)
	}
	if list.Page.Total != len(list.Items) {
		t.Fatalf("A-08 conversation_id 过滤 total=%d，返回条数=%d（page_size=100 应一次取完）", list.Page.Total, len(list.Items))
	}
	questionIDs = make([]uint64, 0, len(list.Items))
	for _, it := range list.Items {
		questionIDs = append(questionIDs, it.ID)
		if it.OccurrenceCount < 1 {
			t.Fatalf("问题 %d occurrence_count=%d，应 ≥1", it.ID, it.OccurrenceCount)
		}
	}
	n := len(questionIDs)
	if n < 2 || n > 11 {
		t.Fatalf("G-01 的 12 条消息拆出 %d 个问题，超出合理范围 2~11（Mock 或切窗逻辑异常）", n)
	}

	// 4. A-09：同一会话的片段连续覆盖 seq 0..11，不重叠不留缝。
	type span struct {
		question uint64
		start    int
		end      int
	}
	spans := make([]span, 0, 12)
	for _, qid := range questionIDs {
		d := detailOf(t, c, qid)
		if d.OccurrenceCount != len(d.Occurrences) {
			t.Fatalf("问题 %d occurrence_count=%d 与返回片段数=%d 不一致（未截断场景）", qid, d.OccurrenceCount, len(d.Occurrences))
		}
		for _, o := range d.Occurrences {
			if o.ConversationID != conversationID {
				t.Fatalf("问题 %d 片段 %d 属于会话 %d，期望 %d", qid, o.ID, o.ConversationID, conversationID)
			}
			spans = append(spans, span{question: qid, start: o.StartSeqNo, end: o.EndSeqNo})
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	if len(spans) == 0 || spans[0].start != 0 {
		t.Fatalf("片段未从 seq 0 开始：%+v", spans)
	}
	covered := 0
	prevEnd := -1
	for i, sp := range spans {
		if i > 0 && sp.start != prevEnd+1 {
			t.Fatalf("片段不连续/重叠：前一段结束=%d，下一段开始=%d（spans=%+v）", prevEnd, sp.start, spans)
		}
		covered += sp.end - sp.start + 1
		prevEnd = sp.end
	}
	if prevEnd != 11 || covered != 12 {
		t.Fatalf("片段覆盖 seq=%d、总消息=%d，期望覆盖到 11、总 12", prevEnd, covered)
	}

	// 5. A-13：计数增加恰为新增问题数。
	treeAfter := categoryTree(t, c, "")
	if got, want := treeTotals(treeAfter), totalBefore+n; got != want {
		t.Fatalf("A-13 合计=%d，期望基线 %d + 新增 %d = %d", got, totalBefore, n, want)
	}
	if got := questionTotal(t, c, ""); got != treeTotals(treeAfter) {
		t.Fatalf("同步后 A-08 total=%d 与 A-13 合计=%d 不一致", got, treeTotals(treeAfter))
	}

	// 6. 建两级目录，验证 A-08 含子目录 / A-10 人工分类 / A-09 目录回显。
	suffix := strconv.FormatInt(time.Now().UnixNano()%1000000, 10)
	root, resp := createCategory(t, c, "R"+suffix, 0)
	if resp.Status != http.StatusCreated {
		t.Fatalf("A-14 建根目录 HTTP=%d body=%s", resp.Status, resp.Body)
	}
	rootCategoryID = root.ID
	child, resp := createCategory(t, c, "C"+suffix, root.ID)
	if resp.Status != http.StatusCreated {
		t.Fatalf("A-14 建子目录 HTTP=%d body=%s", resp.Status, resp.Body)
	}

	target := questionIDs[0]
	patchResp := patchJSONOK(t, c, fmt.Sprintf("/api/v1/questions/%d", target), map[string]any{
		"category_ids": []uint64{child.ID},
	}, nil)
	api.RequireStatus(t, patchResp, http.StatusOK)
	api.RequireCode(t, patchResp, api.CodeOK)

	subtree := listQuestions(t, c, fmt.Sprintf("?category_id=%d&include_children=true&page_size=100", root.ID))
	if subtree.Page.Total != 1 || len(subtree.Items) != 1 || subtree.Items[0].ID != target {
		t.Fatalf("A-08 含子目录过滤：total=%d items=%v，期望仅问题 %d", subtree.Page.Total, itemIDs(subtree.Items), target)
	}
	if !subtree.Items[0].CategoryIsManual {
		t.Fatalf("A-08 问题 %d category_is_manual=false，A-10 后应为 true", target)
	}
	direct := questionTotal(t, c, fmt.Sprintf("?category_id=%d&include_children=false", root.ID))
	if direct != 0 {
		t.Fatalf("A-08 不含子目录时根目录 total=%d，期望 0", direct)
	}
	atChild := questionTotal(t, c, fmt.Sprintf("?category_id=%d", child.ID))
	if atChild != 1 {
		t.Fatalf("A-08 子目录 total=%d，期望 1", atChild)
	}

	detail := detailOf(t, c, target)
	if len(detail.Categories) != 1 || detail.Categories[0].ID != child.ID || !detail.Categories[0].IsPrimary {
		t.Fatalf("A-09 问题 %d 目录回显=%+v，期望唯一主目录 %d", target, detail.Categories, child.ID)
	}
	if detail.Categories[0].Source != "manual" {
		t.Fatalf("A-09 目录 source=%q，A-10 后应为 manual", detail.Categories[0].Source)
	}

	treeWithCat := categoryTree(t, c, "")
	var foundRoot *categoryNode
	for i := range treeWithCat.Tree {
		if treeWithCat.Tree[i].ID == root.ID {
			foundRoot = &treeWithCat.Tree[i]
			break
		}
	}
	if foundRoot == nil {
		t.Fatalf("A-13 未返回新建根目录 %d", root.ID)
	}
	if foundRoot.QuestionCount != 0 || foundRoot.QuestionCountWithChildren != 1 || len(foundRoot.Children) != 1 {
		t.Fatalf("A-13 新目录计数=%d/%d children=%d，期望 0/1/1", foundRoot.QuestionCount, foundRoot.QuestionCountWithChildren, len(foundRoot.Children))
	}
	if foundRoot.Children[0].QuestionCount != 1 {
		t.Fatalf("A-13 子目录 question_count=%d，期望 1", foundRoot.Children[0].QuestionCount)
	}

	// 7. merged/can_detach 的 true 分支：SQL 造一条本会话的 merged 片段，断言后删除。
	mergedOK := verifyMergedFlags(t, c, conversationID, target)
	if !mergedOK {
		t.Logf("merged 分支未验证（无可用 seq 或 SQL 不可用）")
	}

	// 8. A-12 错误码：会话已删 → 30008；问题无片段 → 30013。
	if len(questionIDs) < 2 {
		t.Logf("问题数=%d <2，30008/30013 分支跳过", len(questionIDs))
	} else {
		convDeleted := questionIDs[len(questionIDs)-1]
		noOcc := questionIDs[len(questionIDs)-2]

		// 30013：先删掉该问题的片段（只动本用例自己的数据）。
		sqlExec(t, fmt.Sprintf("DELETE FROM question_occurrences WHERE question_id = %d", noOcc))
		resp := postJSONOK(t, c, fmt.Sprintf("/api/v1/questions/%d/resplit", noOcc), map[string]any{}, nil)
		api.RequireStatus(t, resp, http.StatusConflict)
		api.RequireCode(t, resp, 30013)
		api.RequireNoInternalLeak(t, resp)
		t.Logf("A-12 无片段 → 409/30013（问题 %d）", noOcc)

		// 30008：删掉会话行（问题与片段仍在），A-12 应报会话已删。
		sqlExec(t, fmt.Sprintf("DELETE FROM conversations WHERE id = %d", conversationID))
		resp = postJSONOK(t, c, fmt.Sprintf("/api/v1/questions/%d/resplit", convDeleted), map[string]any{}, nil)
		api.RequireStatus(t, resp, http.StatusNotFound)
		api.RequireCode(t, resp, 30008)
		api.RequireNoInternalLeak(t, resp)
		t.Logf("A-12 会话已删 → 404/30008（问题 %d）", convDeleted)
	}

	// 9. 清理后校验：会话级查询归零、目录总计回到基线。
	if rootCategoryID != 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		delResp, err := c.Do(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/categories/%d", rootCategoryID), nil, api.AuthHeader(c.Config().Token))
		cancel()
		if err != nil {
			t.Fatalf("A-16 删除目录：%v", err)
		}
		api.RequireStatus(t, delResp, http.StatusOK)
		var del categoryDeleteResult
		delResp.DecodeData(t, &del)
		if del.DeletedCategories != 2 || del.AffectedQuestions != 1 {
			t.Fatalf("A-16 删除两级目录返回=%+v，期望 deleted=2 affected=1", del)
		}
		rootCategoryID = 0
	}
	cleanupConversationData(t, conversationID, questionIDs)
	if left := questionTotal(t, c, fmt.Sprintf("?conversation_id=%d", conversationID)); left != 0 {
		t.Fatalf("清理后 A-08 仍返回 %d 个问题（会话 %d）", left, conversationID)
	}
	treeEnd := categoryTree(t, c, "")
	if got := treeTotals(treeEnd); got != totalBefore {
		t.Fatalf("清理后 A-13 合计=%d，基线=%d（残留 %d）", got, totalBefore, got-totalBefore)
	}
	conversationID = 0
	questionIDs = nil
	t.Logf("闭环完成并清理：问题 %d 个、基线 %d → %d", n, totalBefore, treeTotals(treeEnd))
}

// verifyMergedFlags 用 SQL 插入一条 merged 片段，验证 A-09 的 merged_at / merge_score / can_detach 语义，随后删除。
// 仅在 M1 尚未实现 A-22 时使用；不修改其他会话。
func verifyMergedFlags(t *testing.T, c *api.Client, conversationID, questionID uint64) bool {
	t.Helper()
	if mysqlBin() == "" {
		t.Logf("未找到 mysql 客户端，merged 分支跳过")
		return false
	}
	// 找一个当前会话未占用的 start_seq_no（uk_occ_range 要求会话内唯一）。
	used := map[int]bool{}
	rows := sqlScalar(t, fmt.Sprintf(
		"SELECT GROUP_CONCAT(start_seq_no) FROM question_occurrences WHERE conversation_id = %d", conversationID))
	for _, part := range strings.Split(rows, ",") {
		if v, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
			used[v] = true
		}
	}
	free := -1
	for seq := 0; seq <= 11; seq++ {
		if !used[seq] {
			free = seq
			break
		}
	}
	if free < 0 {
		t.Logf("会话 %d 的 0..11 都已有片段，无法安全插入 merged 探针", conversationID)
		return false
	}
	msgID := sqlScalar(t, fmt.Sprintf("SELECT id FROM messages WHERE conversation_id = %d AND seq_no = %d", conversationID, free))
	if msgID == "" {
		t.Logf("找不到 seq=%d 的消息，merged 探针跳过", free)
		return false
	}
	marker := fmt.Sprintf("q202-merged-%d-%d", questionID, free)
	sqlExec(t, fmt.Sprintf(
		"INSERT INTO question_occurrences (question_id, conversation_id, user_id, start_message_id, end_message_id, "+
			"start_seq_no, end_seq_no, question_content, answer_preview, answer_preview_char_count, "+
			"answer_status, content_hash, source, merged_at, merge_score) VALUES "+
			"(%d, %d, 1, %s, %s, %d, %d, '%s', '', 0, 'missing', REPEAT('0',64), 'ai', NOW(3), 0.870)",
		questionID, conversationID, msgID, msgID, free, free, marker))
	fixtureID := sqlCount(t, fmt.Sprintf("SELECT id FROM question_occurrences WHERE question_content = '%s' LIMIT 1", marker))
	if fixtureID <= 0 {
		t.Fatalf("merged 探针插入后查不到行（marker=%s）", marker)
	}
	defer sqlExecBestEffort(t, fmt.Sprintf("DELETE FROM question_occurrences WHERE id = %d", fixtureID))

	d := detailOf(t, c, questionID)
	if d.OccurrenceCount != 2 || d.MergedOccurrenceCount != 1 {
		t.Fatalf("merged 探针后 occurrence_count=%d merged=%d，期望 2/1", d.OccurrenceCount, d.MergedOccurrenceCount)
	}
	seenMerged := false
	for _, o := range d.Occurrences {
		if o.MergedAt == nil {
			if o.CanDetach {
				t.Fatalf("未归并片段 %d 的 can_detach=true", o.ID)
			}
			continue
		}
		seenMerged = true
		if o.MergeScore == nil {
			t.Fatalf("merged 片段 %d 缺 merge_score", o.ID)
		}
		if !o.CanDetach {
			t.Fatalf("merged 片段 %d 在 occurrence_count=2 时 can_detach=false", o.ID)
		}
	}
	if !seenMerged {
		t.Fatalf("merged 探针后 A-09 未返回 merged_at 非空片段")
	}
	t.Logf("merged/can_detach 分支通过：问题 %d occurrence=2 merged=1 can_detach=true", questionID)
	item := listQuestions(t, c, fmt.Sprintf("?conversation_id=%d&page_size=100", conversationID))
	for _, it := range item.Items {
		if it.ID == questionID && (it.OccurrenceCount != 2 || it.MergedOccurrenceCount != 1) {
			t.Fatalf("A-08 列表 occurrence=%d merged=%d，期望 2/1", it.OccurrenceCount, it.MergedOccurrenceCount)
		}
	}
	return true
}

func createCategory(t *testing.T, c *api.Client, name string, parentID uint64) (categoryCreateResult, api.Response) {
	t.Helper()
	payload := map[string]any{"name": name}
	if parentID != 0 {
		payload["parent_id"] = parentID
	}
	var out categoryCreateResult
	resp := postJSONOK(t, c, "/api/v1/categories", payload, &out)
	return out, resp
}

func itemIDs(items []questionItem) []uint64 {
	ids := make([]uint64, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	return ids
}

func itemIDsTail() {}
