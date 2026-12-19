package model

import "time"

// Question 是问题索引。刻意没有 PlatformID（R-17）：平台由片段所属会话推导。
type Question struct {
	ID                      uint64         `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	UserID                  uint64         `gorm:"column:user_id;not null" json:"user_id"`
	Title                   string         `gorm:"column:title;size:120;not null" json:"title"`
	TitleNorm               string         `gorm:"column:title_norm;size:120;not null" json:"title_norm"`
	TitleSource             TitleSource    `gorm:"column:title_source;type:enum('ai','fallback','manual');not null;default:ai" json:"title_source"`
	Summary                 *string        `gorm:"column:summary;size:500" json:"summary"`
	Keywords                string         `gorm:"column:keywords;size:255;not null;default:''" json:"keywords"`
	Status                  QuestionStatus `gorm:"column:status;type:enum('processing','ready','needs_retry');not null;default:processing" json:"status"`
	OccurrenceCount         uint16         `gorm:"column:occurrence_count;not null;default:0" json:"occurrence_count"`
	FirstDiscussedAt        *time.Time     `gorm:"column:first_discussed_at;type:datetime(3)" json:"first_discussed_at"`
	LastDiscussedAt         *time.Time     `gorm:"column:last_discussed_at;type:datetime(3)" json:"last_discussed_at"`
	PrimaryCategoryID       *uint64        `gorm:"column:primary_category_id" json:"primary_category_id"`
	CategorySource          CategorySource `gorm:"column:category_source;type:enum('none','auto','manual');not null;default:none" json:"category_source"`
	HasIncompleteOccurrence bool           `gorm:"column:has_incomplete_occurrence;not null;default:0" json:"has_incomplete_occurrence"`
	CreatedAt               time.Time      `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
	UpdatedAt               time.Time      `gorm:"column:updated_at;type:datetime(3);not null" json:"updated_at"`
}

// TableName 返回表名。
func (Question) TableName() string { return "questions" }

// QuestionOccurrence 是讨论片段。只改归属，不动会话/seq/消息。
type QuestionOccurrence struct {
	ID                     uint64       `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	QuestionID             uint64       `gorm:"column:question_id;not null" json:"question_id"`
	ConversationID         uint64       `gorm:"column:conversation_id;not null;uniqueIndex:uk_occ_range,priority:1" json:"conversation_id"`
	UserID                 uint64       `gorm:"column:user_id;not null" json:"user_id"`
	StartMessageID         uint64       `gorm:"column:start_message_id;not null" json:"start_message_id"`
	EndMessageID           uint64       `gorm:"column:end_message_id;not null" json:"end_message_id"`
	AnswerMessageID        *uint64      `gorm:"column:answer_message_id" json:"answer_message_id"`
	StartSeqNo             int          `gorm:"column:start_seq_no;not null;uniqueIndex:uk_occ_range,priority:2" json:"start_seq_no"`
	EndSeqNo               int          `gorm:"column:end_seq_no;not null" json:"end_seq_no"`
	QuestionContent        string       `gorm:"column:question_content;type:mediumtext;not null" json:"question_content"`
	AnswerPreview          *string      `gorm:"column:answer_preview;type:mediumtext" json:"answer_preview"`
	AnswerPreviewCharCount uint32       `gorm:"column:answer_preview_char_count;not null;default:0" json:"answer_preview_char_count"`
	AnswerPreviewTruncated bool         `gorm:"column:answer_preview_truncated;not null;default:0" json:"answer_preview_truncated"`
	AnswerStatus           AnswerStatus `gorm:"column:answer_status;type:enum('complete','incomplete','missing');not null;default:complete" json:"answer_status"`
	ContentHash            string       `gorm:"column:content_hash;type:char(64);not null" json:"content_hash"`
	Source                 TitleSource  `gorm:"column:source;type:enum('ai','fallback','manual');not null;default:ai" json:"source"`
	Confidence             *float64     `gorm:"column:confidence;type:decimal(4,3)" json:"confidence"`
	ContentChangedAt       *time.Time   `gorm:"column:content_changed_at;type:datetime(3)" json:"content_changed_at"`
	MergedAt               *time.Time   `gorm:"column:merged_at;type:datetime(3)" json:"merged_at"`
	MergeScore             *float64     `gorm:"column:merge_score;type:decimal(4,3)" json:"merge_score"`
	CreatedAt              time.Time    `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
	UpdatedAt              time.Time    `gorm:"column:updated_at;type:datetime(3);not null" json:"updated_at"`
}

