package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ai-conversation-lens/tests/api"
)

// ---- A-03 请求/响应镜像（只镜像本批断言用到的字段） ----

type syncConversation struct {
	Platform               string `json:"platform"`
	PlatformConversationID string `json:"platform_conversation_id"`
	Title                  string `json:"title"`
	URL                    string `json:"url"`
	IsDeletedOnPlatform    bool   `json:"is_deleted_on_platform"`
}

type syncMessage struct {
	ClientIndex       int     `json:"client_index"`
	Role              string  `json:"role"`
	Content           string  `json:"content"`
	ContentFormat     string  `json:"content_format,omitempty"`
	PlatformMessageID *string `json:"platform_message_id,omitempty"`
	MessageTime       *string `json:"message_time,omitempty"`
	CollectedAt       string  `json:"collected_at"`
	IsIncomplete      bool    `json:"is_incomplete,omitempty"`
}

type syncOptions struct {
	CreateSplitJob *bool `json:"create_split_job,omitempty"`
	BaseSeqNo      *int  `json:"base_seq_no,omitempty"`
}

type syncRequest struct {
	ClientVersion  string           `json:"client_version"`
	AdapterVersion string           `json:"adapter_version"`
	CollectedAt    string           `json:"collected_at"`
	Conversation   syncConversation `json:"conversation"`
	Messages       []syncMessage    `json:"messages"`
	Options        syncOptions      `json:"options"`
}

type syncResult struct {
	ClientIndex  int    `json:"client_index"`
	Status       string `json:"status"`
	MessageID    *int64 `json:"message_id"`
	SeqNo        *int   `json:"seq_no"`
	ErrorCode    *int   `json:"error_code"`
	ErrorMessage string `json:"error_message"`
}

type syncData struct {
	ConversationID      uint64 `json:"conversation_id"`
	ConversationCreated bool   `json:"conversation_created"`
	IdempotentReplay    bool   `json:"idempotent_replay"`
	Batch               struct {
		Received  int `json:"received"`
		Inserted  int `json:"inserted"`
		Updated   int `json:"updated"`
		Unchanged int `json:"unchanged"`
		Rejected  int `json:"rejected"`
	} `json:"batch"`
	Results []syncResult `json:"results"`
	Cursor  struct {
		MaxSeqNo      int     `json:"max_seq_no"`
		LastMessageAt *string `json:"last_message_at"`
	} `json:"cursor"`
	SplitJob *struct {
		ID     uint64 `json:"id"`
		Status string `json:"status"`
	} `json:"split_job"`
	Conversation struct {
		ID           uint64 `json:"id"`
		Title        string `json:"title"`
		MessageCount int64  `json:"message_count"`
		SyncState    string `json:"sync_state"`
	} `json:"conversation"`
}

const (
	syncPath     = "/api/v1/conversations/sync"
	adapterVer   = "ds-1.0.3"
	clientVer    = "0.1.0"
	longContent  = 64 * 1024
	tooLongBytes = longContent + 1
)

func rfc3339(t time.Time) string { return t.Format(time.RFC3339) }

// newSyncRequest 构造一次「同一主题下连续问答」的请求。
func newSyncRequest(convID, title string, pairs int) syncRequest {
	now := time.Now().UTC()
	msgs := make([]syncMessage, 0, pairs)
	for i := 0; i < pairs; i++ {
		pm := fmt.Sprintf("%s-m%03d", convID, i)
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs = append(msgs, syncMessage{
			ClientIndex:       i,
			Role:              role,
			Content:           fmt.Sprintf("构造消息 %03d：第 %d 轮问答内容。", i, i/2+1),
			ContentFormat:     "markdown",
			PlatformMessageID: &pm,
			CollectedAt:       rfc3339(now),
		})
	}
	return syncRequest{
		ClientVersion:  clientVer,
		AdapterVersion: adapterVer,
		CollectedAt:    rfc3339(now),
		Conversation: syncConversation{
			Platform:               "deepseek",
			PlatformConversationID: convID,
			Title:                  title,
			URL:                    "https://chat.deepseek.com/a/chat/s/" + convID,
			IsDeletedOnPlatform:    false,
		},
		Messages: msgs,
		Options:  syncOptions{},
	}
}

