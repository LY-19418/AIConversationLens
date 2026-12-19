package dto

import "time"

// QuestionListItem 是 A-08 的列表项，字段与 docs/03 4.2.3 一致。
type QuestionListItem struct {
	ID                    uint64           `json:"id"`
	Title                 string           `json:"title"`
	Summary               *string          `json:"summary"`
	DisplayStatus         string           `json:"display_status"`
	PrimaryCategory       *PrimaryCategory `json:"primary_category"`
	CategoryIDs           []uint64         `json:"category_ids"`
	Keywords              []string         `json:"keywords"`
	OccurrenceCount       int              `json:"occurrence_count"`
	MergedOccurrenceCount int              `json:"merged_occurrence_count"`
	SourcePlatforms       []string         `json:"source_platforms"`
	LastDiscussedAt       *time.Time       `json:"last_discussed_at"`
	TitleIsManual         bool             `json:"title_is_manual"`
	CategoryIsManual      bool             `json:"category_is_manual"`
	CreatedAt             time.Time        `json:"created_at"`
}

// PrimaryCategory 是列表用的主目录展示字段。
type PrimaryCategory struct {
	ID   uint64 `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// QuestionSummary 是 A-08 的筛选计数，键名与 display_status 取值一致。
type QuestionSummary struct {
	Total      int64 `json:"total"`
	Processing int64 `json:"processing"`
	Ready      int64 `json:"ready"`
	NeedsRetry int64 `json:"needs_retry"`
	Incomplete int64 `json:"incomplete"`
}

// QuestionDetail 是 A-09 的 data。
type QuestionDetail struct {
	ID                    uint64                   `json:"id"`
	Title                 string                   `json:"title"`
	TitleSource           string                   `json:"title_source"`
	Summary               *string                  `json:"summary"`
	Keywords              []string                 `json:"keywords"`
	DisplayStatus         string                   `json:"display_status"`
	Categories            []QuestionCategoryItem   `json:"categories"`
	OccurrenceCount       int                      `json:"occurrence_count"`
	MergedOccurrenceCount int                      `json:"merged_occurrence_count"`
	FirstDiscussedAt      *time.Time               `json:"first_discussed_at"`
	LastDiscussedAt       *time.Time               `json:"last_discussed_at"`
	Occurrences           []QuestionOccurrenceItem `json:"occurrences"`
	OccurrencesHasMore    bool                     `json:"occurrences_has_more,omitempty"`
	CreatedAt             time.Time                `json:"created_at"`
	UpdatedAt             time.Time                `json:"updated_at"`
}

// QuestionCategoryItem 是 A-09 的目录项。
type QuestionCategoryItem struct {
	ID        uint64 `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Level     uint8  `json:"level"`
	IsPrimary bool   `json:"is_primary"`
	Source    string `json:"source"`
}

// QuestionOccurrenceItem 是 A-09 的讨论记录项。
type QuestionOccurrenceItem struct {
	ID                     uint64     `json:"id"`
	ConversationID         uint64     `json:"conversation_id"`
	ConversationTitle      string     `json:"conversation_title"`
	ConversationURL        string     `json:"conversation_url"`
	Platform               string     `json:"platform"`
	StartSeqNo             int        `json:"start_seq_no"`
	EndSeqNo               int        `json:"end_seq_no"`
	QuestionContent        string     `json:"question_content"`
	AnswerPreview          string     `json:"answer_preview"`
	AnswerPreviewCharCount int        `json:"answer_preview_char_count"`
	AnswerPreviewTruncated bool       `json:"answer_preview_truncated"`
	AnswerStatus           string     `json:"answer_status"`
	ContentChangedAt       *time.Time `json:"content_changed_at"`
	MergedAt               *time.Time `json:"merged_at"`
	MergeScore             *float64   `json:"merge_score"`
	CanDetach              bool       `json:"can_detach"`
	DiscussedAt            time.Time  `json:"discussed_at"`
}
