// Package category 提供目录表的基础数据访问。
package category

import (
	"context"
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/ai-conversation-lens/backend/internal/model"
)

// Repo 是目录仓库。
type Repo struct{ db *gorm.DB }

// New 构造仓库。
func New(db *gorm.DB) *Repo { return &Repo{db: db} }

// WithDB 返回绑定到事务的副本。
func (r *Repo) WithDB(db *gorm.DB) *Repo { return &Repo{db: db} }

// ListByUser 返回用户的全部目录（按层级与排序值）。
func (r *Repo) ListByUser(ctx context.Context, userID uint64) ([]model.Category, error) {
	var rows []model.Category
	err := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("level ASC, sort_order ASC, id ASC").Find(&rows).Error
	return rows, err
}

// GetByID 按用户与 id 查目录。
func (r *Repo) GetByID(ctx context.Context, userID, id uint64) (*model.Category, error) {
	var c model.Category
	if err := r.db.WithContext(ctx).Where("user_id = ? AND id = ?", userID, id).Take(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// ListByIDs 批量取用户的目录（用于 A-10 的 category_ids 校验）。
func (r *Repo) ListByIDs(ctx context.Context, userID uint64, ids []uint64) ([]model.Category, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []model.Category
	err := r.db.WithContext(ctx).Where("user_id = ? AND id IN ?", userID, ids).Find(&rows).Error
	return rows, err
}

// Uncategorized 返回用户的「未分类」系统目录。
func (r *Repo) Uncategorized(ctx context.Context, userID uint64) (*model.Category, error) {
	var c model.Category
	err := r.db.WithContext(ctx).Where("user_id = ? AND is_system = 1", userID).Take(&c).Error
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// Create 插入目录。
func (r *Repo) Create(ctx context.Context, c *model.Category) error {
	return r.db.WithContext(ctx).Omit("sys_key").Create(c).Error
}

// AddToQuestion 写一条问题与目录的关联（question_categories）。
func (r *Repo) AddToQuestion(ctx context.Context, qc *model.QuestionCategory) error {
	return r.db.WithContext(ctx).Create(qc).Error
}

// IncrementQuestionCount 调整目录的直接关联计数（不含子目录）。
func (r *Repo) IncrementQuestionCount(ctx context.Context, categoryID uint64, delta int) error {
	if delta == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.Category{}).
		Where("id = ?", categoryID).
		Update("question_count", gorm.Expr("question_count + ?", delta)).Error
}

// UpdateFields 更新指定列。
func (r *Repo) UpdateFields(ctx context.Context, id uint64, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.Category{}).Where("id = ?", id).Updates(fields).Error
}

// Delete 硬删除目录行（关联清理由 service 负责）。
func (r *Repo) Delete(ctx context.Context, userID, id uint64) error {
	return r.db.WithContext(ctx).Where("user_id = ? AND id = ?", userID, id).Delete(&model.Category{}).Error
}

// LinkRow 是一条问题与目录的关联，用于目录计数（直接数与含子目录去重数）。
type LinkRow struct {
	CategoryID uint64 `gorm:"column:category_id"`
	QuestionID uint64 `gorm:"column:question_id"`
}

// Links 返回用户的全部问题-目录关联对；A-13 的计数全部由此实时推导。
func (r *Repo) Links(ctx context.Context, userID uint64) ([]LinkRow, error) {
	var rows []LinkRow
	err := r.db.WithContext(ctx).Table("question_categories").
		Select("category_id, question_id").
		Where("user_id = ?", userID).Scan(&rows).Error
	return rows, err
}

// ErrDuplicate 表示违反 uk_cat_name（同级重名）。
var ErrDuplicate = errors.New("category: duplicate name")

// LockByID 用 SELECT ... FOR UPDATE 锁定目录行，供 A-15/A-16 串行化。
func (r *Repo) LockByID(ctx context.Context, userID, id uint64) (*model.Category, error) {
	var c model.Category
	if err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND id = ?", userID, id).Take(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// LockSubtree 锁定某目录的整棵子树（含自身），按层级升序锁，降低死锁概率。
func (r *Repo) LockSubtree(ctx context.Context, userID uint64, pathPrefix string) ([]model.Category, error) {
	var rows []model.Category
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND path LIKE CONCAT(?, '%')", userID, pathPrefix).
		Order("level ASC, id ASC").Find(&rows).Error
	return rows, err
}

// MaxSortOrder 返回同一父目录下的最大排序值（系统目录不参与追加计数）。
func (r *Repo) MaxSortOrder(ctx context.Context, userID, parentID uint64) (int, error) {
	var value *int
	err := r.db.WithContext(ctx).Model(&model.Category{}).
		Where("user_id = ? AND parent_id = ? AND is_system = 0", userID, parentID).
		Select("MAX(sort_order)").Scan(&value).Error
	if err != nil {
		return 0, err
	}
	if value == nil {
		return 0, nil
	}
	return *value, nil
}

// ExistsName 报告同级是否已有同名目录；excludeID 用于改名时排除自身。
func (r *Repo) ExistsName(ctx context.Context, userID, parentID uint64, nameNorm string, excludeID uint64) (bool, error) {
	var n int64
	q := r.db.WithContext(ctx).Model(&model.Category{}).
		Where("user_id = ? AND parent_id = ? AND name_norm = ?", userID, parentID, nameNorm)
	if excludeID != 0 {
		q = q.Where("id <> ?", excludeID)
	}
	if err := q.Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// SystemNameTaken 报告 name_norm 是否与系统目录重名（系统目录名全局保留）。
func (r *Repo) SystemNameTaken(ctx context.Context, userID uint64, nameNorm string, excludeID uint64) (bool, error) {
	var n int64
	q := r.db.WithContext(ctx).Model(&model.Category{}).
		Where("user_id = ? AND is_system = 1 AND name_norm = ?", userID, nameNorm)
	if excludeID != 0 {
		q = q.Where("id <> ?", excludeID)
	}
	if err := q.Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// MoveSubtree 重算子树的 path 前缀与 level 偏移（A-15 移动目录）。
func (r *Repo) MoveSubtree(ctx context.Context, userID uint64, oldPrefix, newPrefix string, levelDelta int) error {
	return r.db.WithContext(ctx).Exec(`
		UPDATE categories
		SET path = CONCAT(?, SUBSTRING(path, CHAR_LENGTH(?) + 1)),
		    level = CAST(level AS SIGNED) + ?,
		    updated_at = UTC_TIMESTAMP(3)
		WHERE user_id = ? AND path LIKE CONCAT(?, '%')`,
		newPrefix, oldPrefix, levelDelta, userID, oldPrefix).Error
}

// UpdateFieldsForUser 按用户与 id 更新指定列。
func (r *Repo) UpdateFieldsForUser(ctx context.Context, userID, id uint64, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.Category{}).
		Where("user_id = ? AND id = ?", userID, id).Updates(fields).Error
}

// DeleteSubtree 按 path 前缀删除整棵子树（含自身）。
func (r *Repo) DeleteSubtree(ctx context.Context, userID uint64, pathPrefix string) (int64, error) {
	res := r.db.WithContext(ctx).
		Where("user_id = ? AND path LIKE CONCAT(?, '%')", userID, pathPrefix).
		Delete(&model.Category{})
	return res.RowsAffected, res.Error
}

// QuestionLink 是问题与目录的关联（含排序值），用于重算主目录。
type QuestionLink struct {
	QuestionID uint64 `gorm:"column:question_id"`
	CategoryID uint64 `gorm:"column:category_id"`
	SortOrder  uint8  `gorm:"column:sort_order"`
}

// LinksByQuestions 返回指定问题的全部目录关联，按 sort_order、category_id 升序。
func (r *Repo) LinksByQuestions(ctx context.Context, questionIDs []uint64) ([]QuestionLink, error) {
	if len(questionIDs) == 0 {
		return nil, nil
	}
	var rows []QuestionLink
	err := r.db.WithContext(ctx).Table("question_categories").
		Select("question_id, category_id, sort_order").
		Where("question_id IN ?", questionIDs).
		Order("question_id ASC, sort_order ASC, category_id ASC").Scan(&rows).Error
	return rows, err
}

// QuestionIDsByCategories 返回与给定目录关联的去重问题 id。
func (r *Repo) QuestionIDsByCategories(ctx context.Context, userID uint64, categoryIDs []uint64) ([]uint64, error) {
	if len(categoryIDs) == 0 {
		return nil, nil
	}
	var ids []uint64
	err := r.db.WithContext(ctx).Table("question_categories").
		Where("user_id = ? AND category_id IN ?", userID, categoryIDs).
		Distinct("question_id").Order("question_id ASC").Scan(&ids).Error
	return ids, err
}

// DeleteLinksByCategories 删除与给定目录的关联（A-16 步骤 4）。
func (r *Repo) DeleteLinksByCategories(ctx context.Context, userID uint64, categoryIDs []uint64) (int64, error) {
	if len(categoryIDs) == 0 {
		return 0, nil
	}
	res := r.db.WithContext(ctx).
		Where("user_id = ? AND category_id IN ?", userID, categoryIDs).
		Delete(&model.QuestionCategory{})
	return res.RowsAffected, res.Error
}

// DeleteLinksByQuestions 删除指定问题的全部目录关联（A-11/A-12）。
func (r *Repo) DeleteLinksByQuestions(ctx context.Context, questionIDs []uint64) (int64, error) {
	if len(questionIDs) == 0 {
		return 0, nil
	}
	res := r.db.WithContext(ctx).
		Where("question_id IN ?", questionIDs).
		Delete(&model.QuestionCategory{})
	return res.RowsAffected, res.Error
}

// RecountQuestionCounts 按 question_categories 重算用户全部目录的直接计数。
// 冗余列只作缓存，A-13 仍以关联表为准，这里保证两处不漂移。
func (r *Repo) RecountQuestionCounts(ctx context.Context, userID uint64) error {
	return r.db.WithContext(ctx).Exec(`
		UPDATE categories
		SET question_count = (
			SELECT COUNT(DISTINCT qc.question_id)
			FROM question_categories qc
			WHERE qc.category_id = categories.id
		)
		WHERE user_id = ?`, userID).Error
}

// IsDuplicateKey 判断底层错误是否为 MySQL 1062（唯一键冲突）。
func IsDuplicateKey(err error) bool {
	if err == nil {
		return false
	}
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number == 1062
	}
	return strings.Contains(err.Error(), "Error 1062")
}
