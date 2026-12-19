// Package job 实现问题拆分任务队列与落库流水线（docs/12 B2-01）。
package job

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/prompt"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	catrepo "github.com/ai-conversation-lens/backend/internal/repository/category"
	convrepo "github.com/ai-conversation-lens/backend/internal/repository/conversation"
	jobrepo "github.com/ai-conversation-lens/backend/internal/repository/job"
	msgrepo "github.com/ai-conversation-lens/backend/internal/repository/message"
	occrepo "github.com/ai-conversation-lens/backend/internal/repository/occurrence"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
)

// 拆分与 enrich 的预算（docs/03 5.7）。
const (
	SplitTimeout       = 60 * time.Second
	EnrichTimeout      = 60 * time.Second
	WindowMaxMessages  = 40
	WindowMaxRunes     = 12000
	SegmentMaxRunes    = 8000
	MaxCategoriesPerQ  = 2
	MaxNewCategories   = 3
	AnswerPreviewFold  = 600
	CategorizeMaxLevel = 3
)

// Processor 执行单个任务的拆分、enrich 与落库。
// 它不管理租约与状态迁移，由 Worker 负责；落库在单事务内完成。
type Processor struct {
	db       *gorm.DB
	pipeline ai.Pipeline
	conv     *convrepo.Repo
	msg      *msgrepo.Repo
	jobs     *jobrepo.Repo
	q        *qrepo.Repo
	occ      *occrepo.Repo
	cat      *catrepo.Repo
}

// NewProcessor 构造拆分流水线。
func NewProcessor(db *gorm.DB, pipeline ai.Pipeline) *Processor {
	return &Processor{
		db:       db,
		pipeline: pipeline,
		conv:     convrepo.New(db),
		msg:      msgrepo.New(db),
		jobs:     jobrepo.New(db),
		q:        qrepo.New(db),
		occ:      occrepo.New(db),
		cat:      catrepo.New(db),
	}
}

// segmentPlan 是一个片段从模型输出到落库的中间形态。
type segmentPlan struct {
	segment    ai.Segment
	messages   []model.Message
	start      model.Message
	end        model.Message
	answer     *model.Message
	question   string
	answerText string
	firstAt    time.Time
	lastAt     time.Time
	incomplete bool

	title         string
	titleFallback bool
	summary       string
	keywords      string
	categoryIDs   []int64
	status        model.QuestionStatus
	source        model.TitleSource

	// 归并判定与落库结果（service 侧归一）。
	reused      bool
	match       planMatch
	finalAction matchAction
}

