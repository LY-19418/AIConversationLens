// Package question 提供问题表的基础数据访问。
package question

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/ai-conversation-lens/backend/internal/model"
)

// Repo 是问题仓库。
type Repo struct{ db *gorm.DB }

// New 构造仓库。
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// WithDB 返回绑定到事务的副本。
func (r *Repo) WithDB(db *gorm.DB) *Repo { return &Repo{db: db} }

// GetByID 按用户与 id 查问题。
func (r *Repo) GetByID(ctx context.Context, userID, id uint64) (*model.Question, error) {
	var q model.Question
	if err := r.db.WithContext(ctx).Where("user_id = ? AND id = ?", userID, id).Take(&q).Error; err != nil {
		return nil, err
	}
	return &q, nil
}

// LockByID 用 SELECT ... FOR UPDATE 锁定问题行，供写接口串行化（A-10/A-11）。
func (r *Repo) LockByID(ctx context.Context, userID, id uint64) (*model.Question, error) {
	var q model.Question
	if err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND id = ?", userID, id).Take(&q).Error; err != nil {
		return nil, err
	}
	return &q, nil
}

// ExistsTitleNorm 报告同用户下是否已有相同 title_norm；excludeID 用于改标题时排除自身。
func (r *Repo) ExistsTitleNorm(ctx context.Context, userID uint64, norm string, excludeID uint64) (bool, error) {
	var n int64
	q := r.db.WithContext(ctx).Model(&model.Question{}).
		Where("user_id = ? AND title_norm = ?", userID, norm)
	if excludeID != 0 {
		q = q.Where("id <> ?", excludeID)
	}
	if err := q.Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// ExistsTitleNormExcept 报告同用户下除 exceptIDs 之外是否已有相同 title_norm（A-22 继承标题去重）。
func (r *Repo) ExistsTitleNormExcept(ctx context.Context, userID uint64, norm string, exceptIDs []uint64) (bool, error) {
	var n int64
	q := r.db.WithContext(ctx).Model(&model.Question{}).
		Where("user_id = ? AND title_norm = ?", userID, norm)
	if len(exceptIDs) > 0 {
		q = q.Where("id NOT IN ?", exceptIDs)
	}
	if err := q.Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// LockByIDs 按 id 升序锁定问题行，供 A-16 重算主目录时串行化。
func (r *Repo) LockByIDs(ctx context.Context, userID uint64, ids []uint64) ([]model.Question, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []model.Question
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND id IN ?", userID, ids).
		Order("id ASC").Find(&rows).Error
	return rows, err
}

// ListReadyForRecall 返回同用户、状态 ready 的问题候选池（docs/03 5.9.1）。
// 刻意不按平台过滤（R-17：questions 无 platform_id，跨平台同题可归并）；
// excludeID != 0 时排除当前片段所属问题，防止自环（M5）。
func (r *Repo) ListReadyForRecall(ctx context.Context, userID, excludeID uint64) ([]model.Question, error) {
	q := r.db.WithContext(ctx).
		Select("id, user_id, title, title_source, summary, keywords, status, last_discussed_at").
		Where("user_id = ? AND status = ?", userID, model.QuestionReady)
	if excludeID != 0 {
		q = q.Where("id <> ?", excludeID)
	}
	var rows []model.Question
	err := q.Order("id ASC").Find(&rows).Error
	return rows, err
}

// Create 插入问题。
func (r *Repo) Create(ctx context.Context, q *model.Question) error {
	return r.db.WithContext(ctx).Create(q).Error
}

// UpdateFields 更新指定列。
func (r *Repo) UpdateFields(ctx context.Context, id uint64, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.Question{}).Where("id = ?", id).Updates(fields).Error
}

// Delete 删除问题行（派生数据级联由 service 负责）。
func (r *Repo) Delete(ctx context.Context, userID, id uint64) error {
	return r.db.WithContext(ctx).Where("user_id = ? AND id = ?", userID, id).Delete(&model.Question{}).Error
}

// ListByIDs 批量按 id 取问题。
func (r *Repo) ListByIDs(ctx context.Context, userID uint64, ids []uint64) ([]model.Question, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []model.Question
	err := r.db.WithContext(ctx).Where("user_id = ? AND id IN ?", userID, ids).Find(&rows).Error
	return rows, err
}

// Count 返回用户问题数。
func (r *Repo) Count(ctx context.Context, userID uint64) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.Question{}).Where("user_id = ?", userID).Count(&n).Error
	return n, err
}

// Filter 是 A-08 的查询条件。CategoryID=0 表示不按目录过滤。
type Filter struct {
	UserID         uint64
	CategoryID     uint64
	CategoryPath   string
	Uncategorized  bool
	Query          string
	DisplayStatus  string
	ConversationID *uint64
	CursorTime     *time.Time
	CursorID       int64
	PageSize       int
	Sort           string
}

