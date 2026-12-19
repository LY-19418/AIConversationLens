// Package question 实现 A-08 问题列表与 A-09 问题详情的只读用例。
package question

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/api/dto"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	"github.com/ai-conversation-lens/backend/internal/pkg/pagination"
	catrepo "github.com/ai-conversation-lens/backend/internal/repository/category"
	jobrepo "github.com/ai-conversation-lens/backend/internal/repository/job"
	occrepo "github.com/ai-conversation-lens/backend/internal/repository/occurrence"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
)

// OccurrenceLimit 是 A-09 单次返回的讨论记录上限（M1 不做片段分页）。
const OccurrenceLimit = 20

// ListQuery 是 A-08 的已校验查询参数。
type ListQuery struct {
	CategoryID      uint64
	IncludeChildren bool
	Uncategorized   bool
	Query           string
	DisplayStatus   string
	ConversationID  *uint64
	Sort            string
	Cursor          string
	PageSize        int
}

// Service 是问题只读服务。
type Service struct {
	db   *gorm.DB
	q    *qrepo.Repo
	occ  *occrepo.Repo
	cats *catrepo.Repo
	jobs *jobrepo.Repo
}

// NewService 用数据库句柄构造服务。
func NewService(db *gorm.DB) *Service {
	return &Service{
		db:   db,
		q:    qrepo.New(db),
		occ:  occrepo.New(db),
		cats: catrepo.New(db),
		jobs: jobrepo.New(db),
	}
}

