// Q3-01 共享辅助：契约字段集合对照、统一响应断言、job 轮询、worker 检查、测试夹具 SQL。
// 只供 tests/api 包内用例复用，不进入生产代码。
package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ai-conversation-lens/tests/api"
)

// ---------- contracts 字段集合（事实来源：contracts/*.json） ----------

func loadContractFile(t *testing.T, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "contracts", name))
	if err != nil {
		t.Fatalf("读取 contracts/%s：%v", name, err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("解析 contracts/%s：%v", name, err)
	}
	return m
}

// contractKeysAt 返回样例中对象（或数组元素）的键集合：path 元素为 string 取对象键，为 int 取数组下标。
func contractKeysAt(t *testing.T, name string, path ...any) []string {
	t.Helper()
	var cur any = loadContractFile(t, name)
	for i, p := range path {
		switch key := p.(type) {
		case string:
			m, ok := cur.(map[string]any)
			if !ok {
				t.Fatalf("contracts/%s 第 %d 步 %q：当前不是对象", name, i, key)
			}
			v, ok := m[key]
			if !ok {
				t.Fatalf("contracts/%s 缺少键 %q", name, key)
			}
			cur = v
		case int:
			arr, ok := cur.([]any)
			if !ok || key >= len(arr) {
				t.Fatalf("contracts/%s 第 %d 步下标 %d 无效", name, i, key)
			}
			cur = arr[key]
		default:
			t.Fatalf("contracts/%s 不支持的 path 元素 %T", name, p)
		}
	}
	m, ok := cur.(map[string]any)
	if !ok {
		t.Fatalf("contracts/%s 目标不是对象（%T）", name, cur)
	}
	return sortedKeys(m)
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func requireExactKeys(t *testing.T, label string, obj map[string]any, want []string) {
	t.Helper()
	got := sortedKeys(obj)
	w := append([]string(nil), want...)
	sort.Strings(w)
	if !reflect.DeepEqual(got, w) {
		t.Fatalf("%s 字段集合不一致：\n got=%v\nwant=%v", label, got, w)
	}
}

// ---------- 统一请求/断言 ----------

func doJSON(t *testing.T, c *api.Client, method, path string, payload any) api.Response {
	t.Helper()
	var body []byte
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("序列化请求：%v", err)
		}
		body = b
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resp, err := c.Do(ctx, method, path, body, api.AuthHeader(c.Config().Token))
	if err != nil {
		t.Fatalf("%s %s：%v", method, path, err)
	}
	api.RequireRequestID(t, resp)
	return resp
}

func dataObject(t *testing.T, resp api.Response) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(resp.Envelope.Data, &m); err != nil {
		t.Fatalf("data 不是 JSON 对象：%v；data=%s", err, truncateBytes(resp.Envelope.Data, 300))
	}
	return m
}

// requireAPIOK 断言 200+code 0，返回 data 的通用 map，并按需反序列化到 out。
func requireAPIOK(t *testing.T, resp api.Response, out any) map[string]any {
	t.Helper()
	api.RequireStatus(t, resp, http.StatusOK)
	api.RequireCode(t, resp, api.CodeOK)
	raw := dataObject(t, resp)
	if out != nil {
		if err := json.Unmarshal(resp.Envelope.Data, out); err != nil {
			t.Fatalf("解析 data：%v；data=%s", err, truncateBytes(resp.Envelope.Data, 300))
		}
	}
	return raw
}

// requireAPIErr 断言错误状态码、业务码、data=null、request_id 与非内部泄露。
func requireAPIErr(t *testing.T, resp api.Response, status, code int) {
	t.Helper()
	api.RequireStatus(t, resp, status)
	api.RequireCode(t, resp, code)
	api.RequireRequestID(t, resp)
	api.RequireNoInternalLeak(t, resp)
	if string(resp.Envelope.Data) != "null" {
		t.Fatalf("错误响应 data 应为 null，实际 %s", truncateBytes(resp.Envelope.Data, 200))
	}
}

type mainPatchResult struct {
	ID          uint64 `json:"id"`
	Title       string `json:"title"`
	TitleSource string `json:"title_source"`
}

// jobListRaw 是 A-18 列表的原始结构（items 逐项保留通用 map 便于比对字段集合）。
type jobListRaw struct {
	Items []map[string]any
	Page  map[string]any
}

