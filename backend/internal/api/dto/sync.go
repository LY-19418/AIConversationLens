// Package dto 定义接口请求/响应结构。字段名严格对应 docs/03 契约。
package dto

import (
	"encoding/json"
	"time"
)

// SyncRequest 是 A-03 的请求体。
type SyncRequest struct {
	ClientVersion  string           `json:"client_version"`
	AdapterVersion string           `json:"adapter_version"`
	CollectedAt    string           `json:"collected_at"`
	Conversation   SyncConversation `json:"conversation"`
	Messages       []SyncMessage    `json:"messages"`
	Options        SyncOptions      `json:"options"`
}

// SyncConversation 是请求中的会话部分。
type SyncConversation struct {
	Platform               string `json:"platform"`
	PlatformConversationID string `json:"platform_conversation_id"`
	Title                  string `json:"title"`
	URL                    string `json:"url"`
	IsDeletedOnPlatform    bool   `json:"is_deleted_on_platform"`
}

// SyncMessage 是请求中的单条消息。
type SyncMessage struct {
	ClientIndex       int             `json:"client_index"`
	Role              string          `json:"role"`
	Content           string          `json:"content"`
	ContentFormat     string          `json:"content_format"`
	PlatformMessageID *string         `json:"platform_message_id"`
	MessageTime       *string         `json:"message_time"`
	CollectedAt       string          `json:"collected_at"`
	IsIncomplete      bool            `json:"is_incomplete"`
	DOMLocator        json.RawMessage `json:"dom_locator"`
}

// SyncOptions 是同步选项。base_seq_no 仅作提示，服务端不信任。
type SyncOptions struct {
	CreateSplitJob *bool `json:"create_split_job"`
	BaseSeqNo      *int  `json:"base_seq_no"`
}

// SyncData 是 A-03 的 data。
type SyncData struct {
	ConversationID      uint64          `json:"conversation_id"`
	ConversationCreated bool            `json:"conversation_created"`
	IdempotentReplay    bool            `json:"idempotent_replay"`
	Batch               SyncBatchCounts `json:"batch"`
	Results             []SyncResult    `json:"results"`
	Cursor              SyncCursor      `json:"cursor"`
	SplitJob            *SyncJobRef     `json:"split_job"`
	Conversation        SyncConvSummary `json:"conversation"`
}

// SyncBatchCounts 是批次计数，始终完整返回。
type SyncBatchCounts struct {
	Received  int `json:"received"`
	Inserted  int `json:"inserted"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Rejected  int `json:"rejected"`
}

// SyncResult 是单条消息的处理结果；只返回非 unchanged 的条目。
type SyncResult struct {
	ClientIndex  int    `json:"client_index"`
	Status       string `json:"status"`
	MessageID    *int64 `json:"message_id"`
	SeqNo        *int   `json:"seq_no"`
	ErrorCode    *int   `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
}

// SyncCursor 是增量游标。
type SyncCursor struct {
	MaxSeqNo      int        `json:"max_seq_no"`
	LastMessageAt *time.Time `json:"last_message_at"`
}

// SyncJobRef 是入队任务的引用。
type SyncJobRef struct {
	ID     uint64 `json:"id"`
	Status string `json:"status"`
}

// SyncConvSummary 是响应中的会话摘要。
type SyncConvSummary struct {
	ID           uint64 `json:"id"`
	Title        string `json:"title"`
	MessageCount int64  `json:"message_count"`
	SyncState    string `json:"sync_state"`
}

// ConversationItem 是 A-04 的列表项。
type ConversationItem struct {
	ID                uint64     `json:"id"`
	Platform          string     `json:"platform"`
	Title             string     `json:"title"`
	URL               string     `json:"url"`
	MessageCount      int64      `json:"message_count"`
	QuestionCount     int64      `json:"question_count"`
	LastMessageAt     *time.Time `json:"last_message_at"`
	LastSyncedAt      *time.Time `json:"last_synced_at"`
	SyncState         string     `json:"sync_state"`
	SyncErrorCode     *string    `json:"sync_error_code"`
	SplitState        string     `json:"split_state"`
	IsPlatformDeleted bool       `json:"is_platform_deleted"`
	CreatedAt         time.Time  `json:"created_at"`
}

// ConversationDetail 是 A-05 的 data。
type ConversationDetail struct {
	ConversationItem
	SyncError   *SyncError `json:"sync_error"`
	LatestJob   *JobBrief  `json:"latest_job"`
	QuestionIDs []uint64   `json:"question_ids"`
}

// SyncError 是会话的同步错误。
type SyncError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// JobBrief 是任务摘要。
type JobBrief struct {
	ID           uint64     `json:"id"`
	JobType      string     `json:"job_type"`
	Status       string     `json:"status"`
	Attempt      int        `json:"attempt"`
	ErrorCode    *string    `json:"error_code"`
	ErrorMessage *string    `json:"error_message"`
	CreatedAt    time.Time  `json:"created_at"`
	FinishedAt   *time.Time `json:"finished_at"`
}

// MessageItem 是 A-06 的消息项。
type MessageItem struct {
	ID            uint64     `json:"id"`
	SeqNo         int        `json:"seq_no"`
	Role          string     `json:"role"`
	Content       string     `json:"content"`
	ContentFormat string     `json:"content_format"`
	CharCount     int        `json:"char_count"`
	MessageTime   *time.Time `json:"message_time"`
	CollectedAt   time.Time  `json:"collected_at"`
	IsIncomplete  bool       `json:"is_incomplete"`
	IsEdited      bool       `json:"is_edited"`
}
