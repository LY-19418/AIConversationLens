package dto

// CategoryNode 是 A-13 的目录节点。children 恒为数组，便于前端直接遍历。
type CategoryNode struct {
	ID                        uint64                `json:"id"`
	Name                      string                `json:"name"`
	ParentID                  uint64                `json:"parent_id"`
	Level                     uint8                 `json:"level"`
	Path                      string                `json:"path"`
	SortOrder                 int                   `json:"sort_order"`
	IsSystem                  bool                  `json:"is_system"`
	Source                    string                `json:"source"`
	QuestionCount             int64                 `json:"question_count"`
	QuestionCountWithChildren int64                 `json:"question_count_with_children"`
	DeleteImpact              *CategoryDeleteImpact `json:"delete_impact,omitempty"`
	Children                  []CategoryNode        `json:"children"`
}

// CategoryDeleteImpact 是 A-13 with_impact 的删除影响，口径与 A-16 一致。
type CategoryDeleteImpact struct {
	SubtreeCount          int64 `json:"subtree_count"`
	AffectedQuestionCount int64 `json:"affected_question_count"`
}

// CategoryTreeData 是 A-13 的 data。
type CategoryTreeData struct {
	Tree            []CategoryNode `json:"tree"`
	UncategorizedID uint64         `json:"uncategorized_id"`
}
