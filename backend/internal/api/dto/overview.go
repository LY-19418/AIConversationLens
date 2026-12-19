package dto

import "time"

// OverviewData 是 A-20 的响应 data，字段与口径严格按 docs/03 A-20，不增不减。
type OverviewData struct {
	ConversationCount  int64      `json:"conversation_count"`
	QuestionCount      int64      `json:"question_count"`
	ProcessingCount    int64      `json:"processing_count"`
	NeedsRetryCount    int64      `json:"needs_retry_count"`
	SyncPendingCount   int64      `json:"sync_pending_count"`
	SyncSyncingCount   int64      `json:"sync_syncing_count"`
	SyncFailedCount    int64      `json:"sync_failed_count"`
	SyncPartialCount   int64      `json:"sync_partial_count"`
	IncompleteCount    int64      `json:"incomplete_count"`
	UncategorizedCount int64      `json:"uncategorized_count"`
	LastSyncedAt       *time.Time `json:"last_synced_at"`
}