// sortExpr 返回排序与游标共用的时间表达式，避免 NULL 打乱 keyset 分页。
func (f Filter) sortExpr() string {
	if f.Sort == SortCreatedAt {
		return "q.created_at"
	}
	return "COALESCE(q.last_discussed_at, q.created_at)"
}

// Sort 可选值（docs/03 A-08）。
const (
	SortLastDiscussedAt = "last_discussed_at"
	SortCreatedAt       = "created_at"
)

// base 构造带筛选的查询（列表与统计共用）。
func (r *Repo) base(ctx context.Context, f Filter) *gorm.DB {
	q := r.db.WithContext(ctx).Table("questions AS q").Where("q.user_id = ?", f.UserID)

	if f.CategoryID != 0 {
		const sub = "EXISTS (SELECT 1 FROM question_categories qc JOIN categories c ON c.id = qc.category_id WHERE qc.question_id = q.id"
		if f.CategoryPath != "" {
			// 含子目录：path 前缀匹配自身与后代（docs/03 A-08 include_children）。
			q = q.Where(sub+" AND (c.id = ? OR c.path LIKE CONCAT(?, '%')))", f.CategoryID, f.CategoryPath)
		} else {
			q = q.Where(sub+" AND c.id = ?)", f.CategoryID)
		}
	} else if f.CategoryPath != "" {
		q = q.Where("EXISTS (SELECT 1 FROM question_categories qc JOIN categories c ON c.id = qc.category_id WHERE qc.question_id = q.id AND c.path LIKE CONCAT(?, '%'))", f.CategoryPath)
	}
	if f.Uncategorized {
		q = q.Where("EXISTS (SELECT 1 FROM question_categories qc JOIN categories c ON c.id = qc.category_id WHERE qc.question_id = q.id AND c.is_system = 1)")
	}
	if f.Query != "" {
		like := "%" + f.Query + "%"
		q = q.Where("(q.title LIKE ? OR q.keywords LIKE ?)", like, like)
	}
	switch f.DisplayStatus {
	case "processing":
		q = q.Where("q.status = ?", model.QuestionProcessing)
	case "needs_retry":
		q = q.Where("q.status = ?", model.QuestionNeedsRetry)
	case "incomplete":
		q = q.Where("q.status = ? AND q.has_incomplete_occurrence = 1", model.QuestionReady)
	case "ready":
		q = q.Where("q.status = ? AND q.has_incomplete_occurrence = 0", model.QuestionReady)
	}
	if f.ConversationID != nil {
		q = q.Where("EXISTS (SELECT 1 FROM question_occurrences o WHERE o.question_id = q.id AND o.conversation_id = ?)", *f.ConversationID)
	}
	return q
}

// List 按排序键做 keyset 分页，返回 pageSize+1 行供判断 has_more。
func (r *Repo) List(ctx context.Context, f Filter) ([]model.Question, error) {
	q := r.base(ctx, f)
	if f.CursorTime != nil {
		expr := f.sortExpr()
		at := f.CursorTime.UTC()
		q = q.Where("("+expr+" < ?) OR ("+expr+" = ? AND q.id < ?)", at, at, f.CursorID)
	}
	var rows []model.Question
	err := q.Select("q.*").
		Order(f.sortExpr() + " DESC, q.id DESC").
		Limit(f.PageSize + 1).
		Scan(&rows).Error
	return rows, err
}

// Summary 是 A-08 的状态分布统计。
type Summary struct {
	Total      int64
	Processing int64
	Ready      int64
	NeedsRetry int64
	Incomplete int64
}

type statusCount struct {
	DisplayStatus string `gorm:"column:display_status"`
	Total         int64  `gorm:"column:total"`
}

// Stats 统计当前筛选下的总数与各 display_status 数。
//
// 分布刻意不加 display_status 过滤：选中“处理中”时其余计数仍有意义；
// Total 则跟随完整筛选（含状态），以保证 page.total 与 items 口径一致。
func (r *Repo) Stats(ctx context.Context, f Filter) (Summary, error) {
	var s Summary

	dist := f
	dist.DisplayStatus = ""
	var rows []statusCount
	if err := r.base(ctx, dist).
		Select("CASE WHEN q.status = 'processing' THEN 'processing' " +
			"WHEN q.status = 'needs_retry' THEN 'needs_retry' " +
			"WHEN q.has_incomplete_occurrence = 1 THEN 'incomplete' ELSE 'ready' END AS display_status, " +
			"COUNT(*) AS total").
		Group("display_status").Scan(&rows).Error; err != nil {
		return s, err
	}
	for _, row := range rows {
		switch row.DisplayStatus {
		case "processing":
			s.Processing = row.Total
		case "needs_retry":
			s.NeedsRetry = row.Total
		case "incomplete":
			s.Incomplete = row.Total
		case "ready":
			s.Ready = row.Total
		}
		s.Total += row.Total
	}
	if f.DisplayStatus != "" {
		var n int64
		if err := r.base(ctx, f).Count(&n).Error; err != nil {
			return s, err
		}
		s.Total = n
	}
	return s, nil
}

