package job

import (
	"context"
	"errors"
	"log"
	"time"

	"gorm.io/gorm"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
)

// 归并阈值与判定超时（docs/03 5.7、5.9.1；docs/10 3.5）。
const (
	MergeThreshold   = 0.800
	RelatedThreshold = 0.600
	MatchTimeout     = 30 * time.Second
	// MatcherVersion 是 docs/03 5.9 的归并判定契约标识（写入 stats.matcher_version）。
	MatcherVersion = "match-1.0"
)

// matchAction 是 service 归一后的最终动作（只降不升）。
type matchAction string

const (
	actionDifferent matchAction = "different"
	actionRelated   matchAction = "related"
	actionMerge     matchAction = "merge"
)

// planMatch 是单个片段经 recall + Matcher + service 归一后的判定。
type planMatch struct {
	Action           matchAction
	TargetQuestionID uint64
	Score            float64
	Degraded         bool
	Skipped          bool
	Candidates       int
	Reason           string
}

// decideMatch 把 Matcher 输出按 docs/03 5.9.1 / docs/10 3.5 归一为落库动作：
//   - 候选为空：skip，直接 different（不调模型，不记 degraded）；
//   - 匹配失败/超时或 Matcher 标记 Degraded：different + degraded；
//   - only same && score >= 0.800 才 merge；same 0.600~0.799 降为 related；
//   - related && score >= 0.600 只关联，即使 score >= 0.800 也绝不合并；
//   - 其余 different；same/related 的 target 必须在候选集内且不是当前所属问题。
func decideMatch(verdict ai.MatchVerdict, matchErr error, candidates []ai.MatchCandidate, ownerQuestionID uint64) planMatch {
	out := planMatch{Candidates: len(candidates), Action: actionDifferent}
	if len(candidates) == 0 {
		out.Skipped = true
		return out
	}
	if matchErr != nil {
		out.Degraded = true
		return out
	}
	score := clampScore(verdict.Score)
	out.Score = score
	out.Reason = verdict.Reason
	if verdict.Degraded {
		out.Degraded = true
		return out
	}

	action := actionDifferent
	switch verdict.Verdict {
	case ai.VerdictSame:
		switch {
		case score >= MergeThreshold:
			action = actionMerge
		case score >= RelatedThreshold:
			action = actionRelated
		}
	case ai.VerdictRelated:
		if score >= RelatedThreshold {
			action = actionRelated
		}
	case ai.VerdictDifferent:
		// 分数不改变结论。
	default:
		out.Degraded = true
		return out
	}

	if action == actionMerge || action == actionRelated {
		target := verdict.TargetQuestionID
		if target <= 0 || !candidateInSet(target, candidates) ||
			(ownerQuestionID != 0 && uint64(target) == ownerQuestionID) {
			// M3 / M5：target 不在候选集或指回自身，按 different 处理。
			out.Action = actionDifferent
			out.Degraded = true
			return out
		}
		out.TargetQuestionID = uint64(target)
	}
	out.Action = action
	return out
}

func isNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

func candidateInSet(target int64, candidates []ai.MatchCandidate) bool {
	for _, c := range candidates {
		if c.QuestionID == target {
			return true
		}
	}
	return false
}

func clampScore(score float64) float64 {
	switch {
	case score < 0:
		return 0
	case score > 1:
		return 1
	default:
		return score
	}
}

func buildMatchRequest(job *model.SplitJob, plan *segmentPlan, candidates []ai.MatchCandidate) ai.MatchRequest {
	return ai.MatchRequest{
		UserID:       int64(job.UserID),
		SegmentID:    0, // 片段尚未落库，按契约允许为 0
		QuestionText: truncateRunes(plan.question, MatchQuestionMaxRunes),
		AnswerDigest: truncateRunes(plan.answerText, MatchAnswerMaxRunes),
		Candidates:   candidates,
	}
}

// prepareMatches 在落库事务之前对每个“新建片段”做候选召回与归并判定。
// 已存在同起点片段的（重跑/增量延伸）不重复判定（docs/10 3.4 skip 情形 2/3）。
// 所有模型调用都在事务外完成；任何失败都降为 different，不阻断片段落库。
func (p *Processor) prepareMatches(ctx context.Context, job *model.SplitJob, conv *model.Conversation, plans []*segmentPlan) {
	for _, plan := range plans {
		existing, err := p.occ.GetByStartSeq(ctx, conv.ID, plan.segment.StartSeqNo)
		if err == nil {
			// 重跑幂等：已落库片段（含已归并到其他问题的）不再召回/判定/写日志。
			_ = existing
			plan.reused = true
			continue
		}
		if err != nil && !isNotFound(err) {
			log.Printf("worker: job %d 片段 %d 检查已存在片段失败，按 different 新建: %v",
				job.ID, plan.segment.StartSeqNo, err)
			plan.match = planMatch{Action: actionDifferent, Skipped: true, Degraded: true}
			continue
		}

		candidates, rerr := p.recallCandidates(ctx, job.UserID, 0, plan)
		if rerr != nil {
			// 召回失败（含 SQL 超时）→ 跳过归并，按 different 新建（03 5.9.4）。
			log.Printf("worker: job %d 片段 %d 候选召回失败，按 different 新建: %v",
				job.ID, plan.segment.StartSeqNo, rerr)
			plan.match = planMatch{Action: actionDifferent, Skipped: true, Degraded: true}
			continue
		}
		if len(candidates) == 0 {
			// 候选为空：不调用模型，直接新建（docs/10 3.4 skip）。
			plan.match = decideMatch(ai.MatchVerdict{}, nil, nil, 0)
			continue
		}

		matchCtx, cancel := context.WithTimeout(ctx, MatchTimeout)
		verdict, merr := p.pipeline.Match(matchCtx, buildMatchRequest(job, plan, candidates))
		cancel()
		if merr != nil {
			log.Printf("worker: job %d 片段 %d 归并判定失败，按 different 新建: %v",
				job.ID, plan.segment.StartSeqNo, merr)
		}
		plan.match = decideMatch(verdict, merr, candidates, 0)
	}
}

// summarizeMatchPlans 汇总 stats 里的归并计数（docs/03 2.4.10、5.8、docs/10 3.4）：
// match_candidates=送入 Matcher 的候选总数；match_same/related/different=最终落库动作；
// match_degraded=其中因召回/判定失败或目标失效而降级新建的数量；
// match_skipped=未调用 Matcher 的片段数（候选为空或被幂等复用/延伸）。
func summarizeMatchPlans(plans []*segmentPlan) (candidates, same, related, different, degraded, skipped int) {
	for _, plan := range plans {
		candidates += plan.match.Candidates
		if plan.reused {
			skipped++
			continue
		}
		switch plan.finalAction {
		case actionMerge:
			same++
		case actionRelated:
			related++
		default:
			different++
		}
		if plan.match.Degraded {
			degraded++
		}
		if plan.match.Skipped {
			skipped++
		}
	}
	return candidates, same, related, different, degraded, skipped
}