// Process 处理一个 running 任务；成功返回终态，失败返回错误由 Worker 决定重试或降级。
func (p *Processor) Process(ctx context.Context, job *model.SplitJob) (jobrepo.Outcome, error) {
	conv, err := p.conv.GetByID(ctx, job.UserID, job.ConversationID)
	if err != nil {
		if convrepo.ErrNotFound(err) {
			return jobrepo.Outcome{Status: model.JobCanceled, ErrorCode: "30008", ErrorMessage: "会话已删除"}, nil
		}
		return jobrepo.Outcome{}, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	// title_refresh 必须走独立路径：绝不调用 Split/Match，绝不建/删片段或写 D-05′ 兜底。
	if job.JobType == model.JobTitleRefresh {
		return p.processTitleRefresh(ctx, job, conv)
	}

	all, err := p.msg.ListRange(ctx, job.ConversationID, int(job.FromSeqNo), int(job.ToSeqNo))
	if err != nil {
		return jobrepo.Outcome{}, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	if len(all) == 0 {
		return skippedOutcome(0), nil
	}

	window, nextFrom := buildWindow(all)
	if !hasUserMessage(window) {
		return skippedOutcome(0), nil
	}

	splitCtx, cancelSplit := context.WithTimeout(ctx, SplitTimeout)
	split, err := p.pipeline.Split(splitCtx, ai.SplitRequest{
		ConversationID:    int64(conv.ID),
		ConversationTitle: conv.Title,
		FromSeqNo:         window[0].SeqNo,
		Messages:          aiMessages(window),
		MaxSegments:       ai.DefaultMaxSegments,
	})
	cancelSplit()
	if err != nil {
		return jobrepo.Outcome{}, err
	}
	if len(split.Segments) == 0 {
		return jobrepo.Outcome{}, apperr.NewDetail(apperr.CodeSplitInvalid, "segments", "模型未返回片段")
	}

	plans, err := buildPlans(window, split.Segments)
	if err != nil {
		return jobrepo.Outcome{}, err
	}

	enrich, enrichErr := p.enrich(ctx, job, conv, plans)
	titlesFailed := 0
	categoriesFailed := 0
	if enrichErr != nil {
		titlesFailed = len(plans)
		categoriesFailed = len(plans)
	}
	applyEnrichment(plans, enrich, enrichErr, conv.Title, split.Degraded, &titlesFailed, &categoriesFailed)

	// Split → Enrich → 候选召回 → ai.Pipeline.Match 全部在落库事务外完成；
	// 判定失败降为 different，不阻断片段落库，也不把 job 置为失败（03 5.9.4）。
	p.prepareMatches(ctx, job, conv, plans)

	stats, err := p.persist(ctx, job, conv, plans, split, nextFrom, hasMore(all, window))
	if err != nil {
		return jobrepo.Outcome{}, err
	}
	stats["segments"] = len(plans)
	stats["titles_failed"] = titlesFailed
	stats["categories_failed"] = categoriesFailed
	stats["normalized"] = split.Normalized
	stats["next_job"] = hasMore(all, window)

	candidatesTotal, sameCount, relatedCount, differentCount, degradedCount, skippedCount := summarizeMatchPlans(plans)
	stats["match_candidates"] = candidatesTotal
	stats["match_same"] = sameCount
	stats["match_related"] = relatedCount
	stats["match_different"] = differentCount
	stats["match_degraded"] = degradedCount
	stats["match_skipped"] = skippedCount
	stats["matcher_version"] = MatcherVersion
	stats["match_prompt_version"] = prompt.MatchVersion

	// 可观测性：split_jobs 只有一组 prompt_version/skill_version，列里保留分段阶段
	// （排查拆分质量最直接；A-17/A-18 契约样例也写 seg-x / skill 版本）。
	// enrich / match 的版本与分阶段 token 放进 stats，不再覆盖分段版本。
	if v := split.Meta.PromptVersion; v != "" {
		stats["split_prompt_version"] = v
	}
	if v := split.Meta.SkillVersion; v != "" {
		stats["split_skill_version"] = v
	}
	tokensIn, tokensOut := split.Meta.TokensIn, split.Meta.TokensOut
	if split.Meta.TokensIn > 0 || split.Meta.TokensOut > 0 {
		stats["split_tokens_in"] = split.Meta.TokensIn
		stats["split_tokens_out"] = split.Meta.TokensOut
	}
	if enrich != nil {
		if v := enrich.Meta.PromptVersion; v != "" {
			stats["enrich_prompt_version"] = v
		}
		if v := enrich.Meta.SkillVersion; v != "" {
			stats["enrich_skill_version"] = v
		}
		stats["enrich_tokens_in"] = enrich.Meta.TokensIn
		stats["enrich_tokens_out"] = enrich.Meta.TokensOut
		tokensIn += enrich.Meta.TokensIn
		tokensOut += enrich.Meta.TokensOut
	}
	stats["tokens_in"] = tokensIn
	stats["tokens_out"] = tokensOut

	status := model.JobSucceeded
	if enrichErr != nil || titlesFailed > 0 || split.Degraded {
		status = model.JobPartial
	}
	out := jobrepo.Outcome{Status: status, Stats: stats}
	// 列优先写分段阶段 meta；enrich 只在分段缺失时补空，绝不把 seg 版本覆盖成 enrich 版本。
	applyMeta(&out, split.Meta)
	if enrich != nil {
		fillMeta(&out, enrich.Meta)
	}
	if split.Degraded {
		out.ErrorCode = "40004"
		out.ErrorMessage = "模型降级为整会话单片段"
	}
	return out, nil
}

// enrich 调用标题/摘要/分类，失败不阻断落库（titles 走兜底）。
func (p *Processor) enrich(ctx context.Context, job *model.SplitJob, conv *model.Conversation, plans []*segmentPlan) (*ai.PipelineResult, error) {
	tree, err := p.cat.ListByUser(ctx, job.UserID)
	if err != nil {
		return nil, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	nodes := make([]ai.CategoryNode, 0, len(tree))
	for _, c := range tree {
		nodes = append(nodes, ai.CategoryNode{
			ID: int64(c.ID), ParentID: int64(c.ParentID), Name: c.Name,
			Level: int(c.Level), Path: c.Path, IsSystem: c.IsSystem,
		})
	}
	views := make([]ai.SegmentView, 0, len(plans))
	for _, plan := range plans {
		views = append(views, ai.SegmentView{
			Segment:      plan.segment,
			QuestionText: truncateRunes(plan.question, SegmentMaxRunes),
			AnswerText:   truncateRunes(plan.answerText, SegmentMaxRunes),
		})
	}

	enrichCtx, cancel := context.WithTimeout(ctx, EnrichTimeout)
	defer cancel()
	result, err := p.pipeline.Enrich(enrichCtx, ai.PipelineRequest{
		UserID:         int64(job.UserID),
		ConversationID: int64(conv.ID),
		Segments:       views,
		CategoryTree:   nodes,
		Budget:         ai.Budget{MaxNewCategories: MaxNewCategories},
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// persist 在单事务内写入 questions、question_occurrences、question_categories，
// 并按判定应用归并（question_merge_logs）或 related 关联（question_relations）。
func (p *Processor) persist(ctx context.Context, job *model.SplitJob, conv *model.Conversation, plans []*segmentPlan, split ai.SplitResult, nextFrom int, more bool) (map[string]any, error) {
	now := time.Now().UTC()
	created := 0
	reused := 0

	err := p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 锁会话，和同步写串行化，避免 split_state 被覆盖。
		if _, err := convrepo.New(tx).GetForUpdate(ctx, conv.ID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeConversationGone)
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		catRepo := catrepo.New(tx)
		categories, err := catRepo.ListByUser(ctx, job.UserID)
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		byID := make(map[uint64]model.Category, len(categories))
		for _, c := range categories {
			byID[c.ID] = c
		}
		uncat, err := catRepo.Uncategorized(ctx, job.UserID)
		if err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			uncat = nil
		}

		occRepo := occrepo.New(tx)
		qRepo := qrepo.New(tx)
		for _, plan := range plans {
			existing, err := occRepo.GetByStartSeq(ctx, conv.ID, plan.segment.StartSeqNo)
			if err == nil {
				reused++
				plan.reused = true
				if existing.EndSeqNo != plan.segment.EndSeqNo {
					if err := extendOccurrence(ctx, tx, occRepo, qRepo, existing, plan, now); err != nil {
						return err
					}
				}
				continue
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}

			catIDs := selectCategories(plan.categoryIDs, byID, uncat)
			question := &model.Question{
				UserID:                  job.UserID,
				Title:                   plan.title,
				TitleNorm:               strings.ToLower(strings.TrimSpace(plan.title)),
				TitleSource:             plan.source,
				Summary:                 stringPtr(plan.summary),
				Keywords:                plan.keywords,
				Status:                  plan.status,
				OccurrenceCount:         1,
				FirstDiscussedAt:        &plan.firstAt,
				LastDiscussedAt:         &plan.lastAt,
				CategorySource:          model.CategoryNone,
				HasIncompleteOccurrence: plan.incomplete,
				CreatedAt:               now,
				UpdatedAt:               now,
			}
			if len(catIDs) > 0 {
				primary := primaryCategory(catIDs, byID)
				question.PrimaryCategoryID = &primary
				question.CategorySource = model.CategoryAuto
			}
			if err := qRepo.Create(ctx, question); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}

			occurrence := buildOccurrence(job, plan, question.ID, now)
			if err := occRepo.Create(ctx, occurrence); err != nil {
				if catrepo.IsDuplicateKey(err) {
					// uk_occ_range 冲突（并发/重跑）：撤销刚建的问题，按复用跳过，
					// 不判定、不写合并日志、不改计数。
					if derr := tx.WithContext(ctx).
						Where("user_id = ? AND id = ?", job.UserID, question.ID).
						Delete(&model.Question{}).Error; derr != nil {
						return apperr.New(apperr.CodeDatabase).WithCause(derr)
					}
					reused++
					plan.reused = true
					continue
				}
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}

			action := plan.match.Action
			if action == actionMerge {
				outcome, err := tryMergePlan(ctx, tx, job, plan, question, occurrence, now)
				if err != nil {
					return err
				}
				switch outcome {
				case mergeDone:
					// 已并入目标：源空壳已删，不创建源问题的目录关联（目录计数不变）。
					plan.finalAction = actionMerge
					created++
					continue
				case mergeAlreadyMerged:
					// 片段已被归并/移出（用户操作优先）：清理空壳后按复用处理，不重复写日志。
					if derr := qRepo.Delete(ctx, job.UserID, question.ID); derr != nil {
						return apperr.New(apperr.CodeDatabase).WithCause(derr)
					}
					reused++
					plan.reused = true
					continue
				case mergeFallbackRelated:
					action = actionRelated
				default: // mergeFallbackDifferent
					action = actionDifferent
				}
			}
			if action == actionRelated {
				ok, err := applyRelated(ctx, tx, job, plan, question, now)
				if err != nil {
					return err
				}
				if !ok {
					action = actionDifferent
					plan.match.Degraded = true
				}
			}
			plan.finalAction = action

			// 保留源问题（different 或 related）：写目录关联并维护目录直接计数。
			for i, catID := range catIDs {
				link := &model.QuestionCategory{
					QuestionID: question.ID, CategoryID: catID, UserID: job.UserID,
					Source: model.CategoryAuto, SortOrder: uint8(i + 1), CreatedAt: now,
				}
				if err := catRepo.AddToQuestion(ctx, link); err != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
				if err := catRepo.IncrementQuestionCount(ctx, catID, 1); err != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
			}
			created++
		}

		if more && nextFrom > 0 && nextFrom <= int(job.ToSeqNo) {
			next := &model.SplitJob{
				UserID: job.UserID, ConversationID: job.ConversationID, JobType: model.JobSplit,
				Status: model.JobQueued, Priority: 5, FromSeqNo: nextFrom, ToSeqNo: int(job.ToSeqNo),
			}
			if _, newJob, err := jobrepo.New(tx).Enqueue(ctx, next); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			} else if newJob {
				if err := tx.Model(&model.Conversation{}).Where("id = ?", conv.ID).
					Update("split_state", model.SplitQueued).Error; err != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"occurrences_created": created,
		"occurrences_reused":  reused,
		"degraded":            split.Degraded,
	}, nil
}

// WriteFallback 在 job 终态失败时写 D-05′ 整会话单片段 + needs_retry（同一事务）。
// 已存在同起点片段时只把问题置 needs_retry，不重复写入（幂等）。
// title_refresh 任务绝不写降级片段（D-01）。
func (p *Processor) WriteFallback(ctx context.Context, job *model.SplitJob) (map[string]any, error) {
	if job.JobType == model.JobTitleRefresh {
		return map[string]any{
			"title_refresh_failed":  1,
			"title_refresh_skipped": 0,
			"segments":              0,
			"degraded":              false,
		}, nil
	}
	now := time.Now().UTC()
	var created int
	var reused int

	err := p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		conv, err := convrepo.New(tx).GetForUpdate(ctx, job.ConversationID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeConversationGone)
			}
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		messages, err := msgrepo.New(tx).ListRange(ctx, conv.ID, int(job.FromSeqNo), int(job.ToSeqNo))
		if err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if len(messages) == 0 {
			return nil
		}
		startIdx := -1
		for i, m := range messages {
			if m.Role == model.RoleUser {
				startIdx = i
				break
			}
		}
		if startIdx < 0 {
			return nil
		}
		start := messages[startIdx]
		end := messages[len(messages)-1]
		var answer *model.Message
		for i := range messages {
			if messages[i].Role == model.RoleAssistant {
				answer = &messages[i]
			}
		}

		occRepo := occrepo.New(tx)
		qRepo := qrepo.New(tx)
		existing, err := occRepo.GetByStartSeq(ctx, conv.ID, start.SeqNo)
		if err == nil {
			reused++
			if err := qRepo.UpdateFields(ctx, existing.QuestionID, map[string]any{
				"status": model.QuestionNeedsRetry, "updated_at": now,
			}); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		title := fallbackTitle("", conv.Title, conv.Title, 0)
		summary := normalizeSummary("", start.Content, "")
		firstAt := messageAt(start)
		lastAt := messageAt(end)
		incomplete := false
		for _, m := range messages {
			if m.Role == model.RoleAssistant && m.IsIncomplete {
				incomplete = true
			}
		}

		var catIDs []uint64
		catRepo := catrepo.New(tx)
		uncat, err := catRepo.Uncategorized(ctx, job.UserID)
		if err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
		} else {
			catIDs = []uint64{uncat.ID}
		}
		question := &model.Question{
			UserID: job.UserID, Title: title, TitleNorm: strings.ToLower(title),
			TitleSource: model.SourceFallback, Summary: stringPtr(summary), Keywords: "",
			Status: model.QuestionNeedsRetry, OccurrenceCount: 1,
			FirstDiscussedAt: &firstAt, LastDiscussedAt: &lastAt,
			CategorySource: model.CategoryNone, HasIncompleteOccurrence: incomplete,
			CreatedAt: now, UpdatedAt: now,
		}
		if len(catIDs) > 0 {
			question.PrimaryCategoryID = &catIDs[0]
			question.CategorySource = model.CategoryAuto
		}
		if err := qRepo.Create(ctx, question); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}

		answerStatus := model.AnswerMissing
		var answerID *uint64
		var preview *string
		previewChars := 0
		previewTruncated := false
		if answer != nil {
			id := answer.ID
			answerID = &id
			text := answer.Content
			preview = &text
			previewChars = utf8.RuneCountInString(text)
			previewTruncated = previewChars > AnswerPreviewFold
			if answer.IsIncomplete {
				answerStatus = model.AnswerIncomplete
			} else {
				answerStatus = model.AnswerComplete
			}
		}
		occurrence := &model.QuestionOccurrence{
			QuestionID: question.ID, ConversationID: conv.ID, UserID: job.UserID,
			StartMessageID: start.ID, EndMessageID: end.ID, AnswerMessageID: answerID,
			StartSeqNo: start.SeqNo, EndSeqNo: end.SeqNo,
			QuestionContent: start.Content, AnswerPreview: preview,
			AnswerPreviewCharCount: uint32(previewChars), AnswerPreviewTruncated: previewTruncated,
			AnswerStatus: answerStatus, ContentHash: hashSegment(messages),
			Source: model.SourceFallback, Confidence: nil,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := occRepo.Create(ctx, occurrence); err != nil {
			return apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		for i, catID := range catIDs {
			link := &model.QuestionCategory{
				QuestionID: question.ID, CategoryID: catID, UserID: job.UserID,
				Source: model.CategoryAuto, SortOrder: uint8(i + 1), CreatedAt: now,
			}
			if err := catRepo.AddToQuestion(ctx, link); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
			if err := catRepo.IncrementQuestionCount(ctx, catID, 1); err != nil {
				return apperr.New(apperr.CodeDatabase).WithCause(err)
			}
		}
		created++
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"segments": created,
		"fallback": created,
		"reused":   reused,
		"degraded": true,
	}, nil
}

// buildWindow 按 ≤40 条、≤12000 rune 切出本次窗口，返回窗口与下一窗口起点 seq（0 表示已覆盖）。
func buildWindow(all []model.Message) ([]model.Message, int) {
	total := 0
	for i, m := range all {
		n := utf8.RuneCountInString(m.Content)
		if i > 0 && (i >= WindowMaxMessages || total+n > WindowMaxRunes) {
			return all[:i], all[i].SeqNo
		}
		total += n
	}
	return all, 0
}

func hasMore(all, window []model.Message) bool {
	return len(window) < len(all)
}

func hasUserMessage(messages []model.Message) bool {
	for _, m := range messages {
		if m.Role == model.RoleUser {
			return true
		}
	}
	return false
}

func aiMessages(messages []model.Message) []ai.Msg {
	out := make([]ai.Msg, 0, len(messages))
	for _, m := range messages {
		role := string(m.Role)
		if role == string(model.RoleSystem) {
			role = ai.RoleAssistant
		}
		content := m.Content
		if utf8.RuneCountInString(content) > SegmentMaxRunes {
			content = truncateRunes(content, SegmentMaxRunes) + "\n[后文截断]"
		}
		out = append(out, ai.Msg{
			SeqNo: m.SeqNo, Role: role, Content: content,
			ContentHash: m.ContentHash, IsIncomplete: m.IsIncomplete,
		})
	}
	return out
}

// buildPlans 把模型片段映射回消息；V8（起点必须是 user）在服务端复核。
func buildPlans(window []model.Message, segments []ai.Segment) ([]*segmentPlan, error) {
	index := make(map[int]int, len(window))
	for i, m := range window {
		index[m.SeqNo] = i
	}
	plans := make([]*segmentPlan, 0, len(segments))
	for _, seg := range segments {
		startIdx, ok := index[seg.StartSeqNo]
		if !ok {
			return nil, apperr.NewDetail(apperr.CodeSplitInvalid, "segments", "片段起点不在窗口内")
		}
		endIdx, ok := index[seg.EndSeqNo]
		if !ok || endIdx < startIdx {
			return nil, apperr.NewDetail(apperr.CodeSplitInvalid, "segments", "片段终点不在窗口内")
		}
		start := window[startIdx]
		if start.Role != model.RoleUser {
			return nil, apperr.NewDetail(apperr.CodeSplitInvalid, "segments", "片段起点不是 user 消息")
		}
		messages := window[startIdx : endIdx+1]
		plan := &segmentPlan{
			segment:  seg,
			messages: messages,
			start:    start,
			end:      window[endIdx],
			question: start.Content,
			firstAt:  messageAt(start),
			lastAt:   messageAt(window[endIdx]),
		}
		answerIdx := -1
		if seg.AnswerSeqNo >= seg.StartSeqNo && seg.AnswerSeqNo <= seg.EndSeqNo {
			if i, ok := index[seg.AnswerSeqNo]; ok && window[i].Role == model.RoleAssistant {
				answerIdx = i
			}
		}
		if answerIdx < 0 {
			for i := endIdx; i >= startIdx; i-- {
				if window[i].Role == model.RoleAssistant {
					answerIdx = i
					break
				}
			}
		}
		if answerIdx >= 0 {
			answer := window[answerIdx]
			plan.answer = &answer
			plan.answerText = answer.Content
		}
		for _, m := range messages {
			if m.Role == model.RoleAssistant && m.IsIncomplete {
				plan.incomplete = true
			}
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

// applyEnrichment 应用标题/摘要/分类，失败时逐片段走兜底标题。
func applyEnrichment(plans []*segmentPlan, enrich *ai.PipelineResult, enrichErr error, convTitle string, degraded bool, titlesFailed, categoriesFailed *int) {
	bySeq := map[int]ai.SegmentedQuestion{}
	if enrichErr == nil && enrich != nil {
		for _, item := range enrich.Segments {
			bySeq[item.Segment.StartSeqNo] = item
		}
	}
	for i, plan := range plans {
		item, ok := bySeq[plan.segment.StartSeqNo]
		rawTitle := ""
		if enrichErr == nil && ok {
			rawTitle = item.Title
		}
		title, fallback := adoptTitle(rawTitle, plan.segment.TitleHint, plan.question, convTitle, i)
		plan.title = title
		plan.titleFallback = fallback
		if fallback {
			(*titlesFailed)++
		}
		if enrichErr == nil && ok {
			plan.summary = normalizeSummary(item.Summary, plan.question, plan.answerText)
			plan.keywords = normalizeKeywords(item.Keywords)
			plan.categoryIDs = item.CategoryIDs
		} else {
			plan.summary = normalizeSummary("", plan.question, "")
			plan.keywords = ""
			plan.categoryIDs = nil
		}
		plan.source = model.SourceAI
		if fallback || enrichErr != nil {
			plan.source = model.SourceFallback
		}
		plan.status = model.QuestionReady
		if degraded {
			plan.status = model.QuestionNeedsRetry
			plan.source = model.SourceFallback
		}
	}
	if enrichErr != nil {
		*titlesFailed = len(plans)
		*categoriesFailed = len(plans)
	}
}

func adoptTitle(raw, hint, question, conversationTitle string, index int) (string, bool) {
	title := cleanTitle(raw)
	if titleUsable(title) {
		return title, false
	}
	return fallbackTitle(hint, question, conversationTitle, index), true
}

// selectCategories 只保留树内、层级 ≤3 的目录，最多 2 个；一个都没有时挂「未分类」。
func selectCategories(ids []int64, byID map[uint64]model.Category, uncat *model.Category) []uint64 {
	out := make([]uint64, 0, MaxCategoriesPerQ)
	seen := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		c, ok := byID[uint64(id)]
		if !ok || int(c.Level) > CategorizeMaxLevel || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		out = append(out, c.ID)
		if len(out) == MaxCategoriesPerQ {
			break
		}
	}
	if len(out) == 0 && uncat != nil {
		out = append(out, uncat.ID)
	}
	return out
}

func primaryCategory(ids []uint64, byID map[uint64]model.Category) uint64 {
	primary := ids[0]
	for _, id := range ids[1:] {
		current, okCurrent := byID[id]
		best, okBest := byID[primary]
		if !okCurrent {
			continue
		}
		if !okBest || current.SortOrder < best.SortOrder ||
			(current.SortOrder == best.SortOrder && current.ID < best.ID) {
			primary = id
		}
	}
	return primary
}

func buildOccurrence(job *model.SplitJob, plan *segmentPlan, questionID uint64, now time.Time) *model.QuestionOccurrence {
	var answerID *uint64
	var preview *string
	previewChars := 0
	previewTruncated := false
	answerStatus := model.AnswerMissing
	if plan.answer != nil {
		id := plan.answer.ID
		answerID = &id
		text := plan.answer.Content
		preview = &text
		previewChars = utf8.RuneCountInString(text)
		previewTruncated = previewChars > AnswerPreviewFold
		if plan.answer.IsIncomplete {
			answerStatus = model.AnswerIncomplete
		} else {
			answerStatus = model.AnswerComplete
		}
	}
	confidence := plan.segment.Confidence
	return &model.QuestionOccurrence{
		QuestionID: questionID, ConversationID: job.ConversationID, UserID: job.UserID,
		StartMessageID: plan.start.ID, EndMessageID: plan.end.ID, AnswerMessageID: answerID,
		StartSeqNo: plan.start.SeqNo, EndSeqNo: plan.end.SeqNo,
		QuestionContent: plan.question, AnswerPreview: preview,
		AnswerPreviewCharCount: uint32(previewChars), AnswerPreviewTruncated: previewTruncated,
		AnswerStatus: answerStatus, ContentHash: hashSegment(plan.messages),
		Source: plan.source, Confidence: &confidence,
		CreatedAt: now, UpdatedAt: now,
	}
}

// extendOccurrence 增量延伸最后片段：只更新末端边界与代表回答，不改 start 与归属。
func extendOccurrence(ctx context.Context, tx *gorm.DB, occRepo *occrepo.Repo, qRepo *qrepo.Repo, existing *model.QuestionOccurrence, plan *segmentPlan, now time.Time) error {
	fields := map[string]any{
		"end_message_id": plan.end.ID,
		"end_seq_no":     plan.end.SeqNo,
		"updated_at":     now,
	}
	if plan.answer != nil {
		text := plan.answer.Content
		fields["answer_message_id"] = plan.answer.ID
		fields["answer_preview"] = text
		fields["answer_preview_char_count"] = utf8.RuneCountInString(text)
		fields["answer_preview_truncated"] = utf8.RuneCountInString(text) > AnswerPreviewFold
		if plan.answer.IsIncomplete {
			fields["answer_status"] = model.AnswerIncomplete
		} else {
			fields["answer_status"] = model.AnswerComplete
		}
	}
	fields["content_hash"] = hashSegment(plan.messages)
	if err := occRepo.UpdateBoundary(ctx, existing.ID, fields); err != nil {
		return apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	if err := qRepo.UpdateFields(ctx, existing.QuestionID, map[string]any{
		"last_discussed_at": plan.lastAt, "has_incomplete_occurrence": plan.incomplete, "updated_at": now,
	}); err != nil {
		return apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	return nil
}

func hashSegment(messages []model.Message) string {
	h := sha256.New()
	for _, m := range messages {
		part := m.ContentHash
		if part == "" {
			sum := sha256.Sum256([]byte(m.Content))
			part = hex.EncodeToString(sum[:])
		}
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func messageAt(m model.Message) time.Time {
	if m.MessageTime != nil {
		return m.MessageTime.UTC()
	}
	return m.CollectedAt.UTC()
}

func stringPtr(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

func skippedOutcome(segments int) jobrepo.Outcome {
	return jobrepo.Outcome{
		Status: model.JobSkipped,
		Stats:  map[string]any{"segments": segments, "degraded": false},
	}
}

func applyMeta(out *jobrepo.Outcome, meta ai.Meta) {
	if meta.Provider != "" {
		out.Provider = meta.Provider
	}
	if meta.Model != "" {
		out.Model = meta.Model
	}
	if meta.PromptVersion != "" {
		out.PromptVersion = meta.PromptVersion
	}
	if meta.SkillVersion != "" {
		out.SkillVersion = meta.SkillVersion
	}
}

// fillMeta 只用尚未写入的字段补齐空位，不覆盖已记录的阶段版本。
func fillMeta(out *jobrepo.Outcome, meta ai.Meta) {
	if out.Provider == "" && meta.Provider != "" {
		out.Provider = meta.Provider
	}
	if out.Model == "" && meta.Model != "" {
		out.Model = meta.Model
	}
	if out.PromptVersion == "" && meta.PromptVersion != "" {
		out.PromptVersion = meta.PromptVersion
	}
	if out.SkillVersion == "" && meta.SkillVersion != "" {
		out.SkillVersion = meta.SkillVersion
	}
}