// List 返回问题列表、状态分布与下一页游标。
func (s *Service) List(ctx context.Context, userID uint64, q ListQuery) ([]dto.QuestionListItem, dto.QuestionSummary, *string, bool, error) {
	items := []dto.QuestionListItem{}
	var summary dto.QuestionSummary

	filter := qrepo.Filter{
		UserID:         userID,
		Uncategorized:  q.Uncategorized,
		Query:          q.Query,
		DisplayStatus:  q.DisplayStatus,
		ConversationID: q.ConversationID,
		PageSize:       q.PageSize,
		Sort:           q.Sort,
	}
	if q.CategoryID != 0 {
		cat, err := s.cats.GetByID(ctx, userID, q.CategoryID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, summary, nil, false,
					apperr.NewDetail(apperr.CodeNotFound, "category_id", "目录不存在").WithMessage("目录不存在")
			}
			return nil, summary, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		filter.CategoryID = cat.ID
		if q.IncludeChildren {
			filter.CategoryPath = cat.Path
		}
	}
	if q.Cursor != "" {
		cur, err := pagination.Decode(q.Cursor)
		if err != nil {
			return nil, summary, nil, false, apperr.New(apperr.CodeBadPagination)
		}
		at := cur.Time()
		filter.CursorTime = &at
		filter.CursorID = cur.ID
	}

	rows, err := s.q.List(ctx, filter)
	if err != nil {
		return nil, summary, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	hasMore := len(rows) > q.PageSize
	if hasMore {
		rows = rows[:q.PageSize]
	}

	var next *string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		c := pagination.Encode(sortTime(&last, q.Sort), int64(last.ID))
		next = &c
	}

	st, err := s.q.Stats(ctx, filter)
	if err != nil {
		return nil, summary, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	summary = dto.QuestionSummary{
		Total:      st.Total,
		Processing: st.Processing,
		Ready:      st.Ready,
		NeedsRetry: st.NeedsRetry,
		Incomplete: st.Incomplete,
	}

	ids := make([]uint64, 0, len(rows))
	for i := range rows {
		ids = append(ids, rows[i].ID)
	}
	catRows, err := s.q.CategoriesFor(ctx, userID, ids)
	if err != nil {
		return nil, summary, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	platformRows, err := s.q.PlatformsFor(ctx, ids)
	if err != nil {
		return nil, summary, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	counts, err := s.q.OccurrenceCounts(ctx, ids)
	if err != nil {
		return nil, summary, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	titles, err := s.q.FirstConversationTitles(ctx, ids)
	if err != nil {
		return nil, summary, nil, false, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	catsByQuestion := groupCategories(catRows)
	platformsByQuestion := groupPlatforms(platformRows)

	for i := range rows {
		row := rows[i]
		status := qrepo.DisplayStatus(row.Status, row.HasIncompleteOccurrence)
		title := row.Title
		if status == "processing" {
			// PRD 6.3：处理中列表项显示会话标题占位。
			if convTitle := strings.TrimSpace(titles[row.ID]); convTitle != "" {
				title = convTitle
			}
		}

		item := dto.QuestionListItem{
			ID:                    row.ID,
			Title:                 title,
			Summary:               row.Summary,
			DisplayStatus:         status,
			CategoryIDs:           []uint64{},
			Keywords:              splitKeywords(row.Keywords),
			OccurrenceCount:       int(counts[row.ID].Total),
			MergedOccurrenceCount: int(counts[row.ID].Merged),
			SourcePlatforms:       platformsByQuestion[row.ID],
			LastDiscussedAt:       row.LastDiscussedAt,
			TitleIsManual:         row.TitleSource == model.SourceManual,
			CategoryIsManual:      row.CategorySource == model.CategoryManual,
			CreatedAt:             row.CreatedAt,
		}
		cats := catsByQuestion[row.ID]
		for _, c := range cats {
			item.CategoryIDs = append(item.CategoryIDs, c.CategoryID)
		}
		item.PrimaryCategory = primaryCategory(row.PrimaryCategoryID, cats)
		items = append(items, item)
	}
	return items, summary, next, hasMore, nil
}

// Detail 返回 A-09 的问题主体与讨论记录。
func (s *Service) Detail(ctx context.Context, userID, id uint64) (*dto.QuestionDetail, error) {
	row, err := s.q.GetByID(ctx, userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperr.New(apperr.CodeNotFound).WithMessage("问题不存在或已被删除")
		}
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	catRows, err := s.q.CategoriesFor(ctx, userID, []uint64{row.ID})
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	counts, err := s.occ.CountWithMerged(ctx, row.ID)
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	occurrences, err := s.occ.ListDetail(ctx, row.ID, OccurrenceLimit+1)
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	hasMore := len(occurrences) > OccurrenceLimit
	if hasMore {
		occurrences = occurrences[:OccurrenceLimit]
	}

	out := &dto.QuestionDetail{
		ID:                    row.ID,
		Title:                 row.Title,
		TitleSource:           string(row.TitleSource),
		Summary:               row.Summary,
		Keywords:              splitKeywords(row.Keywords),
		DisplayStatus:         qrepo.DisplayStatus(row.Status, row.HasIncompleteOccurrence),
		Categories:            []dto.QuestionCategoryItem{},
		OccurrenceCount:       int(counts.Total),
		MergedOccurrenceCount: int(counts.Merged),
		FirstDiscussedAt:      row.FirstDiscussedAt,
		LastDiscussedAt:       row.LastDiscussedAt,
		Occurrences:           []dto.QuestionOccurrenceItem{},
		OccurrencesHasMore:    hasMore,
		CreatedAt:             row.CreatedAt,
		UpdatedAt:             row.UpdatedAt,
	}
	for _, c := range catRows {
		out.Categories = append(out.Categories, dto.QuestionCategoryItem{
			ID:        c.CategoryID,
			Name:      c.Name,
			Path:      c.Path,
			Level:     c.Level,
			IsPrimary: row.PrimaryCategoryID != nil && *row.PrimaryCategoryID == c.CategoryID,
			Source:    c.Source,
		})
	}

	for _, o := range occurrences {
		preview := ""
		if o.AnswerPreview != nil {
			preview = *o.AnswerPreview
		}
		title := o.ConversationTitle
		if strings.TrimSpace(title) == "" {
			title = "未命名会话"
		}
		out.Occurrences = append(out.Occurrences, dto.QuestionOccurrenceItem{
			ID:                     o.ID,
			ConversationID:         o.ConversationID,
			ConversationTitle:      title,
			ConversationURL:        o.ConversationURL,
			Platform:               o.Platform,
			StartSeqNo:             o.StartSeqNo,
			EndSeqNo:               o.EndSeqNo,
			QuestionContent:        o.QuestionContent,
			AnswerPreview:          preview,
			AnswerPreviewCharCount: int(o.AnswerPreviewCharCount),
			AnswerPreviewTruncated: o.AnswerPreviewTruncated,
			AnswerStatus:           o.AnswerStatus,
			ContentChangedAt:       o.ContentChangedAt,
			MergedAt:               o.MergedAt,
			MergeScore:             o.MergeScore,
			CanDetach:              o.MergedAt != nil && counts.Total > 1,
			DiscussedAt:            o.DiscussedAt,
		})
	}
	return out, nil
}

// sortTime 返回游标使用的排序时间，与 repo 的 sortExpr 保持一致。
func sortTime(q *model.Question, sort string) time.Time {
	if sort == qrepo.SortCreatedAt {
		return q.CreatedAt.UTC()
	}
	if q.LastDiscussedAt != nil {
		return q.LastDiscussedAt.UTC()
	}
	return q.CreatedAt.UTC()
}

// splitKeywords 把空格分隔的关键词还原为数组，空值返回空数组。
func splitKeywords(raw string) []string {
	out := []string{}
	for _, field := range strings.FieldsFunc(raw, unicode.IsSpace) {
		if field != "" {
			out = append(out, field)
		}
	}
	return out
}

func groupCategories(rows []qrepo.CategoryRow) map[uint64][]qrepo.CategoryRow {
	out := map[uint64][]qrepo.CategoryRow{}
	for _, row := range rows {
		out[row.QuestionID] = append(out[row.QuestionID], row)
	}
	return out
}

func groupPlatforms(rows []qrepo.PlatformRow) map[uint64][]string {
	out := map[uint64][]string{}
	for _, row := range rows {
		out[row.QuestionID] = append(out[row.QuestionID], row.Code)
	}
	return out
}

// primaryCategory 取 sort_order 最小（1 为主）的目录；与 primary_category_id 对齐。
func primaryCategory(primaryID *uint64, cats []qrepo.CategoryRow) *dto.PrimaryCategory {
	if len(cats) == 0 {
		return nil
	}
	chosen := cats[0]
	if primaryID != nil {
		for _, c := range cats {
			if c.CategoryID == *primaryID {
				chosen = c
				break
			}
		}
	}
	return &dto.PrimaryCategory{ID: chosen.CategoryID, Name: chosen.Name, Path: chosen.Path}
}
