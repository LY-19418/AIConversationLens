package model

import "time"

// Conversation 是原始会话（聊天室）。平台信息的唯一载体。
type Conversation struct {
	ID                     uint64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	UserID                 uint64     `gorm:"column:user_id;not null;uniqueIndex:uk_conv_platform,priority:1" json:"user_id"`
	PlatformID             uint16     `gorm:"column:platform_id;not null;uniqueIndex:uk_conv_platform,priority:2" json:"platform_id"`
	PlatformConversationID string     `gorm:"column:platform_conversation_id;size:191;not null;uniqueIndex:uk_conv_platform,priority:3" json:"platform_conversation_id"`
	Title                  string     `gorm:"column:title;size:255;not null;default:''" json:"title"`
	URL                    string     `gorm:"column:url;size:1024;not null;default:''" json:"url"`
	MessageCount           uint32     `gorm:"column:message_count;not null;default:0" json:"message_count"`
	MaxSeqNo               int        `gorm:"column:max_seq_no;not null;default:-1" json:"max_seq_no"`
	LastMessageAt          *time.Time `gorm:"column:last_message_at;type:datetime(3)" json:"last_message_at"`
	SyncState              SyncState  `gorm:"column:sync_state;type:enum('pending','syncing','synced','partial','failed');not null;default:pending" json:"sync_state"`
	SyncErrorCode          *string    `gorm:"column:sync_error_code;size:32" json:"sync_error_code"`
	SyncErrorMessage       *string    `gorm:"column:sync_error_message;size:500" json:"sync_error_message"`
	LastSyncedAt           *time.Time `gorm:"column:last_synced_at;type:datetime(3)" json:"last_synced_at"`
	SplitState             SplitState `gorm:"column:split_state;type:enum('none','queued','running','done','failed');not null;default:none" json:"split_state"`
	LastSplitAt            *time.Time `gorm:"column:last_split_at;type:datetime(3)" json:"last_split_at"`
	IsPlatformDeleted      bool       `gorm:"column:is_platform_deleted;not null;default:0" json:"is_platform_deleted"`
	CreatedAt              time.Time  `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
	UpdatedAt              time.Time  `gorm:"column:updated_at;type:datetime(3);not null" json:"updated_at"`
}

// TableName 返回表名。
func (Conversation) TableName() string { return "conversations" }

// Message 是原始消息。content 永不改写，只覆盖版本时更新正文。
type Message struct {
	ID                uint64        `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ConversationID    uint64        `gorm:"column:conversation_id;not null;uniqueIndex:uk_msg_dedupe,priority:1;uniqueIndex:uk_msg_seq,priority:1" json:"conversation_id"`
	UserID            uint64        `gorm:"column:user_id;not null" json:"user_id"`
	SeqNo             int           `gorm:"column:seq_no;not null;uniqueIndex:uk_msg_seq,priority:2" json:"seq_no"`
	PlatformMessageID *string       `gorm:"column:platform_message_id;size:191" json:"platform_message_id"`
	DedupeKey         string        `gorm:"column:dedupe_key;size:255;not null;uniqueIndex:uk_msg_dedupe,priority:2" json:"dedupe_key"`
	ParentMessageID   *uint64       `gorm:"column:parent_message_id" json:"parent_message_id"`
	Role              Role          `gorm:"column:role;type:enum('user','assistant','system');not null" json:"role"`
	Content           string        `gorm:"column:content;type:mediumtext;not null" json:"content"`
	ContentFormat     ContentFormat `gorm:"column:content_format;type:enum('text','markdown');not null;default:markdown" json:"content_format"`
	ContentHash       string        `gorm:"column:content_hash;type:char(64);not null" json:"content_hash"`
	CharCount         uint32        `gorm:"column:char_count;not null;default:0" json:"char_count"`
	MessageTime       *time.Time    `gorm:"column:message_time;type:datetime(3)" json:"message_time"`
	CollectedAt       time.Time     `gorm:"column:collected_at;type:datetime(3);not null" json:"collected_at"`
	DOMLocator        []byte        `gorm:"column:dom_locator;type:json" json:"dom_locator,omitempty"`
	IsIncomplete      bool          `gorm:"column:is_incomplete;not null;default:0" json:"is_incomplete"`
	EditedAt          *time.Time    `gorm:"column:edited_at;type:datetime(3)" json:"edited_at"`
	CreatedAt         time.Time     `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
	UpdatedAt         time.Time     `gorm:"column:updated_at;type:datetime(3);not null" json:"updated_at"`
}

// TableName 返回表名。
func (Message) TableName() string { return "messages" }
