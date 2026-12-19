package dto

import (
	"encoding/json"
	"time"
)

// JobDetail 是 A-17 的任务对象；A-18 的 items[] 与 A-19 的 data.job 复用同一结构。
// 可空字段不加 omitempty：契约要求空值显式输出为 null。
type JobDetail struct {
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
	CreatedAt      time.Time       `json:"created_at"`
	StartedAt      *time.Time      `json:"started_at"`
	FinishedAt     *time.Time      `json:"finished_at"`
	DurationMS     *uint32         `json:"duration_ms"`
	CanRetry       bool            `json:"can_retry"`
}

// JobRetryData 是 A-19 的响应 data。
type JobRetryData struct {
	Idempotent bool      `json:"idempotent"`
	Job        JobDetail `json:"job"`
}
