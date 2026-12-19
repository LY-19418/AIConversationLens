package job

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
	catrepo "github.com/ai-conversation-lens/backend/internal/repository/category"
	jobrepo "github.com/ai-conversation-lens/backend/internal/repository/job"
	occrepo "github.com/ai-conversation-lens/backend/internal/repository/occurrence"
	qrepo "github.com/ai-conversation-lens/backend/internal/repository/question"
)

// titleRefreshCandidate 是一个待刷新标题的问题及其相交片段。
type titleRefreshCandidate struct {
	questionID uint64
	occ        model.QuestionOccurrence
	question   *model.Question // 资格检查时读到的当前问题行，供多片段同题判定组装候选
}

// titleRefreshUpdate 是一次成功的标题生成结果（尚未落库）。
type titleRefreshUpdate struct {
	questionID uint64
	title      string
}

// processTitleRefresh 执行 job_type=title_refresh（消息编辑触发，docs/03 4.4.8 / D-01 / N-D01-3）：
//   - 标题输入取被编辑片段区间内“当前”首条 user 正文（找不到时回退片段问题快照）与当前 answer_preview，
//     不再直接使用编辑前的 question_content 快照；
//   - 单片段问题直接 Enrich；
//   - 多片段问题先做一次纯同题判定（只调用 Match，Candidates 仅当前所属问题），仅 same 且
//     score >= 0.800 且未降级才允许 Enrich；否则保留旧标题并计入 title_refresh_divergent；
//   - 永不调用 Split、decideMatch、Merge/归属变更，不写归并日志，不建/不删片段，不改摘要/关键词/目录；
//   - AI 失败、空/非法标题、Match 不可用均保留旧标题、不触发 D-05′ 兜底，任务无更新时以 skipped 收尾并写 stats。
func (p *Processor) processTitleRefresh(ctx context.Context, job *model.SplitJob, conv *model.Conversation) (jobrepo.Outcome, error) {
	occRepo := occrepo.New(p.db)
	occs, err := occRepo.ListByConversationRange(ctx, conv.ID, int(job.FromSeqNo), int(job.ToSeqNo))
	if err != nil {
		return jobrepo.Outcome{}, apperr.New(apperr.CodeDatabase).WithCause(err)
	}

	candidates := make([]titleRefreshCandidate, 0, len(occs))
	seen := make(map[uint64]bool, len(occs))
	for _, occ := range occs {
		if seen[occ.QuestionID] {
			continue
		}
		seen[occ.QuestionID] = true
		candidates = append(candidates, titleRefreshCandidate{questionID: occ.QuestionID, occ: occ})
	}

	stats := map[string]any{
		"title_refresh_candidates":  len(candidates),
		"title_refresh_updated":     0,
		"title_refresh_skipped":     0,
		"title_refresh_failed":      0,
		"title_refresh_divergent":   0,
		"title_refresh_match_calls": 0,
		"degraded":                  false,
	}
	if len(candidates) == 0 {
		return jobrepo.Outcome{Status: model.JobSkipped, Stats: stats}, nil
	}

	qRepo := qrepo.New(p.db)
	eligible := make([]titleRefreshCandidate, 0, len(candidates))
	manualSkipped := 0
	for _, cand := range candidates {
		q, err := qRepo.GetByID(ctx, job.UserID, cand.questionID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				manualSkipped++
				continue
			}
			return jobrepo.Outcome{}, apperr.New(apperr.CodeDatabase).WithCause(err)
		}
		if q.TitleSource == model.SourceManual {
			manualSkipped++
			continue
		}
		cand.question = q
		eligible = append(eligible, cand)
	}
	stats["title_refresh_skipped"] = manualSkipped
	if len(eligible) == 0 {
		return jobrepo.Outcome{Status: model.JobSkipped, Stats: stats}, nil
	}

	// 目录树只用于满足 Enrich 入参格式；刷新标题不写目录，预算置 0。
	tree, err := catrepo.New(p.db).ListByUser(ctx, job.UserID)
	if err != nil {
		return jobrepo.Outcome{}, apperr.New(apperr.CodeDatabase).WithCause(err)
	}
	nodes := make([]ai.CategoryNode, 0, len(tree))
	for _, c := range tree {
		nodes = append(nodes, ai.CategoryNode{
			ID: int64(c.ID), ParentID: int64(c.ParentID), Name: c.Name,
			Level: int(c.Level), Path: c.Path, IsSystem: c.IsSystem,
		})
	}

	updates := make([]titleRefreshUpdate, 0, len(eligible))
	failed := 0
	divergent := 0
	matchCalls := 0
	degraded := false
	var lastMeta ai.Meta
	haveMeta := false
	tokensIn, tokensOut := 0, 0

	for _, cand := range eligible {
		// 提问取片段区间内当前的 user 正文，而不是拆分时的 question_content 快照（N-D01-3）。
		questionText, qerr := p.titleRefreshQuestionText(ctx, conv.ID, cand.occ)
		if qerr != nil {
			return jobrepo.Outcome{}, apperr.New(apperr.CodeDatabase).WithCause(qerr)
		}
		answer := ""
		if cand.occ.AnswerPreview != nil {
			answer = *cand.occ.AnswerPreview
		}

		// 多片段问题：先做纯同题判定。仅 same 且 score >= 0.800 且未降级才允许重生成统一标题；
		// 其余（related/different/低于阈值/降级/调用失败）一律保留旧标题并计入分歧。
		occCount, cerr := occRepo.CountByQuestion(ctx, cand.questionID)
		if cerr != nil {
			return jobrepo.Outcome{}, apperr.New(apperr.CodeDatabase).WithCause(cerr)
		}
		if occCount > 1 {
			matchCalls++
			same, matchDegraded := p.titleRefreshSameTopic(ctx, job, cand.question, cand.occ, questionText, answer)
			if matchDegraded {
				degraded = true
			}
			if !same {
				divergent++
				continue
			}
		}

		view := ai.SegmentView{
			Segment: ai.Segment{
				StartSeqNo:      cand.occ.StartSeqNo,
				EndSeqNo:        cand.occ.EndSeqNo,
				AnchorUserSeqNo: cand.occ.StartSeqNo,
				AnswerSeqNo:     -1,
			},
			QuestionText: truncateRunes(questionText, SegmentMaxRunes),
			AnswerText:   truncateRunes(answer, SegmentMaxRunes),
		}
		enrichCtx, cancel := context.WithTimeout(ctx, EnrichTimeout)
		result, eerr := p.pipeline.Enrich(enrichCtx, ai.PipelineRequest{
			UserID:         int64(job.UserID),
			ConversationID: int64(conv.ID),
			Segments:       []ai.SegmentView{view},
			CategoryTree:   nodes,
			Budget:         ai.Budget{MaxNewCategories: 0},
		})
		cancel()
		if eerr != nil {
			// 不记录模型正文/错误细节，只记任务与问题的业务码。
			code := apperr.From(eerr)
			if code != nil && code.Code != 0 {
				logTitleRefreshFailure(job.ID, cand.questionID, int(code.Code))
			} else {
				logTitleRefreshFailure(job.ID, cand.questionID, 0)
			}
			failed++
			continue
		}
		lastMeta = result.Meta
		haveMeta = true
		tokensIn += result.Meta.TokensIn
		tokensOut += result.Meta.TokensOut
		if len(result.Segments) != 1 {
			failed++
			continue
		}
		title := cleanTitle(result.Segments[0].Title)
		if !titleUsable(title) {
			// 空标题或不符合自动标题规则：不覆盖旧标题，按失败统计。
			failed++
			continue
		}
		updates = append(updates, titleRefreshUpdate{questionID: cand.questionID, title: title})
	}
	stats["title_refresh_failed"] = failed
	stats["title_refresh_divergent"] = divergent
	stats["title_refresh_match_calls"] = matchCalls
	stats["degraded"] = degraded

	updated := 0
	if len(updates) > 0 {
		now := time.Now().UTC()
		err := p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			qRepoTx := qrepo.New(tx)
			for _, u := range updates {
				locked, lerr := qRepoTx.LockByID(ctx, job.UserID, u.questionID)
				if lerr != nil {
					if errors.Is(lerr, gorm.ErrRecordNotFound) {
						stats["title_refresh_skipped"] = manualSkipped + 1
						manualSkipped++
						continue
					}
					return apperr.New(apperr.CodeDatabase).WithCause(lerr)
				}
				if locked.TitleSource == model.SourceManual {
					manualSkipped++
					stats["title_refresh_skipped"] = manualSkipped
					continue
				}
				// 只更新标题相关列：摘要、关键词、目录、状态、片段均不动。
				if uerr := qRepoTx.UpdateFields(ctx, u.questionID, map[string]any{
					"title":        u.title,
					"title_norm":   strings.ToLower(strings.TrimSpace(u.title)),
					"title_source": model.SourceAI,
					"updated_at":   now,
				}); uerr != nil {
					return apperr.New(apperr.CodeDatabase).WithCause(uerr)
				}
				updated++
			}
			return nil
		})
		if err != nil {
			return jobrepo.Outcome{}, err
		}
	}
	stats["title_refresh_updated"] = updated
	stats["title_refresh_skipped"] = manualSkipped
	if tokensIn > 0 || tokensOut > 0 {
		stats["tokens_in"] = tokensIn
		stats["tokens_out"] = tokensOut
	}

	status := model.JobSkipped
	if updated > 0 {
		status = model.JobSucceeded
	}
	out := jobrepo.Outcome{Status: status, Stats: stats}
	if haveMeta {
		if lastMeta.PromptVersion != "" {
			stats["enrich_prompt_version"] = lastMeta.PromptVersion
		}
		if lastMeta.SkillVersion != "" {
			stats["enrich_skill_version"] = lastMeta.SkillVersion
		}
		applyMeta(&out, lastMeta)
	}
	return out, nil
}

