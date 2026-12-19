package sync

import (
	"strings"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func baseRequest() *dto.SyncRequest {
	pm := "m-1"
	return &dto.SyncRequest{
		ClientVersion:  "0.1.0",
		AdapterVersion: "ds-1.0.3",
		CollectedAt:    "2026-12-09T10:12:31+08:00",
		Conversation: dto.SyncConversation{
			Platform:               "deepseek",
			PlatformConversationID: "a1b2c3d4",
			Title:                  "Gin 中间件",
			URL:                    "https://chat.deepseek.com/a/chat/s/a1b2c3d4",
		},
		Messages: []dto.SyncMessage{{
			ClientIndex:       0,
			Role:              "user",
			Content:           "Ｇｉｎ 中间件是什么？\r\n",
			ContentFormat:     "markdown",
			PlatformMessageID: &pm,
			CollectedAt:       "2026-12-09T10:12:30+08:00",
		}},
	}
}

func TestValidateRequestAcceptsThreePlatforms(t *testing.T) {
	for _, platform := range []string{"deepseek", "doubao", "kimi"} {
		req := baseRequest()
		req.Conversation.Platform = platform
		if err := validateRequest(req); err != nil {
			t.Fatalf("platform %s: %v", platform, err)
		}
	}
}

func TestValidateRequestRejectsUnknownPlatform(t *testing.T) {
	req := baseRequest()
	req.Conversation.Platform = "chatgpt"
	err := validateRequest(req)
	if !apperr.Is(err, apperr.CodeUnsupported) {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateRequestLimit500(t *testing.T) {
	req := baseRequest()
	req.Messages = make([]dto.SyncMessage, 501)
	err := validateRequest(req)
	if !apperr.Is(err, apperr.CodeTooManyMessages) {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateMessagesComputesNormalizedHash(t *testing.T) {
	req := baseRequest()
	valid, rejected := validateMessages(req)
	if len(valid) != 1 || len(rejected) != 0 {
		t.Fatalf("valid=%d rejected=%d", len(valid), len(rejected))
	}
	if valid[0].contentHash == "" {
		t.Fatal("content_hash 未计算")
	}
	// NFKC + 行尾空白规范后，全角 Gin 与半角 Gin 必须得到同一 hash。
	req2 := baseRequest()
	req2.Messages[0].Content = "Gin 中间件是什么？"
	valid2, _ := validateMessages(req2)
	if valid[0].contentHash != valid2[0].contentHash {
		t.Fatalf("归一化后 hash 不一致: %s vs %s", valid[0].contentHash, valid2[0].contentHash)
	}
}

func TestValidateMessagesOversize(t *testing.T) {
	req := baseRequest()
	req.Messages[0].Content = strings.Repeat("a", 65537)
	valid, rejected := validateMessages(req)
	if len(valid) != 0 || len(rejected) != 1 {
		t.Fatalf("valid=%d rejected=%d", len(valid), len(rejected))
	}
	if rejected[0].ErrorCode == nil || *rejected[0].ErrorCode != 10004 {
		t.Fatalf("error = %+v", rejected[0])
	}
}

func TestValidateMessagesRejectBadRoleAndEmptyContent(t *testing.T) {
	req := baseRequest()
	req.Messages[0].Role = "tool"
	_, rejected := validateMessages(req)
	if len(rejected) != 1 || *rejected[0].ErrorCode != 10003 {
		t.Fatalf("rejected = %+v", rejected)
	}

	req = baseRequest()
	req.Messages[0].Content = "   "
	_, rejected = validateMessages(req)
	if len(rejected) != 1 || *rejected[0].ErrorCode != 10001 {
		t.Fatalf("rejected = %+v", rejected)
	}
}

func TestValidateMessagesDuplicateClientIndex(t *testing.T) {
	req := baseRequest()
	req.Messages = append(req.Messages, req.Messages[0])
	valid, rejected := validateMessages(req)
	if len(valid) != 1 || len(rejected) != 1 {
		t.Fatalf("valid=%d rejected=%d", len(valid), len(rejected))
	}
}

func TestValidateMessagesDedupeOrdinalFallback(t *testing.T) {
	req := baseRequest()
	req.Messages[0].PlatformMessageID = nil
	req.Messages = append(req.Messages, dto.SyncMessage{
		ClientIndex: 1, Role: "user", Content: "继续", CollectedAt: "2026-12-09T10:12:30+08:00",
	})
	req.Messages = append(req.Messages, dto.SyncMessage{
		ClientIndex: 2, Role: "user", Content: "继续", CollectedAt: "2026-12-09T10:12:30+08:00",
	})
	valid, rejected := validateMessages(req)
	if len(valid) != 3 || len(rejected) != 0 {
		t.Fatalf("valid=%d rejected=%d", len(valid), len(rejected))
	}
	ordinals := map[string]int{}
	for _, m := range valid {
		if m.contentHash == valid[1].contentHash {
			ordinals[m.contentHash]++
		}
	}
	if ordinals[valid[1].contentHash] != 2 {
		t.Fatalf("相同内容应有 2 条: %+v", ordinals)
	}
}