func listJobsRaw(t *testing.T, c *api.Client, query string, wantDataKeys []string) jobListRaw {
	t.Helper()
	resp := doJSON(t, c, http.MethodGet, "/api/v1/jobs"+query, nil)
	var data struct {
		Items []map[string]any `json:"items"`
		Page  map[string]any   `json:"page"`
	}
	raw := requireAPIOK(t, resp, &data)
	requireExactKeys(t, "A-18 data"+query, raw, wantDataKeys)
	if data.Items == nil {
		t.Fatalf("A-18 items 为 null（应为数组）：%s", query)
	}
	return jobListRaw{Items: data.Items, Page: data.Page}
}

func doAnonGet(t *testing.T, c *api.Client, path string) api.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := c.GetAnon(ctx, path)
	if err != nil {
		t.Fatalf("匿名 GET %s：%v", path, err)
	}
	return resp
}

func doAnonPost(t *testing.T, c *api.Client, path string) api.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := c.Do(ctx, http.MethodPost, path, nil, nil)
	if err != nil {
		t.Fatalf("匿名 POST %s：%v", path, err)
	}
	return resp
}

func truncateBytes(b []byte, n int) string {
	s := string(b)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// requireWorkerRunning 读取 /health/ready；worker 未在运行时 skip 并写明原因。
func requireWorkerRunning(t *testing.T, c *api.Client) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := c.GetAnon(ctx, "/health/ready")
	if err != nil {
		t.Skipf("读取 /health/ready 失败：%v", err)
	}
	var data struct {
		Status string `json:"status"`
		Worker string `json:"worker"`
		DB     string `json:"db"`
	}
	if err := json.Unmarshal(resp.Envelope.Data, &data); err != nil {
		t.Skipf("/health/ready 响应无法解析（status=%d）：%s", resp.Status, truncateBytes(resp.Body, 200))
	}
	if data.Worker != "running" {
		t.Skipf("worker 未启用（/health/ready worker=%q status=%q），本用例需要 worker=running 才能验证终态/领取；启动方式见 tests/README.md §6", data.Worker, data.Status)
	}
	return data.Worker
}

// ---------- job 对象（A-17 / A-18 / A-19 共用） ----------

type jobDetail struct {
	ID             uint64          `json:"id"`
	ConversationID uint64          `json:"conversation_id"`
	JobType        string          `json:"job_type"`
	Status         string          `json:"status"`
	Attempt        int             `json:"attempt"`
	MaxAttempts    int             `json:"max_attempts"`
	FromSeqNo      int             `json:"from_seq_no"`
	ToSeqNo        int             `json:"to_seq_no"`
	ErrorCode      *string         `json:"error_code"`
	ErrorMessage   *string         `json:"error_message"`
	Provider       *string         `json:"provider"`
	Model          *string         `json:"model"`
	PromptVersion  *string         `json:"prompt_version"`
	SkillVersion   *string         `json:"skill_version"`
	Stats          json.RawMessage `json:"stats"`
	CreatedAt      string          `json:"created_at"`
	StartedAt      *string         `json:"started_at"`
	FinishedAt     *string         `json:"finished_at"`
	DurationMS     *int64          `json:"duration_ms"`
	CanRetry       bool            `json:"can_retry"`
}

func jobTerminalStatus(s string) bool {
	switch s {
	case "succeeded", "failed", "skipped", "canceled":
		return true
	}
	return false
}

func getJob(t *testing.T, c *api.Client, id uint64) (map[string]any, jobDetail) {
	t.Helper()
	resp := doJSON(t, c, http.MethodGet, fmt.Sprintf("/api/v1/jobs/%d", id), nil)
	var d jobDetail
	raw := requireAPIOK(t, resp, &d)
	return raw, d
}

