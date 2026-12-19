// Package ai 定义 AI 能力层与业务层之间的唯一 Go 契约。
//
// 事实来源：docs/03 3.6（跨模块 Go 接口契约）。字段名、类型与语义必须与 03 一致；
// 本包只依赖标准库与 internal/pkg/apperr，不 import repository / service / model，
// 也不查库、不写库、不改片段归属（归属只能由 service 在事务内修改）。
package ai

import (
	"context"
	"time"
)

// 消息角色。AI 层只认这两种；系统提示不进入 Msg。
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// 归并判定枚举（match-1.0）。
const (
	VerdictSame      = "same"
	VerdictRelated   = "related"
	VerdictDifferent = "different"
)

// 问题意图枚举（split-1.0 / enrich-1.0）。
const (
	IntentConcept = "concept"
	IntentHowto   = "howto"
	IntentWhy     = "why"
	IntentCompare = "compare"
	IntentDebug   = "debug"
	IntentOther   = "other"
)

// SchemaVersion10 是 split-1.0 / enrich-1.0 / match-1.0 共用的版本号。
const SchemaVersion10 = "1.0"

// DefaultMaxSegments 是单次拆分输出上限（03 5.2）。
const DefaultMaxSegments = 40

// Msg 是送入 AI 层的一条消息只读视图。
type Msg struct {
	SeqNo        int
	Role         string // user | assistant
	Content      string
	ContentHash  string
	IsIncomplete bool
}

// IsUser 报告该消息是否为用户提问。
func (m Msg) IsUser() bool { return m.Role == RoleUser }

// IsAssistant 报告该消息是否为助手回答。
func (m Msg) IsAssistant() bool { return m.Role == RoleAssistant }

// SplitRequest 是一次问题拆分的输入窗口。
type SplitRequest struct {
	ConversationID    int64
	ConversationTitle string
	FromSeqNo         int
	Messages          []Msg // 待拆分窗口（含 2 条重叠上下文）
	TailContext       []Msg // 上一已确认片段尾部，用于判断延伸
	MaxSegments       int   // 默认 40
}

// Segment 是一个问题片段的边界与提示信息。
type Segment struct {
	StartSeqNo      int     `json:"start_seq_no"`
	EndSeqNo        int     `json:"end_seq_no"`
	AnchorUserSeqNo int     `json:"anchor_user_seq_no"`
	AnswerSeqNo     int     `json:"answer_seq_no"` // -1 = 无
	ExtendsPrevious bool    `json:"extends_previous_segment"`
	Confidence      float64 `json:"confidence"`
	TopicKey        string  `json:"topic_key"`
	Intent          string  `json:"intent"`
	TitleHint       string  `json:"title_hint"`
}

// SplitResult 是拆分阶段的通过校验后的结果。
// 03 3.6 只声明了返回类型名，未列出字段；此处按 03 5.2/5.5 的必要信息补齐。
type SplitResult struct {
	StartSeqNo int
	EndSeqNo   int
	Segments   []Segment
	Notes      string // 模型说明，仅日志；≤500 rune
	Normalized int    // V9/V10/V11 归一化修正次数
	Degraded   bool
	Meta       Meta
}

// ---- v1.2 归并判定（A-07）----

// MatchCandidate 是"候选问题"的只读视图，由 service 查库后传入（AI 层不查库）。
// R-17：不含 Platform 字段——候选召回与判定都不按平台过滤。
type MatchCandidate struct {
	QuestionID      int64
	Title           string
	TitleSource     string // ai | fallback | manual（人工值不参与自动归并，见 5.9）
	Keywords        []string
	Summary         string
	CategoryIDs     []int64
	LastDiscussedAt time.Time
}

// MatchRequest 是单片段归并判定的输入。
type MatchRequest struct {
	UserID       int64
	SegmentID    int64            // 片段在本次 job 内的临时标识（未落库时可为 0）
	QuestionText string           // 片段首条 user 消息（截断至 2000 rune）
	AnswerDigest string           // 代表回答前 500 rune，辅助判定
	Candidates   []MatchCandidate // 已按召回分排序，≤10（跨平台，不按平台过滤）
}

