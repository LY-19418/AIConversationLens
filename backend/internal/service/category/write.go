package category

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	catrepo "github.com/ai-conversation-lens/backend/internal/repository/category"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
)

// 目录命名与排序的冻结边界（docs/03 2.4.7 / A-14 / A-15）。
const (
	CategoryNameMinRunes = 2
	CategoryNameMaxRunes = 12
	MaxSortOrder         = 2147483646
)

// Create 实现 A-14：新建目录，source=manual，追加到同级末尾。
func (s *Service) Create(ctx context.Context, userID uint64, in dto.CategoryCreateRequest) (*dto.CategoryNode, error) {
	name, err := normalizeCategoryName(in.Name)
	if err != nil {
		return nil, err
	}
	nameNorm := strings.ToLower(name)

	parentID := uint64(0)
	if in.ParentID != nil {
		parentID = *in.ParentID
	}

	var created model.Category
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := catrepo.New(tx)

		level := 1
		prefix := "/"
		if parentID != 0 {
			parent, err := repo.GetByID(ctx, userID, parentID)
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return apperr.NewDetail(apperr.CodeNotFound, "parent_id", "父目录不存在")
				}
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			level = int(parent.Level) + 1
			if level > MaxLevel {
				return apperr.NewDetail(apperr.CodeCategoryDepth, "parent_id", "目录最多 3 层")
			}
			prefix = parent.Path
		}

		dup, err := repo.ExistsName(ctx, userID, parentID, nameNorm, 0)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if dup {
			return apperr.New(apperr.CodeDuplicateCategory)
		}
		taken, err := repo.SystemNameTaken(ctx, userID, nameNorm, 0)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if taken {
			return apperr.New(apperr.CodeDuplicateCategory)
		}

		maxSort, err := repo.MaxSortOrder(ctx, userID, parentID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		sortOrder := maxSort + 1
		if sortOrder > MaxSortOrder {
			sortOrder = MaxSortOrder
		}

		now := time.Now().UTC()
		created = model.Category{
			UserID: userID, ParentID: parentID, Name: name, NameNorm: nameNorm,
			Path: "/", Level: uint8(level), SortOrder: sortOrder,
			IsSystem: false, Source: "manual", CreatedAt: now, UpdatedAt: now,
		}
		if err := repo.Create(ctx, &created); err != nil {
			if catrepo.IsDuplicateKey(err) {
				return apperr.New(apperr.CodeDuplicateCategory)
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		path := fmt.Sprintf("%s%d/", prefix, created.ID)
		if err := repo.UpdateFieldsForUser(ctx, userID, created.ID, map[string]any{"path": path}); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		created.Path = path
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &dto.CategoryNode{
		ID: created.ID, Name: created.Name, ParentID: created.ParentID, Level: created.Level,
		Path: created.Path, SortOrder: created.SortOrder, IsSystem: false, Source: created.Source,
		QuestionCount: 0, QuestionCountWithChildren: 0, Children: []dto.CategoryNode{},
	}, nil
}

// Update 实现 A-15：改名、移动子树、调整排序。
func (s *Service) Update(ctx context.Context, userID, id uint64, in dto.CategoryUpdateRequest) (*dto.CategoryNode, error) {
	var newName string
	if in.Name != nil {
		validated, err := normalizeCategoryName(*in.Name)
		if err != nil {
			return nil, err
		}
		newName = validated
	}
	if in.SortOrder != nil && (*in.SortOrder < 0 || *in.SortOrder > MaxSortOrder) {
		return nil, apperr.NewDetail(apperr.CodeInvalidParam, "sort_order", "排序值需在 0~2147483646")
	}

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := catrepo.New(tx)
		cat, err := repo.LockByID(ctx, userID, id)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeNotFound).WithMessage("目录不存在")
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		if cat.IsSystem {
			if in.ParentID != nil && *in.ParentID != cat.ParentID {
				return apperr.New(apperr.CodeSystemCategory).WithMessage("系统目录只能改名，不能移动")
			}
			if in.SortOrder != nil && *in.SortOrder != cat.SortOrder {
				return apperr.New(apperr.CodeSystemCategory).WithMessage("系统目录只能改名，不能调整排序")
			}
		}

		now := time.Now().UTC()
		fields := map[string]any{"updated_at": now}

		targetParentID := cat.ParentID
		if in.ParentID != nil {
			targetParentID = *in.ParentID
		}

		if in.Name != nil {
			nameNorm := strings.ToLower(newName)
			dup, err := repo.ExistsName(ctx, userID, targetParentID, nameNorm, cat.ID)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if dup {
				return apperr.New(apperr.CodeDuplicateCategory)
			}
			if !cat.IsSystem {
				taken, err := repo.SystemNameTaken(ctx, userID, nameNorm, cat.ID)
				if err != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
				if taken {
					return apperr.New(apperr.CodeDuplicateCategory)
				}
			}
			fields["name"] = newName
			fields["name_norm"] = nameNorm
		}

		if in.SortOrder != nil && !cat.IsSystem {
			fields["sort_order"] = *in.SortOrder
		}

		if in.ParentID != nil && *in.ParentID != cat.ParentID {
			newLevel := 1
			newPrefixRoot := "/"
			if *in.ParentID != 0 {
				parent, err := repo.GetByID(ctx, userID, *in.ParentID)
				if err != nil {
					if errors.Is(err, gorm.ErrRecordNotFound) {
						return apperr.NewDetail(apperr.CodeNotFound, "parent_id", "父目录不存在")
					}
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
				if parent.ID == cat.ID || strings.HasPrefix(parent.Path, cat.Path) {
					return apperr.NewDetail(apperr.CodeCategoryDepth, "parent_id", "不能移动到自身或子目录下")
				}
				newLevel = int(parent.Level) + 1
				newPrefixRoot = parent.Path
			}

			subtree, err := repo.LockSubtree(ctx, userID, cat.Path)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			maxLevel := cat.Level
			for _, row := range subtree {
				if row.Level > maxLevel {
					maxLevel = row.Level
				}
			}
			if newLevel+int(maxLevel-cat.Level) > MaxLevel {
				return apperr.NewDetail(apperr.CodeCategoryDepth, "parent_id", "移动后目录将超过 3 层")
			}

			newPrefix := fmt.Sprintf("%s%d/", newPrefixRoot, cat.ID)
			if err := repo.MoveSubtree(ctx, userID, cat.Path, newPrefix, newLevel-int(cat.Level)); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			fields["parent_id"] = *in.ParentID
			fields["path"] = newPrefix
			fields["level"] = newLevel
		}

		if err := repo.UpdateFieldsForUser(ctx, userID, cat.ID, fields); err != nil {
			if catrepo.IsDuplicateKey(err) {
				return apperr.New(apperr.CodeDuplicateCategory)
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Node(ctx, userID, id)
}

// Delete 实现 A-16：级联删除子树，问题零删除，无目录者归「未分类」。
func (s *Service) Delete(ctx context.Context, userID, id uint64) (*dto.CategoryDeleteData, error) {
	out := &dto.CategoryDeleteData{}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := catrepo.New(tx)
		cat, err := repo.LockByID(ctx, userID, id)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeNotFound).WithMessage("目录不存在")
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if cat.IsSystem {
			return apperr.New(apperr.CodeSystemCategory).WithMessage("系统目录「未分类」不能删除")
		}

		subtree, err := repo.LockSubtree(ctx, userID, cat.Path)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		categoryIDs := make([]uint64, 0, len(subtree))
		for _, row := range subtree {
			categoryIDs = append(categoryIDs, row.ID)
		}
		if len(categoryIDs) == 0 {
			return apperr.New(apperr.CodeNotFound).WithMessage("目录不存在")
		}

		questionIDs, err := repo.QuestionIDsByCategories(ctx, userID, categoryIDs)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		// 锁住受影响问题，与 A-10/A-11 串行，避免主目录被并发覆盖。
		if _, err := qrepo.New(tx).LockByIDs(ctx, userID, questionIDs); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		if _, err := repo.DeleteLinksByCategories(ctx, userID, categoryIDs); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		deleted, err := repo.DeleteSubtree(ctx, userID, cat.Path)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		moved := int64(0)
		if len(questionIDs) > 0 {
			remaining, err := repo.LinksByQuestions(ctx, questionIDs)
			if err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			grouped := make(map[uint64][]catrepo.QuestionLink, len(questionIDs))
			for _, link := range remaining {
				grouped[link.QuestionID] = append(grouped[link.QuestionID], link)
			}

			var uncat *model.Category
			now := time.Now().UTC()
			qRepoTx := qrepo.New(tx)
			for _, questionID := range questionIDs {
				links := grouped[questionID]
				var primary uint64
				if len(links) == 0 {
					if uncat == nil {
						uncat, err = repo.Uncategorized(ctx, userID)
						if err != nil {
							if errors.Is(err, gorm.ErrRecordNotFound) {
								return apperr.New(apperr.CodeInternal).WithMessage("系统目录「未分类」缺失")
							}
							return apperr.New(apperr.CodeDatabase).WithCause(err)
						}
					}
					link := &model.QuestionCategory{
						QuestionID: questionID, CategoryID: uncat.ID, UserID: userID,
						Source: model.CategoryAuto, SortOrder: 1, CreatedAt: now,
					}
					if err := repo.AddToQuestion(ctx, link); err != nil {
						return apperr.New(apperr.CodeDatabase).WithCause(err)
					}
					primary = uncat.ID
					moved++
				} else {
					// 已按 sort_order、category_id 升序返回，首条即新主目录。
					primary = links[0].CategoryID
				}
				if err := qRepoTx.UpdateFields(ctx, questionID, map[string]any{
					"primary_category_id": primary,
					"updated_at":          now,
				}); err != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
			}
		}

		if err := repo.RecountQuestionCounts(ctx, userID); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		out.DeletedCategories = deleted
		out.AffectedQuestions = int64(len(questionIDs))
		out.MovedToUncategorized = moved
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// normalizeCategoryName 执行 A-14/A-15 的命名规则：trim 后 2~12 rune，无标点、无斜杠。
func normalizeCategoryName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(name)
	if n < CategoryNameMinRunes || n > CategoryNameMaxRunes {
		return "", apperr.NewDetail(apperr.CodeInvalidParam, "name", "目录名需为 2~12 个字符")
	}
	for _, r := range name {
		if r == '/' || unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsControl(r) {
			return "", apperr.NewDetail(apperr.CodeInvalidParam, "name", "目录名不能包含标点或斜杠")
		}
	}
	return name, nil
}