// waitJob 轮询 A-17 直到 status 命中 allowed；超时输出最后状态。
func waitJob(t *testing.T, c *api.Client, id uint64, timeout time.Duration, allowed ...string) (map[string]any, jobDetail) {
	t.Helper()
	set := make(map[string]bool, len(allowed))
	for _, s := range allowed {
		set[s] = true
	}
	deadline := time.Now().Add(timeout)
	for {
		raw, d := getJob(t, c, id)
		if set[d.Status] {
			return raw, d
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待 job %d 到状态 %v 超时（%s），最后 status=%q attempt=%d error=%v", id, allowed, timeout, d.Status, d.Attempt, ptrText(d.ErrorCode))
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// waitJobTerminal 等到 job 进入终态（含 partial，见 docs/03 2.7.1）；需要严格成功时由调用方断言 status。
func waitJobTerminal(t *testing.T, c *api.Client, id uint64, timeout time.Duration) (map[string]any, jobDetail) {
	t.Helper()
	return waitJob(t, c, id, timeout, "succeeded", "partial", "failed", "skipped", "canceled")
}

func ptrText(p *string) string {
	if p == nil {
		return "null"
	}
	return *p
}

func requireRFC3339(t *testing.T, label, value string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatalf("%s=%q 不是合法 RFC3339：%v", label, value, err)
	}
	return ts
}

// syncWithJob 同步构造会话（create_split_job=true），返回同步结果与 job id。
func syncWithJob(t *testing.T, c *api.Client, prefix, title string, pairs int) (syncData, uint64) {
	t.Helper()
	req := newSyncRequest(prefix, title, pairs)
	createJob := true
	req.Options.CreateSplitJob = &createJob
	data := postSyncOK(t, c, prefix+"-idem-"+api.UniqueSuffix(), req)
	if data.SplitJob == nil {
		t.Fatalf("同步 %s 未返回 split_job（create_split_job=true）", prefix)
	}
	return data, data.SplitJob.ID
}

// questionsOfConversation 返回会话的问题列表（按 id 升序便于断言，最多 100 条）。
func questionsOfConversation(t *testing.T, c *api.Client, conversationID uint64) []questionItem {
	t.Helper()
	list := listQuestions(t, c, fmt.Sprintf("?conversation_id=%d&page_size=100", conversationID))
	if list.Page.Total != len(list.Items) && list.Page.Total <= 100 {
		t.Fatalf("A-08 conversation_id=%d total=%d 与 items=%d 不一致", conversationID, list.Page.Total, len(list.Items))
	}
	sort.Slice(list.Items, func(i, j int) bool { return list.Items[i].ID < list.Items[j].ID })
	return list.Items
}

// occurrenceByStartSeq 查询某个问题的唯一/指定起点片段。
func occurrenceByStartSeq(t *testing.T, d questionDetailData, start int) occurrence {
	t.Helper()
	for _, o := range d.Occurrences {
		if o.StartSeqNo == start {
			return o
		}
	}
	t.Fatalf("问题 %d 找不到 start_seq_no=%d 的片段；实际=%v", d.ID, start, occurrenceRanges(d.Occurrences))
	return occurrence{}
}

func occurrenceRanges(occs []occurrence) string {
	parts := make([]string, 0, len(occs))
	for _, o := range occs {
		parts = append(parts, fmt.Sprintf("%d[%d-%d]", o.ID, o.StartSeqNo, o.EndSeqNo))
	}
	return strings.Join(parts, ",")
}

// mergeOccurrenceFixture 用 SQL 把 fromOccID 归并进 toQID 并删除空壳 fromQID（只用于本用例自建的会话数据）。
// 同步后的 Mock 归并尚未产生 merged 片段时，用于构造 A-22/A-23 前置数据。
func mergeOccurrenceFixture(t *testing.T, toQID, fromQID, fromOccID uint64, score float64) {
	t.Helper()
	sqlExec(t,
		fmt.Sprintf("UPDATE question_occurrences SET question_id=%d, merged_at=UTC_TIMESTAMP(3), merge_score=%.3f WHERE id=%d", toQID, score, fromOccID),
		fmt.Sprintf("DELETE FROM question_categories WHERE question_id=%d", fromQID),
		fmt.Sprintf("DELETE FROM questions WHERE id=%d", fromQID),
		fmt.Sprintf("UPDATE questions q SET occurrence_count=(SELECT COUNT(*) FROM question_occurrences o WHERE o.question_id=q.id), "+
			"first_discussed_at=COALESCE((SELECT MIN(COALESCE(m.message_time,m.collected_at)) FROM question_occurrences o JOIN messages m ON m.id=o.start_message_id WHERE o.question_id=q.id), first_discussed_at), "+
			"last_discussed_at=COALESCE((SELECT MAX(COALESCE(m.message_time,m.collected_at)) FROM question_occurrences o JOIN messages m ON m.id=o.end_message_id WHERE o.question_id=q.id), last_discussed_at) WHERE q.id=%d", toQID),
	)
}

func delCatBestEffort(t *testing.T, c *api.Client, categoryID uint64) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := c.Do(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/categories/%d", categoryID), nil, api.AuthHeader(c.Config().Token))
	if err != nil || resp.Status >= 400 {
		t.Logf("清理目录 %d：err=%v status=%d", categoryID, err, resp.Status)
	}
}

func sqlInt(t *testing.T, query string) int {
	t.Helper()
	n := sqlCount(t, query)
	if n < 0 {
		t.Fatalf("SQL 计数失败或无法解析：%s", query)
	}
	return n
}

func approx(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 0.0005
}
