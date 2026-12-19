package conversation_test

import (
	"context"
	"testing"
	"time"

	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/db"
	"github.com/ai-conversation-lens/backend/internal/model"
	convrepo "github.com/ai-conversation-lens/backend/internal/repository/conversation"
	msgrepo "github.com/ai-conversation-lens/backend/internal/repository/message"
)

// TestRepoCRUD 使用 3307 开发库；库不可用时 skip，并写明原因。
func TestRepoCRUD(t *testing.T) {
	cfg := config.Default()
	gdb, err := db.Open(cfg.DB)
	if err != nil {
		t.Skipf("测试库不可用（127.0.0.1:3307/ai_lens_dev）: %v", err)
	}
	ctx := context.Background()

	crepo := convrepo.New(gdb)
	mrepo := msgrepo.New(gdb)
	pcid := "repo-test-" + time.Now().UTC().Format("20060102150405.000000000")

	// 找一个可用平台（deepseek 种子必存在）。
	platform, err := crepo.PlatformByCode(ctx, "deepseek")
	if err != nil {
		t.Skipf("平台种子缺失: %v", err)
	}

	conv := &model.Conversation{
		UserID: 1, PlatformID: platform.ID, PlatformConversationID: pcid,
		Title: "repo 测试", URL: "https://example.com/" + pcid,
		MaxSeqNo: -1, SyncState: model.SyncPending, SplitState: model.SplitNone,
	}
	if err := crepo.Create(ctx, conv); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() {
		gdb.Exec("DELETE FROM messages WHERE conversation_id = ?", conv.ID)
		gdb.Exec("DELETE FROM conversations WHERE id = ?", conv.ID)
	})

	locked, err := crepo.LockByPlatformKey(ctx, 1, platform.ID, pcid)
	if err != nil || locked.ID != conv.ID {
		t.Fatalf("LockByPlatformKey: %+v, %v", locked, err)
	}

	rows := []model.Message{{
		ConversationID: conv.ID, UserID: 1, SeqNo: 0, DedupeKey: "pm:repo-1",
		Role: model.RoleUser, Content: "你好", ContentFormat: model.FormatMarkdown,
		ContentHash: "hash-1", CharCount: 2, CollectedAt: time.Now().UTC(),
	}}
	if err := mrepo.InsertBatch(ctx, rows); err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}

	found, err := mrepo.ByDedupeKeys(ctx, conv.ID, []string{"pm:repo-1"})
	if err != nil || len(found) != 1 {
		t.Fatalf("ByDedupeKeys: %d, %v", len(found), err)
	}

	if err := mrepo.UpdateContent(ctx, rows[0].ID, map[string]any{"content": "你好，世界", "content_hash": "hash-2"}); err != nil {
		t.Fatalf("UpdateContent: %v", err)
	}
	page, more, err := mrepo.ListPage(ctx, conv.ID, nil, nil, 10)
	if err != nil || len(page) != 1 || more {
		t.Fatalf("ListPage: %d, %v, %v", len(page), more, err)
	}

	if err := crepo.UpdateFields(ctx, conv.ID, map[string]any{"message_count": 1, "max_seq_no": 0, "sync_state": model.SyncSynced}); err != nil {
		t.Fatalf("UpdateFields: %v", err)
	}

	list, err := crepo.List(ctx, convrepo.Filter{UserID: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	foundConv := false
	for _, r := range list {
		if r.ID == conv.ID && r.PlatformCode == "deepseek" && r.MessageCount == 1 {
			foundConv = true
		}
	}
	if !foundConv {
		t.Fatalf("List 未返回测试会话或计数错误: %+v", list)
	}

	// R-04：Filter.UserID 必须真的参与过滤，换个用户查不到该会话。
	other, err := crepo.List(ctx, convrepo.Filter{UserID: 2, PageSize: 100})
	if err != nil {
		t.Fatalf("List(UserID=2): %v", err)
	}
	for _, r := range other {
		if r.ID == conv.ID {
			t.Fatalf("Filter.UserID=2 仍返回 user_id=1 的会话 %d", conv.ID)
		}
	}

	stats, err := crepo.Stats(ctx, convrepo.Filter{UserID: 1, PageSize: 100})
	if err != nil || stats.Total == 0 {
		t.Fatalf("Stats: %+v, %v", stats, err)
	}
}
