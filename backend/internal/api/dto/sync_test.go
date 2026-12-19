package dto_test

import (
	"encoding/json"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
)

// TestSyncResultRejectedNullShape 对齐 contracts/a03-sync.response.rejected.json：
// rejected 条目必须显式输出 message_id / seq_no 为 null，不能因 omitempty 省略（R-02）。
func TestSyncResultRejectedNullShape(t *testing.T) {
	code := 10004
	raw, err := json.Marshal(dto.SyncResult{
		ClientIndex:  0,
		Status:       "rejected",
		ErrorCode:    &code,
		ErrorMessage: "内容长度超出限制",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"message_id", "seq_no"} {
		v, ok := got[key]
		if !ok {
			t.Fatalf("rejected 条目缺少 %q 键：%s", key, raw)
		}
		if string(v) != "null" {
			t.Fatalf("%q = %s，期望 null", key, v)
		}
	}
	if string(got["status"]) != `"rejected"` {
		t.Fatalf("status = %s，期望 rejected", got["status"])
	}
}
