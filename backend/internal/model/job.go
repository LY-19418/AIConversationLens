package model

import "time"

// SplitJob 是异步任务队列行（DB 队列 + 租约，不引入 Redis）。
type SplitJob struct {
	ID             uint64     `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	UserID         uint64     `gorm:"column:user_id;not null" json:"user_id"`
	ConversationID uint64     `gorm:"column:conversation_id;not null;uniqueIndex:uk_job_range,priority:1" json:"conversation_id"`
	JobType        JobType    `gorm:"column:job_type;type:enum('split','resplit','title_refresh','classify_refresh');not null;default:split;uniqueIndex:uk_job_range,priority:2" json:"job_type"`
	Status         JobStatus  `gorm:"column:status;type:enum('queued','running','succeeded','partial','failed','skipped','canceled');not null;default:queued" json:"status"`
	Priority       int8       `gorm:"column:priority;not null;default:5" json:"priority"`
	FromSeqNo      int        `gorm:"column:from_seq_no;not null;default:0;uniqueIndex:uk_job_range,priority:3" json:"from_seq_no"`
	ToSeqNo        int        `gorm:"column:to_seq_no;not null;default:0;uniqueIndex:uk_job_range,priority:4" json:"to_seq_no"`
	Attempt        uint16     `gorm:"column:attempt;not null;default:0" json:"attempt"`
	MaxAttempts    uint8      `gorm:"column:max_attempts;not null;default:3" json:"max_attempts"`
	Provider       *string    `gorm:"column:provider;size:32" json:"provider"`
	Model          *string    `gorm:"column:model;size:64" json:"model"`
	PromptVersion  *string    `gorm:"column:prompt_version;size:16" json:"prompt_version"`
	SkillVersion   *string    `gorm:"column:skill_version;size:16" json:"skill_version"`
	ErrorCode      *string    `gorm:"column:error_code;size:32" json:"error_code"`
	ErrorMessage   *string    `gorm:"column:error_message;size:500" json:"error_message"`
	LeaseOwner     *string    `gorm:"column:lease_owner;size:64" json:"lease_owner"`
	LeaseExpiresAt *time.Time `gorm:"column:lease_expires_at;type:datetime(3)" json:"lease_expires_at"`
	NextRetryAt    *time.Time `gorm:"column:next_retry_at;type:datetime(3)" json:"next_retry_at"`
	StartedAt      *time.Time `gorm:"column:started_at;type:datetime(3)" json:"started_at"`
	FinishedAt     *time.Time `gorm:"column:finished_at;type:datetime(3)" json:"finished_at"`
	DurationMS     *uint32    `gorm:"column:duration_ms" json:"duration_ms"`
	Stats          []byte     `gorm:"column:stats;type:json" json:"stats,omitempty"`
	CreatedAt      time.Time  `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at;type:datetime(3);not null" json:"updated_at"`
}

// TableName 返回表名。
func (SplitJob) TableName() string { return "split_jobs" }

// SyncBatch 是 Idempotency-Key 幂等记录，24h 内原样重放。
type SyncBatch struct {
	ID              uint64      `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	UserID          uint64      `gorm:"column:user_id;not null;uniqueIndex:uk_batch,priority:1" json:"user_id"`
	ClientRequestID string      `gorm:"column:client_request_id;size:64;not null;uniqueIndex:uk_batch,priority:2" json:"client_request_id"`
	RequestHash     string      `gorm:"column:request_hash;type:char(64);not null" json:"request_hash"`
	ConversationID  *uint64     `gorm:"column:conversation_id" json:"conversation_id"`
	Status          BatchStatus `gorm:"column:status;type:enum('processing','completed','failed');not null;default:processing" json:"status"`
	ResponseCode    int32       `gorm:"column:response_code;not null;default:0" json:"response_code"`
	ResponseBody    *string     `gorm:"column:response_body;type:mediumtext" json:"-"`
	ReceivedCount   uint32      `gorm:"column:received_count;not null;default:0" json:"received_count"`
	InsertedCount   uint32      `gorm:"column:inserted_count;not null;default:0" json:"inserted_count"`
	UpdatedCount    uint32      `gorm:"column:updated_count;not null;default:0" json:"updated_count"`
	UnchangedCount  uint32      `gorm:"column:unchanged_count;not null;default:0" json:"unchanged_count"`
	RejectedCount   uint32      `gorm:"column:rejected_count;not null;default:0" json:"rejected_count"`
	CreatedAt       time.Time   `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
	ExpiresAt       time.Time   `gorm:"column:expires_at;type:datetime(3);not null" json:"expires_at"`
}

// TableName 返回表名。
func (SyncBatch) TableName() string { return "sync_batches" }

// QuestionMergeLog 是归并/移出/重新关联的只追加审计。
type QuestionMergeLog struct {
	ID             uint64      `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	UserID         uint64      `gorm:"column:user_id;not null" json:"user_id"`
	OccurrenceID   uint64      `gorm:"column:occurrence_id;not null" json:"occurrence_id"`
	FromQuestionID uint64      `gorm:"column:from_question_id;not null" json:"from_question_id"`
	ToQuestionID   uint64      `gorm:"column:to_question_id;not null" json:"to_question_id"`
	Action         MergeAction `gorm:"column:action;type:enum('merge','detach','relink');not null" json:"action"`
	Actor          MergeActor  `gorm:"column:actor;type:enum('auto','manual');not null" json:"actor"`
	Score          *float64    `gorm:"column:score;type:decimal(4,3)" json:"score"`
	CreatedAt      time.Time   `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
}

// TableName 返回表名。
func (QuestionMergeLog) TableName() string { return "question_merge_logs" }

// Tables 返回按迁移顺序排列的全部 12 张业务表，供迁移后核对使用。
func Tables() []string {
	return []string{
		"users",
		"platforms",
		"conversations",
		"messages",
		"questions",
		"question_occurrences",
		"categories",
		"question_categories",
		"question_relations",
		"split_jobs",
		"sync_batches",
		"question_merge_logs",
	}
}
