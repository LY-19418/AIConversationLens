package schema

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/ai-conversation-lens/backend/internal/ai"
)

// 归并阈值（docs/03 5.9.1）。AI 只按阈值把低置信 same 降级；最终落库由 service 决定。
const (
	SameThreshold    = 0.800
	RelatedThreshold = 0.600
)

// matchWire 是 match-1.0 的解析视图。指针用于区分“缺失”和零值；
// 平台等未知字段按 03 5.9.2 忽略，不影响 6 条校验。
type matchWire struct {
	SchemaVersion    *string           `json:"schema_version"`
	Verdict          *string           `json:"verdict"`
	TargetQuestionID *int64            `json:"target_question_id"`
	Score            *float64          `json:"score"`
	Reason           *string           `json:"reason"`
	Signals          *matchSignalsWire `json:"signals"`
}

type matchSignalsWire struct {
	ObjectMatch         *bool `json:"object_match"`
	IntentMatch         *bool `json:"intent_match"`
	AnswerComplementary *bool `json:"answer_complementary"`
}

var validMatchVerdicts = map[string]bool{
	ai.VerdictSame:      true,
	ai.VerdictRelated:   true,
	ai.VerdictDifferent: true,
}

// ParseMatchAndValidate 解析并执行 match-1.0 的 M1~M6（docs/03 5.9.2）。
//
// 返回的 normalized 统计安全修正次数（M4 分数钳制、reason 截断、
// same 低于 0.800 降级、different 清理 target）。无法安全修正的语法/枚举错误
// 返回 40003/40004，由调用方重试一次后降级为 different。
//
// M5 防自环依赖 service 不把当前片段所属问题放进候选列表：MatchRequest 没有
// 当前问题 id，AI 层无法自行判断，只能校验 target 属于候选集（M3）。
func ParseMatchAndValidate(raw string, req ai.MatchRequest) (ai.MatchVerdict, int, error) {
	cleaned, err := RepairJSON(raw)
	if err != nil {
		return ai.MatchVerdict{}, 0, unparsable(err)
	}

	var wire matchWire
	if err := json.Unmarshal(cleaned, &wire); err != nil {
		return ai.MatchVerdict{}, 0, unparsable(err)
	}
	if wire.SchemaVersion == nil || *wire.SchemaVersion != ai.SchemaVersion10 {
		return ai.MatchVerdict{}, 0, unparsable(nil) // M1
	}
	if wire.Verdict == nil {
		return ai.MatchVerdict{}, 0, invalid("verdict", "缺失")
	}
	verdict := strings.TrimSpace(*wire.Verdict)
	if !validMatchVerdicts[verdict] {
		return ai.MatchVerdict{}, 0, invalid("verdict", "必须是 same/related/different") // M2
	}
	if wire.Score == nil {
		return ai.MatchVerdict{}, 0, invalid("score", "缺失")
	}

	score := *wire.Score
	normalized := 0
	// M4：分数钳制到 [0,1]。
	if score < 0 {
		score = 0
		normalized++
	} else if score > 1 {
		score = 1
		normalized++
	}

	reason := ""
	if wire.Reason != nil {
		reason = strings.TrimSpace(*wire.Reason)
		if utf8.RuneCountInString(reason) > 200 {
			reason = truncateRunes(reason, 200)
			normalized++
		}
	}

	// M6：候选为空时只能 different，且不保留模型给的分数。
	if len(req.Candidates) == 0 {
		return ai.MatchVerdict{
			Verdict:          ai.VerdictDifferent,
			TargetQuestionID: 0,
			Score:            0,
			Reason:           "候选为空",
		}, normalized, nil
	}

	candidateIDs := make(map[int64]bool, len(req.Candidates))
	for _, cand := range req.Candidates {
		candidateIDs[cand.QuestionID] = true
	}

	target := int64(0)
	if wire.TargetQuestionID != nil {
		target = *wire.TargetQuestionID
	}

	if verdict == ai.VerdictDifferent {
		if target != 0 {
			target = 0
			normalized++
		}
	} else if target <= 0 || !candidateIDs[target] {
		// M3：same/related 的 target 必须在候选集内；否则安全降为 different。
		return ai.MatchVerdict{
			Verdict:          ai.VerdictDifferent,
			TargetQuestionID: 0,
			Score:            score,
			Reason:           matchReason(reason, "target 不在候选列表，按 different 处理"),
			Degraded:         true,
		}, normalized, nil
	}

	// 0.800 及以上才是 same 语义；0.600~0.799 降为 related；低于 0.600 为 different。
	switch verdict {
	case ai.VerdictSame:
		switch {
		case score < RelatedThreshold:
			verdict = ai.VerdictDifferent
			target = 0
			normalized++
			reason = matchReason(reason, "分数低于 related 线，按 different 处理")
		case score < SameThreshold:
			verdict = ai.VerdictRelated
			normalized++
			reason = matchReason(reason, "分数低于 same 线，按低置信 related 处理")
		}
	case ai.VerdictRelated:
		if score < RelatedThreshold {
			verdict = ai.VerdictDifferent
			target = 0
			normalized++
			reason = matchReason(reason, "分数低于 related 线，按 different 处理")
		}
	}

	return ai.MatchVerdict{
		Verdict:          verdict,
		TargetQuestionID: target,
		Score:            score,
		Reason:           reason,
	}, normalized, nil
}

func matchReason(base, extra string) string {
	if strings.TrimSpace(base) == "" {
		return extra
	}
	reason := base + "；" + extra
	if utf8.RuneCountInString(reason) > 200 {
		reason = truncateRunes(reason, 200)
	}
	return reason
}
