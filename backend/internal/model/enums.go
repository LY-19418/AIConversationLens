// Package model 是数据库实体的 GORM 映射与枚举常量。
//
// 约束（docs/03 2.10）：不声明物理外键，级联由 service 单事务完成；
// 字段与 docs/08 DDL 逐项一致，不新增业务字段。
package model

// Role 是 messages.role。
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleSystem    Role = "system"
)

// Valid 报告角色是否在枚举内。
func (r Role) Valid() bool {
	switch r {
	case RoleUser, RoleAssistant, RoleSystem:
		return true
	}
	return false
}

// ContentFormat 是 messages.content_format。
type ContentFormat string

const (
	FormatText     ContentFormat = "text"
	FormatMarkdown ContentFormat = "markdown"
)

// Valid 报告格式是否合法。
func (f ContentFormat) Valid() bool {
	return f == FormatText || f == FormatMarkdown
}

// SyncState 是 conversations.sync_state。
type SyncState string

const (
	SyncPending SyncState = "pending"
	SyncSyncing SyncState = "syncing"
	SyncSynced  SyncState = "synced"
	SyncPartial SyncState = "partial"
	SyncFailed  SyncState = "failed"
)

// SplitState 是 conversations.split_state。
type SplitState string

const (
	SplitNone    SplitState = "none"
	SplitQueued  SplitState = "queued"
	SplitRunning SplitState = "running"
	SplitDone    SplitState = "done"
	SplitFailed  SplitState = "failed"
)

// QuestionStatus 是 questions.status。
type QuestionStatus string

const (
	QuestionProcessing QuestionStatus = "processing"
	QuestionReady      QuestionStatus = "ready"
	QuestionNeedsRetry QuestionStatus = "needs_retry"
)

// TitleSource 是 questions.title_source 与 occurrences.source 的取值。
type TitleSource string

const (
	SourceAI       TitleSource = "ai"
	SourceFallback TitleSource = "fallback"
	SourceManual   TitleSource = "manual"
)

// CategorySource 是 questions.category_source 与 question_categories.source。
// none 仅用于 questions.category_source。
type CategorySource string

const (
	CategoryNone   CategorySource = "none"
	CategoryAuto   CategorySource = "auto"
	CategoryManual CategorySource = "manual"
)

// AnswerStatus 是 question_occurrences.answer_status。
type AnswerStatus string

const (
	AnswerComplete   AnswerStatus = "complete"
	AnswerIncomplete AnswerStatus = "incomplete"
	AnswerMissing    AnswerStatus = "missing"
)

// JobType 是 split_jobs.job_type。
type JobType string

const (
	JobSplit           JobType = "split"
	JobResplit         JobType = "resplit"
	JobTitleRefresh    JobType = "title_refresh"
	JobClassifyRefresh JobType = "classify_refresh"
)

// JobStatus 是 split_jobs.status 七状态。
type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobPartial   JobStatus = "partial"
	JobFailed    JobStatus = "failed"
	JobSkipped   JobStatus = "skipped"
	JobCanceled  JobStatus = "canceled"
)

// BatchStatus 是 sync_batches.status。
type BatchStatus string

const (
	BatchProcessing BatchStatus = "processing"
	BatchCompleted  BatchStatus = "completed"
	BatchFailed     BatchStatus = "failed"
)

// MergeAction 是 question_merge_logs.action。
type MergeAction string

const (
	ActionMerge  MergeAction = "merge"
	ActionDetach MergeAction = "detach"
	ActionRelink MergeAction = "relink"
)

// MergeActor 是 question_merge_logs.actor。
type MergeActor string

const (
	ActorAuto   MergeActor = "auto"
	ActorManual MergeActor = "manual"
)

// RelationType 是 question_relations.relation_type。M1 只写 related。
type RelationType string

const (
	RelationDuplicate    RelationType = "duplicate"
	RelationRelated      RelationType = "related"
	RelationPrerequisite RelationType = "prerequisite"
	RelationFollowUp     RelationType = "follow_up"
)

// PlatformCode 是 platforms.code。三值都必须在字典里（R-17）。
type PlatformCode string

const (
	PlatformDeepSeek PlatformCode = "deepseek"
	PlatformDoubao   PlatformCode = "doubao"
	PlatformKimi     PlatformCode = "kimi"
)

// ValidPlatform 报告平台是否在同步白名单内（不看 enabled）。
func ValidPlatform(code string) bool {
	switch PlatformCode(code) {
	case PlatformDeepSeek, PlatformDoubao, PlatformKimi:
		return true
	}
	return false
}