// postSync 序列化请求并带上幂等键；返回原始响应。
func postSync(t *testing.T, c *api.Client, key string, req syncRequest) api.Response {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("序列化请求：%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resp, err := c.PostJSON(ctx, syncPath, body, map[string]string{"Idempotency-Key": key})
	if err != nil {
		t.Fatalf("POST %s：%v", syncPath, err)
	}
	return resp
}

// postSyncOK 断言 200 + code 0 并解析 data。
func postSyncOK(t *testing.T, c *api.Client, key string, req syncRequest) syncData {
	t.Helper()
	resp := postSync(t, c, key, req)
	api.RequireStatus(t, resp, http.StatusOK)
	api.RequireCode(t, resp, api.CodeOK)
	api.RequireRequestID(t, resp)
	var data syncData
	resp.DecodeData(t, &data)
	// Q2-02 数据纪律：用例结束按会话 id 清理构造数据（无 mysql 客户端时只记日志）。
	if data.ConversationID != 0 {
		convID := data.ConversationID
		t.Cleanup(func() { cleanupConversationByID(t, convID) })
	}
	return data
}

// TestA03_InsertReplayAndDedupe 覆盖 TC-113 / TC-115 / TC-123。
func TestA03_InsertReplayAndDedupe(t *testing.T) {
	c := newClient(t)
	convID := "q102-insert-" + api.UniqueSuffix()
	req := newSyncRequest(convID, "Q1-02 同步新增与重放（构造）", 3)
	key := "q102-" + api.UniqueSuffix()

	first := postSyncOK(t, c, key, req)
	if !first.ConversationCreated {
		t.Fatalf("首次同步 conversation_created=false，期望 true")
	}
	if first.Batch.Inserted != 3 || first.Batch.Received != 3 {
		t.Fatalf("首次同步 batch=%+v，期望 received=3 inserted=3", first.Batch)
	}
	if first.Batch.Rejected != 0 {
		t.Fatalf("首次同步 rejected=%d，期望 0", first.Batch.Rejected)
	}
	if first.Cursor.MaxSeqNo != 2 {
		t.Fatalf("cursor.max_seq_no=%d，期望 2", first.Cursor.MaxSeqNo)
	}
	if first.Conversation.SyncState != "synced" {
		t.Fatalf("sync_state=%q，期望 synced", first.Conversation.SyncState)
	}
	if first.SplitJob == nil || first.SplitJob.Status != "queued" {
		t.Fatalf("split_job=%+v，期望 status=queued（默认 create_split_job=true）", first.SplitJob)
	}

	seq := map[int]int{}
	for _, r := range first.Results {
		if r.Status != "inserted" {
			t.Fatalf("results 出现非 inserted 条目：%+v", r)
		}
		if r.SeqNo == nil || r.MessageID == nil {
			t.Fatalf("inserted 条目缺 message_id/seq_no：%+v", r)
		}
		seq[r.ClientIndex] = *r.SeqNo
	}
	for i := 0; i < 3; i++ {
		if seq[i] != i {
			t.Fatalf("client_index=%d 的 seq=%d，期望 %d（服务端按 client_index 顺序连续分配）", i, seq[i], i)
		}
	}

	// 同 Key 同体：原样重放。
	replay := postSyncOK(t, c, key, req)
	if !replay.IdempotentReplay {
		t.Fatalf("同键同体重放 idempotent_replay=false，期望 true")
	}
	if replay.ConversationID != first.ConversationID {
		t.Fatalf("重放 conversation_id=%d，首次=%d，必须一致", replay.ConversationID, first.ConversationID)
	}
	if replay.Batch.Inserted != 3 {
		t.Fatalf("重放 batch.inserted=%d，期望与首次一致（3）", replay.Batch.Inserted)
	}

	// 新 Key 同体：消息级去重 → unchanged，results 为空数组而非 null。
	resp := postSync(t, c, "q102-"+api.UniqueSuffix(), req)
	api.RequireStatus(t, resp, http.StatusOK)
	api.RequireCode(t, resp, api.CodeOK)
	var dedupe syncData
	resp.DecodeData(t, &dedupe)
	if dedupe.Batch.Inserted != 0 || dedupe.Batch.Unchanged != 3 {
		t.Fatalf("新 Key 重传 batch=%+v，期望 inserted=0 unchanged=3", dedupe.Batch)
	}
	if dedupe.ConversationID != first.ConversationID {
		t.Fatalf("新 Key 重传 conversation_id 变化：%d → %d", first.ConversationID, dedupe.ConversationID)
	}
	var raw map[string]any
	resp.DecodeData(t, &raw)
	results, ok := raw["results"].([]any)
	if !ok {
		t.Fatalf("results 不是数组（期望 []）：%T %v", raw["results"], raw["results"])
	}
	if len(results) != 0 {
		t.Fatalf("全为 unchanged 时 results 应为空数组，实际 %d 条", len(results))
	}
}

// TestA03_SameKeyDifferentBody 覆盖 TC-116。
func TestA03_SameKeyDifferentBody(t *testing.T) {
	c := newClient(t)
	convID := "q102-reuse-" + api.UniqueSuffix()
	req := newSyncRequest(convID, "Q1-02 幂等键复用（构造）", 2)
	key := "q102-" + api.UniqueSuffix()

	postSyncOK(t, c, key, req)

	changed := req
	changed.Messages = append([]syncMessage(nil), req.Messages...)
	changed.Messages[0].Content += " 追加一句改动。"

	resp := postSync(t, c, key, changed)
	api.RequireStatus(t, resp, http.StatusConflict)
	api.RequireCode(t, resp, api.CodeIdempotencyReuse)
	api.RequireRequestID(t, resp)
	if string(resp.Envelope.Data) != "null" {
		t.Fatalf("失败响应 data 应为 null，实际 %s", resp.Envelope.Data)
	}
}

// TestA03_BatchLimit501 覆盖 TC-119。
func TestA03_BatchLimit501(t *testing.T) {
	c := newClient(t)
	convID := "q102-limit-" + api.UniqueSuffix()
	req := newSyncRequest(convID, "Q1-02 500 条上限（构造）", 501)

	resp := postSync(t, c, "q102-"+api.UniqueSuffix(), req)
	api.RequireStatus(t, resp, http.StatusBadRequest)
	api.RequireCode(t, resp, api.CodeTooManyMessages)
	api.RequireRequestID(t, resp)
}

// TestA03_Exact64KB 覆盖 TC-120 的通过侧：恰好 64KB 应入库。
func TestA03_Exact64KB(t *testing.T) {
	c := newClient(t)
	convID := "q102-64k-" + api.UniqueSuffix()
	req := newSyncRequest(convID, "Q1-02 单条 64KB 边界（构造）", 2)
	req.Messages[1].Content = strings.Repeat("a", longContent)

	data := postSyncOK(t, c, "q102-"+api.UniqueSuffix(), req)
	if data.Batch.Inserted != 2 || data.Batch.Rejected != 0 {
		t.Fatalf("恰好 64KB 应入库：batch=%+v", data.Batch)
	}
	if data.Conversation.SyncState != "synced" {
		t.Fatalf("sync_state=%q，期望 synced", data.Conversation.SyncState)
	}
}

// TestA03_PartialOversized 覆盖 TC-120 的拒绝侧与 4.4.7 的 partial 语义（AC-25）。
func TestA03_PartialOversized(t *testing.T) {
	c := newClient(t)
	convID := "q102-partial-" + api.UniqueSuffix()
	req := newSyncRequest(convID, "Q1-02 部分失败（构造）", 3)
	req.Messages[1].Content = strings.Repeat("b", tooLongBytes)

	data := postSyncOK(t, c, "q102-"+api.UniqueSuffix(), req)
	if data.Batch.Received != 3 || data.Batch.Inserted != 2 || data.Batch.Rejected != 1 {
		t.Fatalf("partial batch=%+v，期望 received=3 inserted=2 rejected=1", data.Batch)
	}
	if data.Conversation.SyncState != "partial" {
		t.Fatalf("sync_state=%q，期望 partial", data.Conversation.SyncState)
	}
	if data.Cursor.MaxSeqNo != 1 {
		t.Fatalf("cursor.max_seq_no=%d，期望 1（被拒条目不分配 seq）", data.Cursor.MaxSeqNo)
	}

	var rejected *syncResult
	for i := range data.Results {
		if data.Results[i].Status == "rejected" {
			rejected = &data.Results[i]
		}
	}
	if rejected == nil {
		t.Fatalf("results 中没有 rejected 条目：%+v", data.Results)
	}
	if rejected.ClientIndex != 1 {
		t.Fatalf("被拒条目 client_index=%d，期望 1", rejected.ClientIndex)
	}
	if rejected.ErrorCode == nil || *rejected.ErrorCode != api.CodeTooLong {
		t.Fatalf("被拒条目 error_code=%v，期望 %d", rejected.ErrorCode, api.CodeTooLong)
	}
	if rejected.MessageID != nil || rejected.SeqNo != nil {
		t.Fatalf("被拒条目不应有 message_id/seq_no：%+v", rejected)
	}
}

// TestA03_RejectedResultNullShape 是契约形状的严格断言（TC-120 / contracts/a03-sync.response.rejected.json）。
//
// 事实来源：contracts/a03-sync.response.rejected.json 中 rejected 条目显式写
// "message_id": null 与 "seq_no": null；docs/03 4.4.7 也要求字段为 null。
// Go 的 omitempty 会省略 nil 指针，导致字段消失，本用例专门盯这一点。
func TestA03_RejectedResultNullShape(t *testing.T) {
	c := newClient(t)
	convID := "q102-nullshape-" + api.UniqueSuffix()
	req := newSyncRequest(convID, "Q1-02 rejected 字段形状（构造）", 1)
	req.Messages[0].Content = strings.Repeat("c", tooLongBytes)

	resp := postSync(t, c, "q102-"+api.UniqueSuffix(), req)
	api.RequireStatus(t, resp, http.StatusOK)
	api.RequireCode(t, resp, api.CodeOK)

	var raw struct {
		ConversationID uint64           `json:"conversation_id"`
		Results        []map[string]any `json:"results"`
	}
	resp.DecodeData(t, &raw)
	if raw.ConversationID != 0 {
		conv := raw.ConversationID
		t.Cleanup(func() { cleanupConversationByID(t, conv) })
	}
	if len(raw.Results) != 1 {
		t.Fatalf("results 长度=%d，期望 1", len(raw.Results))
	}
	item := raw.Results[0]
	if item["status"] != "rejected" {
		t.Fatalf("status=%v，期望 rejected", item["status"])
	}
	for _, field := range []string{"message_id", "seq_no"} {
		v, exists := item[field]
		if !exists {
			t.Errorf("契约偏离：rejected 条目缺少 %q 键；必须显式输出 null（contracts/a03-sync.response.rejected.json）。实际条目=%v", field, item)
			continue
		}
		if v != nil {
			t.Errorf("%q=%v，期望 null", field, v)
		}
	}
	if _, ok := item["error_code"]; !ok {
		t.Errorf("rejected 条目缺少 error_code")
	}
	if _, ok := item["error_message"]; !ok {
		t.Errorf("rejected 条目缺少 error_message")
	}
}

// TestA03_Incremental 覆盖 TC-114：新 Key 增量、seq 接续、已存在不变。
func TestA03_Incremental(t *testing.T) {
	c := newClient(t)
	convID := "q102-incr-" + api.UniqueSuffix()
	req := newSyncRequest(convID, "Q1-02 增量同步（构造）", 2)
	first := postSyncOK(t, c, "q102-"+api.UniqueSuffix(), req)
	if first.Batch.Inserted != 2 || first.Cursor.MaxSeqNo != 1 {
		t.Fatalf("首批 batch=%+v cursor=%d，期望 inserted=2 max=1", first.Batch, first.Cursor.MaxSeqNo)
	}

	// 第二批：原 2 条 + 新增 2 条，base_seq_no 仅作提示。
	second := req
	second.Messages = append([]syncMessage(nil), req.Messages...)
	for i := 2; i < 4; i++ {
		pm := fmt.Sprintf("%s-m%03d", convID, i)
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		second.Messages = append(second.Messages, syncMessage{
			ClientIndex:       i,
			Role:              role,
			Content:           fmt.Sprintf("构造消息 %03d：增量新增的第 %d 轮。", i, i/2+1),
			ContentFormat:     "markdown",
			PlatformMessageID: &pm,
			CollectedAt:       rfc3339(time.Now().UTC()),
		})
	}
	base := 1
	second.Options.BaseSeqNo = &base

	data := postSyncOK(t, c, "q102-"+api.UniqueSuffix(), second)
	if data.Batch.Inserted != 2 || data.Batch.Unchanged != 2 {
		t.Fatalf("增量 batch=%+v，期望 inserted=2 unchanged=2", data.Batch)
	}
	if data.Cursor.MaxSeqNo != 3 {
		t.Fatalf("增量 cursor.max_seq_no=%d，期望 3", data.Cursor.MaxSeqNo)
	}
	if data.Conversation.SyncState != "synced" {
		t.Fatalf("sync_state=%q，期望 synced", data.Conversation.SyncState)
	}
}

// TestA03_EmptyBatchNewConversation 覆盖 4.4.4：新会话 + messages=[] 必须拒绝（30009）。
func TestA03_EmptyBatchNewConversation(t *testing.T) {
	c := newClient(t)
	convID := "q102-empty-" + api.UniqueSuffix()
	req := newSyncRequest(convID, "Q1-02 空批次（构造）", 0)
	req.Messages = []syncMessage{}

	resp := postSync(t, c, "q102-"+api.UniqueSuffix(), req)
	api.RequireStatus(t, resp, http.StatusBadRequest)
	api.RequireCode(t, resp, api.CodeTooManyMessages)
}

// TestA03_MissingIdempotencyKey 覆盖 TC-118。
func TestA03_MissingIdempotencyKey(t *testing.T) {
	c := newClient(t)
	req := newSyncRequest("q102-nokey-"+api.UniqueSuffix(), "Q1-02 缺少幂等键（构造）", 2)
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("序列化请求：%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := c.PostJSON(ctx, syncPath, body, nil)
	if err != nil {
		t.Fatalf("POST %s：%v", syncPath, err)
	}
	api.RequireStatus(t, resp, http.StatusBadRequest)
	api.RequireCode(t, resp, api.CodeInvalidParam)
}

// TestA03_SyncGoldenConversation 把黄金集 G-01 投影成一次真实同步。
// 目的：证明黄金集不仅能被解析，也能直接作为 A-03 的输入。
func TestA03_SyncGoldenConversation(t *testing.T) {
	c := newClient(t)
	set, err := api.LoadGoldenSet(api.GoldenDir())
	if err != nil {
		t.Fatalf("读取黄金集：%v", err)
	}
	room := set.Room("G-01")
	if room == nil {
		t.Fatalf("黄金集缺少 G-01")
	}

	convID := "gold-G-01-" + api.UniqueSuffix()
	req := syncRequest{
		ClientVersion:  clientVer,
		AdapterVersion: adapterVer,
		CollectedAt:    rfc3339(time.Now().UTC()),
		Conversation: syncConversation{
			Platform:               room.Platform,
			PlatformConversationID: convID,
			Title:                  room.ConversationTitle,
			URL:                    "https://chat.deepseek.com/a/chat/s/" + convID,
		},
		Messages: make([]syncMessage, 0, len(room.Messages)),
		Options:  syncOptions{CreateSplitJob: boolPtr(false)},
	}
	pinned := "2026-11-02T09:00:00+08:00"
	for _, m := range room.Messages {
		pm := fmt.Sprintf("%s-%s", convID, m.PlatformMessageID)
		mt := pinned
		req.Messages = append(req.Messages, syncMessage{
			ClientIndex:       m.SeqNo,
			Role:              m.Role,
			Content:           m.Content,
			ContentFormat:     m.ContentFormat,
			PlatformMessageID: &pm,
			MessageTime:       &mt,
			CollectedAt:       pinned,
		})
	}

	data := postSyncOK(t, c, "q102-"+api.UniqueSuffix(), req)
	if data.Batch.Inserted != len(room.Messages) {
		t.Fatalf("golden inserted=%d，期望 %d", data.Batch.Inserted, len(room.Messages))
	}
	if data.Cursor.MaxSeqNo != len(room.Messages)-1 {
		t.Fatalf("golden max_seq_no=%d，期望 %d", data.Cursor.MaxSeqNo, len(room.Messages)-1)
	}
	if data.Conversation.SyncState != "synced" {
		t.Fatalf("sync_state=%q，期望 synced", data.Conversation.SyncState)
	}
}

func boolPtr(b bool) *bool { return &b }
