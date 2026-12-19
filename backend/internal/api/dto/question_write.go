package dto

import "time"

// QuestionUpdateRequest 是 A-10 的请求体。指针用于区分“未传”与“传空值”。
type QuestionUpdateRequest struct {
	Title             *string   `json:"title"`
	CategoryIDs       *[]uint64 `json:"category_ids"`
	ExpectedUpdatedAt *string   `json:"expected_updated_at"`
}

// QuestionUpdateData 是 A-10 的响应（A-09 精简版）。
type QuestionUpdateData struct {
	ID             uint64                 `json:"id"`
	Title          string                 `json:"title"`
	TitleSource    string                 `json:"title_source"`
	Categories     []QuestionCategoryItem `json:"categories"`
	CategorySource string                 `json:"category_source"`
	UpdatedAt      time.Time              `json:"updated_at"`
}

// QuestionDeleteData 是 A-11 的响应。
type QuestionDeleteData struct {
	DeletedOccurrences int64 `json:"deleted_occurrences"`
}

// QuestionResplitRequest 是 A-12 的可选请求体。
type QuestionResplitRequest struct {
	Force bool `json:"force"`
}

// JobRef 是 A-12 返回的任务摘要（A-17 详情接口不在本批）。
type JobRef struct {
	ID             uint64    `json:"id"`
	ConversationID uint64    `json:"conversation_id"`
	JobType        string    `json:"job_type"`
	Status         string    `json:"status"`
	FromSeqNo      int       `json:"from_seq_no"`
	ToSeqNo        int       `json:"to_seq_no"`
	Attempt        int       `json:"attempt"`
	MaxAttempts    int       `json:"max_attempts"`
	CreatedAt      time.Time `json:"created_at"`
}

// QuestionResplitData 是 A-12 的响应。
type QuestionResplitData struct {
	Job              JobRef `json:"job"`
	RemovedQuestions int64  `json:"removed_questions"`
	KeptQuestions    int64  `json:"kept_questions"`
	Idempotent       bool   `json:"idempotent"`
}
