package dto

// CategoryCreateRequest 是 A-14 的请求体。
type CategoryCreateRequest struct {
	Name     string  `json:"name"`
	ParentID *uint64 `json:"parent_id"`
}

// CategoryUpdateRequest 是 A-15 的请求体，字段缺省表示不改。
type CategoryUpdateRequest struct {
	Name      *string `json:"name"`
	ParentID  *uint64 `json:"parent_id"`
	SortOrder *int    `json:"sort_order"`
}

// CategoryDeleteData 是 A-16 的响应。
type CategoryDeleteData struct {
	DeletedCategories    int64 `json:"deleted_categories"`
	AffectedQuestions    int64 `json:"affected_questions"`
	MovedToUncategorized int64 `json:"moved_to_uncategorized"`
}