// CategoryRow 是问题与目录的关联行，含目录展示字段。
type CategoryRow struct {
	QuestionID uint64 `gorm:"column:question_id"`
	CategoryID uint64 `gorm:"column:category_id"`
	Name       string `gorm:"column:name"`
	Path       string `gorm:"column:path"`
	Level      uint8  `gorm:"column:level"`
	SortOrder  uint8  `gorm:"column:sort_order"`
	Source     string `gorm:"column:source"`
}

// CategoriesFor 批量取问题的目录关联（按 sort_order、目录 id 升序）。
func (r *Repo) CategoriesFor(ctx context.Context, userID uint64, questionIDs []uint64) ([]CategoryRow, error) {
	if len(questionIDs) == 0 {
		return nil, nil
	}
	var rows []CategoryRow
	err := r.db.WithContext(ctx).Table("question_categories AS qc").
		Joins("JOIN categories AS c ON c.id = qc.category_id").
		Select("qc.question_id, qc.category_id, c.name, c.path, c.level, qc.sort_order, qc.source").
		Where("qc.user_id = ? AND qc.question_id IN ?", userID, questionIDs).
		Order("qc.question_id ASC, qc.sort_order ASC, c.id ASC").
		Scan(&rows).Error
	return rows, err
}

// PlatformRow 是问题片段涉及的平台。
type PlatformRow struct {
	QuestionID uint64 `gorm:"column:question_id"`
	PlatformID uint16 `gorm:"column:platform_id"`
	Code       string `gorm:"column:code"`
}

// PlatformsFor 批量按片段所属会话推导平台（R-17，片段表不存平台列）。
func (r *Repo) PlatformsFor(ctx context.Context, questionIDs []uint64) ([]PlatformRow, error) {
	if len(questionIDs) == 0 {
		return nil, nil
	}
	var rows []PlatformRow
	err := r.db.WithContext(ctx).Table("question_occurrences AS o").
		Joins("JOIN conversations AS c ON c.id = o.conversation_id").
		Joins("JOIN platforms AS p ON p.id = c.platform_id").
		Select("DISTINCT o.question_id, p.id AS platform_id, p.code").
		Where("o.question_id IN ?", questionIDs).
		Order("o.question_id ASC, p.id ASC").
		Scan(&rows).Error
	return rows, err
}

// OccurrenceCount 是问题的片段总数与已归并数。
type OccurrenceCount struct {
	Total  int64
	Merged int64
}

type occurrenceCountRow struct {
	QuestionID uint64 `gorm:"column:question_id"`
	Total      int64  `gorm:"column:total"`
	Merged     int64  `gorm:"column:merged"`
}

// OccurrenceCounts 批量统计片段总数与 merged_at 非空数。
// 与 A-09 同源（实时 COUNT），避免冗余列漂移导致列表与详情不一致。
func (r *Repo) OccurrenceCounts(ctx context.Context, questionIDs []uint64) (map[uint64]OccurrenceCount, error) {
	out := map[uint64]OccurrenceCount{}
	if len(questionIDs) == 0 {
		return out, nil
	}
	var rows []occurrenceCountRow
	err := r.db.WithContext(ctx).Table("question_occurrences").
		Select("question_id, COUNT(*) AS total, COALESCE(SUM(merged_at IS NOT NULL), 0) AS merged").
		Where("question_id IN ?", questionIDs).
		Group("question_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.QuestionID] = OccurrenceCount{Total: row.Total, Merged: row.Merged}
	}
	return out, nil
}

// ConversationTitleRow 是问题首个片段所属会话的标题。
type ConversationTitleRow struct {
	QuestionID uint64 `gorm:"column:question_id"`
	Title      string `gorm:"column:title"`
}

// FirstConversationTitles 取每个问题首个片段（start_seq_no 最小）的会话标题，
// 供 processing 时按 PRD 6.3 用会话标题占位。
func (r *Repo) FirstConversationTitles(ctx context.Context, questionIDs []uint64) (map[uint64]string, error) {
	out := map[uint64]string{}
	if len(questionIDs) == 0 {
		return out, nil
	}
	var rows []ConversationTitleRow
	err := r.db.WithContext(ctx).Table("question_occurrences AS o").
		Joins("JOIN conversations AS c ON c.id = o.conversation_id").
		Select("o.question_id, c.title").
		Where("o.question_id IN ?", questionIDs).
		Order("o.question_id ASC, o.start_seq_no ASC, o.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if _, ok := out[row.QuestionID]; !ok {
			out[row.QuestionID] = row.Title
		}
	}
	return out, nil
}

// DisplayStatus 按 docs/03 2.12 计算对外状态。
func DisplayStatus(status model.QuestionStatus, hasIncomplete bool) string {
	switch status {
	case model.QuestionProcessing:
		return "processing"
	case model.QuestionNeedsRetry:
		return "needs_retry"
	}
	if hasIncomplete {
		return "incomplete"
	}
	return "ready"
}