// MatchVerdict 是归并判定的输出；AI 只给建议，阈值与落库由 service 决定。
type MatchVerdict struct {
	Verdict          string  // same | related | different
	TargetQuestionID int64   // same/related 时给出；different 时为 0
	Score            float64 // 0~1
	Reason           string  // ≤200，仅日志
	Degraded         bool    // true = 召回/判定失败，按 different 处理
}

// Matcher 只做判定，不写库、不改归属。
type Matcher interface {
	Match(ctx context.Context, req MatchRequest) (MatchVerdict, error)
}

// ---- v1.3 重新关联（A-23，纯数据操作，AI 不参与）----

// RelinkRequest 由 handler 校验路径/请求体后组装；service 只认 id 与 user。
type RelinkRequest struct {
	UserID           int64
	FromQuestionID   int64 // 路径 {id}
	OccurrenceID     int64 // 路径 {occurrence_id}
	TargetQuestionID int64 // body.target_question_id
}

// RelinkResult 是 A-23 的落库结果。
type RelinkResult struct {
	OccurrenceID          int64
	FromQuestionID        int64
	ToQuestionID          int64
	AlreadyLinked         bool
	SourceQuestionDeleted bool
	TargetOccurrenceCount int
}

// QuestionRelinker 由 internal/service/question/relink.go 实现。
// 约束：单事务；只改 question_occurrences.question_id 与两侧计数/最近讨论时间；
// 写一条 action=relink 的日志；不修改目标标题/摘要/目录，不修改 messages/conversations/seq 区间。
type QuestionRelinker interface {
	Relink(ctx context.Context, req RelinkRequest) (RelinkResult, error)
}

// ---- v1.2 标题、摘要、分类（A-07 enrich）----

// SegmentView 是已定边界片段的内容视图，由 service 组装。
type SegmentView struct {
	Segment      Segment
	QuestionText string // 片段首条 user 原文
	AnswerText   string // 代表回答原文（可截断）
}

// CategoryNode 是目录树的一个只读节点。
type CategoryNode struct {
	ID       int64
	ParentID int64 // 0 = 根
	Name     string
	Level    int
	Path     string
	IsSystem bool // 「未分类」等系统目录
}

// Budget 约束一次 enrich 可新建目录的配额。
type Budget struct {
	MaxNewCategories int // 单 job 上限（03 5.4：≤3）
	UsedToday        int // 当日已用
}

// NewCategory 是模型建议新建的目录。
type NewCategory struct {
	Name     string
	ParentID int64
	Reason   string
}

// PipelineRequest 是一次批量 enrich 的输入。
type PipelineRequest struct {
	UserID         int64
	ConversationID int64
	Segments       []SegmentView  // 已定边界的片段（含首条 user 原文 + 代表回答）
	CategoryTree   []CategoryNode // 当前用户目录树
	Budget         Budget         // 最多新建几个目录、当日已用配额
}

// SegmentedQuestion 是一个片段的标题/摘要/分类/归并结果。
type SegmentedQuestion struct {
	Segment       Segment
	Title         string
	Summary       string // v1.2：≤200 rune
	Keywords      []string
	CategoryIDs   []int64
	NewCategories []NewCategory
	Match         MatchVerdict // v1.2：归并判定结果（由 service 应用于落库）
	TitleFallback bool         // true = 走了兜底标题
	Confidence    float64
}

// PipelineResult 是一次批量 enrich 的结果。
type PipelineResult struct {
	Segments []SegmentedQuestion
	Degraded bool // true = D-05′ 整会话降级
	Meta     Meta // provider/model/prompt_version/skill_version/tokens
}

// Meta 是可审计的调用元数据，写入 split_jobs 与日志。
type Meta struct {
	Provider       string
	Model          string
	PromptVersion  string
	SkillVersion   string
	MatcherVersion string
	TokensIn       int
	TokensOut      int
	LatencyMS      int64
	CandidateCount int
	Normalized     int
	Degraded       bool
	Stage          string // split | enrich | match
}

// Pipeline 是 worker 调用的 AI 门面。
type Pipeline interface {
	Split(ctx context.Context, req SplitRequest) (SplitResult, error)
	Match(ctx context.Context, req MatchRequest) (MatchVerdict, error) // 单片段判定
	Enrich(ctx context.Context, req PipelineRequest) (PipelineResult, error)
}