func logTitleRefreshFailure(jobID, questionID uint64, code int) {
	// 只记录标识与业务码，不打印消息正文、模型输出或用户内容。
	log.Printf("worker: 标题刷新 job=%d question=%d 生成失败 code=%d，跳过更新", jobID, questionID, code)
}

// titleRefreshQuestionText 取片段区间 [start_seq_no, end_seq_no] 内当前第一条 user 消息正文作为
// 标题生成的提问输入（截断到 Enrich 允许的 SegmentMaxRunes）；区间内找不到可用 user 消息时回退到
// 片段保存的 question_content 快照（截断同上）。只读取 messages，不刷新快照、不聚合其他片段。
func (p *Processor) titleRefreshQuestionText(ctx context.Context, convID uint64, occ model.QuestionOccurrence) (string, error) {
	msgs, err := p.msg.ListRange(ctx, convID, occ.StartSeqNo, occ.EndSeqNo)
	if err != nil {
		return "", err
	}
	for _, m := range msgs {
		if m.Role == model.RoleUser && strings.TrimSpace(m.Content) != "" {
			return truncateRunes(m.Content, SegmentMaxRunes), nil
		}
	}
	return truncateRunes(occ.QuestionContent, SegmentMaxRunes), nil
}

// titleRefreshSameTopic 对多片段问题做纯同题判定（决策 M）：只调用 Match 并读取 verdict 与 score，
// 不经过 decideMatch，不移动/归并片段，不写 question_merge_logs，不改归属、计数或标题。
// Candidates 只放“当前所属问题”一个；只有 verdict=same 且 score >= MergeThreshold（0.800）且
// 未 Degraded 才返回 same=true。调用失败或 Degraded 返回 degraded=true（调用方保留旧标题并记入分歧）。
func (p *Processor) titleRefreshSameTopic(ctx context.Context, job *model.SplitJob, q *model.Question, occ model.QuestionOccurrence, questionText, answerText string) (same bool, degraded bool) {
	summary := ""
	if q.Summary != nil {
		summary = *q.Summary
	}
	candidate := ai.MatchCandidate{
		QuestionID:      int64(q.ID),
		Title:           truncateRunes(strings.TrimSpace(q.Title), MatchTitleMaxRunes),
		TitleSource:     string(q.TitleSource),
		Keywords:        splitRecallKeywords(q.Keywords),
		Summary:         truncateRunes(strings.TrimSpace(summary), MatchSummaryMaxRunes),
		LastDiscussedAt: derefRecallTime(q.LastDiscussedAt),
	}
	req := ai.MatchRequest{
		UserID:       int64(job.UserID),
		SegmentID:    int64(occ.ID),
		QuestionText: truncateRunes(questionText, MatchQuestionMaxRunes),
		AnswerDigest: truncateRunes(answerText, MatchAnswerMaxRunes),
		Candidates:   []ai.MatchCandidate{candidate},
	}
	matchCtx, cancel := context.WithTimeout(ctx, MatchTimeout)
	defer cancel()
	verdict, err := p.pipeline.Match(matchCtx, req)
	if err != nil || verdict.Degraded {
		return false, true
	}
	return verdict.Verdict == ai.VerdictSame && verdict.Score >= MergeThreshold, false
}