// TableName 返回表名。
func (QuestionOccurrence) TableName() string { return "question_occurrences" }

// Category 是树形目录。「未分类」是 is_system=1 的系统目录。
type Category struct {
	ID            uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	UserID        uint64    `gorm:"column:user_id;not null;uniqueIndex:uk_cat_name,priority:1;uniqueIndex:uk_cat_system,priority:1" json:"user_id"`
	ParentID      uint64    `gorm:"column:parent_id;not null;default:0;uniqueIndex:uk_cat_name,priority:2" json:"parent_id"`
	Name          string    `gorm:"column:name;size:32;not null" json:"name"`
	NameNorm      string    `gorm:"column:name_norm;size:32;not null;uniqueIndex:uk_cat_name,priority:3" json:"name_norm"`
	Path          string    `gorm:"column:path;size:255;not null;default:/" json:"path"`
	Level         uint8     `gorm:"column:level;not null;default:1" json:"level"`
	SortOrder     int       `gorm:"column:sort_order;not null;default:0" json:"sort_order"`
	IsSystem      bool      `gorm:"column:is_system;not null;default:0" json:"is_system"`
	SysKey        *string   `gorm:"column:sys_key;type:varchar(8) GENERATED ALWAYS AS (IF(is_system = 1, 'UNCAT', NULL)) STORED;uniqueIndex:uk_cat_system,priority:2;->" json:"-"`
	Source        string    `gorm:"column:source;type:enum('seed','auto','manual');not null;default:manual" json:"source"`
	QuestionCount uint32    `gorm:"column:question_count;not null;default:0" json:"question_count"`
	CreatedAt     time.Time `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at;type:datetime(3);not null" json:"updated_at"`
}

// TableName 返回表名。
func (Category) TableName() string { return "categories" }

// QuestionCategory 是问题与目录的多对多关联，每问题最多 2 条。
type QuestionCategory struct {
	ID         uint64         `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	QuestionID uint64         `gorm:"column:question_id;not null;uniqueIndex:uk_qc,priority:1" json:"question_id"`
	CategoryID uint64         `gorm:"column:category_id;not null;uniqueIndex:uk_qc,priority:2" json:"category_id"`
	UserID     uint64         `gorm:"column:user_id;not null" json:"user_id"`
	Source     CategorySource `gorm:"column:source;type:enum('auto','manual');not null;default:auto" json:"source"`
	SortOrder  uint8          `gorm:"column:sort_order;not null;default:1" json:"sort_order"`
	CreatedAt  time.Time      `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
}

// TableName 返回表名。
func (QuestionCategory) TableName() string { return "question_categories" }

// QuestionRelation 是问题关联。M1 只写 related。
type QuestionRelation struct {
	ID               uint64       `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	UserID           uint64       `gorm:"column:user_id;not null" json:"user_id"`
	SourceQuestionID uint64       `gorm:"column:source_question_id;not null;uniqueIndex:uk_rel,priority:1" json:"source_question_id"`
	TargetQuestionID uint64       `gorm:"column:target_question_id;not null;uniqueIndex:uk_rel,priority:2" json:"target_question_id"`
	RelationType     RelationType `gorm:"column:relation_type;type:enum('duplicate','related','prerequisite','follow_up');not null;uniqueIndex:uk_rel,priority:3" json:"relation_type"`
	Confidence       *float64     `gorm:"column:confidence;type:decimal(4,3)" json:"confidence"`
	Source           string       `gorm:"column:source;type:enum('auto','manual');not null;default:auto" json:"source"`
	CreatedAt        time.Time    `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
}

// TableName 返回表名。
func (QuestionRelation) TableName() string { return "question_relations" }
