package dto

// QuestionDetachRequest 是 A-22 的可选请求体。
// Title 与 CategoryIDs 用指针区分“未传”与“传空值/空数组”。
type QuestionDetachRequest struct {
	Title       *string   `json:"title"`
	CategoryIDs *[]uint64 `json:"category_ids"`
}

// DetachInherited 描述 A-22 新建问题实际继承自原问题的内容。
type DetachInherited struct {
	Title      bool `json:"title"`
	Summary    bool `json:"summary"`
	Categories int  `json:"categories"`
}

// QuestionDetachData 是 A-22 的响应 data。
// FromQuestionDeleted 仅在防御分支（原问题片段数归零被删除）出现，正常响应与契约样例一致。
type QuestionDetachData struct {
	NewQuestionID               uint64          `json:"new_question_id"`
	OccurrenceID                uint64          `json:"occurrence_id"`
	FromQuestionID              uint64          `json:"from_question_id"`
	AlreadyDetached             bool            `json:"already_detached"`
	Inherited                   DetachInherited `json:"inherited"`
	FromQuestionOccurrenceCount int             `json:"from_question_occurrence_count"`
	FromQuestionDeleted         bool            `json:"from_question_deleted,omitempty"`
}

// QuestionRelinkRequest 是 A-23 的请求体。
type QuestionRelinkRequest struct {
	TargetQuestionID *int64 `json:"target_question_id"`
}

// QuestionRelinkData 是 A-23 的响应 data。
type QuestionRelinkData struct {
	OccurrenceID          uint64 `json:"occurrence_id"`
	FromQuestionID        uint64 `json:"from_question_id"`
	ToQuestionID          uint64 `json:"to_question_id"`
	AlreadyLinked         bool   `json:"already_linked"`
	SourceQuestionDeleted bool   `json:"source_question_deleted"`
	TargetOccurrenceCount int    `json:"target_occurrence_count"`
}
