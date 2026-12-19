// Package conversation 提供会话表的数据访问。
package conversation

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/ai-conversation-lens/backend/internal/model"
)

// Repo 是会话仓库。
type Repo struct{ db *gorm.DB }

// New 构造仓库。
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// WithDB 返回绑定到指定事务/连接的副本。
func (r *Repo) WithDB(db *gorm.DB) *Repo { return &Repo{db: db} }

// LockByPlatformKey 用 SELECT ... FOR UPDATE 锁定会话行；不存在返回 gorm.ErrRecordNotFound。
// 同步按此顺序取锁，保证 seq 分配串行。
func (r *Repo) LockByPlatformKey(ctx context.Context, userID uint64, platformID uint16, platformConvID string) (*model.Conversation, error) {
	var row model.Conversation
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND platform_id = ? AND platform_conversation_id = ?", userID, platformID, platformConvID).
		Take(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// GetByID 按用户与 id 查会话。
func (r *Repo) GetByID(ctx context.Context, userID, id uint64) (*model.Conversation, error) {
	var row model.Conversation
	err := r.db.WithContext(ctx).Where("user_id = ? AND id = ?", userID, id).Take(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// LockByID 用 SELECT ... FOR UPDATE NOWAIT 锁定会话行；行被占用时返回错误。
// worker 落库与同步写同一会话时靠它串行化，避免 split_state 覆盖。
func (r *Repo) LockByID(ctx context.Context, id uint64) (*model.Conversation, error) {
	var row model.Conversation
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE", Options: "NOWAIT"}).
		Where("id = ?", id).Take(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// GetForUpdate 用阻塞式 SELECT ... FOR UPDATE 取会话，供 worker 落库事务使用。
func (r *Repo) GetForUpdate(ctx context.Context, id uint64) (*model.Conversation, error) {
	var row model.Conversation
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", id).Take(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// Create 插入会话并回填 id。
func (r *Repo) Create(ctx context.Context, conv *model.Conversation) error {
	if conv.CreatedAt.IsZero() {
		conv.CreatedAt = time.Now().UTC()
	}
	conv.UpdatedAt = conv.CreatedAt
	return r.db.WithContext(ctx).Create(conv).Error
}

// UpdateFields 按 id 更新指定列（白名单由 service 控制）。
func (r *Repo) UpdateFields(ctx context.Context, id uint64, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.Conversation{}).Where("id = ?", id).Updates(fields).Error
}

// MaxMessageTime 返回会话内 max(COALESCE(message_time, collected_at))。
func (r *Repo) MaxMessageTime(ctx context.Context, conversationID uint64) (*time.Time, error) {
	var value *time.Time
	err := r.db.WithContext(ctx).Raw(
		"SELECT MAX(COALESCE(message_time, collected_at)) FROM messages WHERE conversation_id = ?", conversationID,
	).Scan(&value).Error
	if err != nil {
		return nil, err
	}
	return value, nil
}

// CountMessages 返回会话消息数。
func (r *Repo) CountMessages(ctx context.Context, conversationID uint64) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.Message{}).Where("conversation_id = ?", conversationID).Count(&n).Error
	return n, err
}

// Filter 是会话列表筛选条件。
// UserID 必填，由 handler 从鉴权上下文透传，列表与统计共用（R-04）。
type Filter struct {
	UserID       uint64
	Query        string
	PlatformID   *uint16
	From         *time.Time
	To           *time.Time
	SyncState    string
	HasQuestions *bool
	CursorTime   *time.Time
	CursorID     int64
	PageSize     int
}

// Row 是列表行：会话 + 平台代码 + 问题数。
type Row struct {
	model.Conversation
	PlatformCode  string `gorm:"column:platform_code" json:"platform"`
	QuestionCount int64  `gorm:"column:question_count" json:"question_count"`
}

// base 构造带筛选的查询（分页与统计共用）。
func (r *Repo) base(ctx context.Context, f Filter) *gorm.DB {
	q := r.db.WithContext(ctx).Table("conversations AS c").
		Joins("JOIN platforms AS p ON p.id = c.platform_id").
		Where("c.user_id = ?", f.UserID)

	if f.Query != "" {
		q = q.Where("c.title LIKE ?", "%"+f.Query+"%")
	}
	if f.PlatformID != nil {
		q = q.Where("c.platform_id = ?", *f.PlatformID)
	}
	if f.From != nil {
		q = q.Where("c.last_message_at >= ?", f.From.UTC())
	}
	if f.To != nil {
		q = q.Where("c.last_message_at <= ?", f.To.UTC())
	}
	if f.SyncState != "" {
		q = q.Where("c.sync_state = ?", f.SyncState)
	}
	if f.HasQuestions != nil {
		if *f.HasQuestions {
			q = q.Where("EXISTS (SELECT 1 FROM question_occurrences o WHERE o.conversation_id = c.id)")
		} else {
			q = q.Where("NOT EXISTS (SELECT 1 FROM question_occurrences o WHERE o.conversation_id = c.id)")
		}
	}
	return q
}

// List 按 last_message_at DESC, id DESC 做 keyset 分页，返回 pageSize+1 行供判断 has_more。
func (r *Repo) List(ctx context.Context, f Filter) ([]Row, error) {
	q := r.base(ctx, f)
	if f.CursorTime != nil {
		q = q.Where(
			"(COALESCE(c.last_message_at, c.created_at) < ?) OR (COALESCE(c.last_message_at, c.created_at) = ? AND c.id < ?)",
			f.CursorTime.UTC(), f.CursorTime.UTC(), f.CursorID,
		)
	}
	var rows []Row
	err := q.
		Select("c.*, p.code AS platform_code, " +
			"(SELECT COUNT(DISTINCT o.question_id) FROM question_occurrences o WHERE o.conversation_id = c.id) AS question_count").
		Order("COALESCE(c.last_message_at, c.created_at) DESC, c.id DESC").
		Limit(f.PageSize + 1).
		Scan(&rows).Error
	return rows, err
}

// Summary 是 A-04 的筛选统计。
type Summary struct {
	Total       int64 `json:"total"`
	SyncFailed  int64 `json:"sync_failed"`
	SyncPartial int64 `json:"sync_partial"`
	Syncing     int64 `json:"syncing"`
	Processing  int64 `json:"processing"`
	Pending     int64 `json:"pending"`
}

// Stats 按当前筛选统计总数与各状态数（不受分页影响）。
func (r *Repo) Stats(ctx context.Context, f Filter) (Summary, error) {
	var s Summary
	base := r.base(ctx, f)
	if err := base.Count(&s.Total).Error; err != nil {
		return s, err
	}

	countBy := func(column string, values ...string) (int64, error) {
		var n int64
		q := r.base(ctx, f).Where("c."+column+" IN ?", values)
		err := q.Count(&n).Error
		return n, err
	}

	var err error
	if s.SyncFailed, err = countBy("sync_state", "failed"); err != nil {
		return s, err
	}
	if s.SyncPartial, err = countBy("sync_state", "partial"); err != nil {
		return s, err
	}
	if s.Syncing, err = countBy("sync_state", "syncing"); err != nil {
		return s, err
	}
	if s.Pending, err = countBy("sync_state", "pending"); err != nil {
		return s, err
	}
	if s.Processing, err = countBy("split_state", "queued", "running"); err != nil {
		return s, err
	}
	return s, nil
}

// QuestionIDs 返回该会话产出的问题 id（最多 50 个，按最近讨论倒序）。
func (r *Repo) QuestionIDs(ctx context.Context, conversationID uint64) ([]uint64, error) {
	var ids []uint64
	err := r.db.WithContext(ctx).Raw(`
		SELECT q.id
		FROM question_occurrences o
		JOIN questions q ON q.id = o.question_id
		WHERE o.conversation_id = ?
		GROUP BY q.id, q.last_discussed_at
		ORDER BY q.last_discussed_at DESC, q.id DESC
		LIMIT 50`, conversationID).Scan(&ids).Error
	return ids, err
}

// PlatformByCode 查询平台字典行。
func (r *Repo) PlatformByCode(ctx context.Context, code string) (*model.Platform, error) {
	var row model.Platform
	err := r.db.WithContext(ctx).Where("code = ?", code).Take(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// PlatformByID 按 id 查平台。
func (r *Repo) PlatformByID(ctx context.Context, id uint16) (*model.Platform, error) {
	var row model.Platform
	if err := r.db.WithContext(ctx).Where("id = ?", id).Take(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// QuestionCount 返回会话产出的问题数（去重）。
func (r *Repo) QuestionCount(ctx context.Context, conversationID uint64) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Raw(
		"SELECT COUNT(DISTINCT question_id) FROM question_occurrences WHERE conversation_id = ?", conversationID,
	).Scan(&n).Error
	return n, err
}

// ErrNotFound 暴露统一的未找到判断。
func ErrNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
