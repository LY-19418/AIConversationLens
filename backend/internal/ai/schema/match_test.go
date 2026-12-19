package schema

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func matchCandidates(ids ...int64) []ai.MatchCandidate {
	out := make([]ai.MatchCandidate, 0, len(ids))
	for _, id := range ids {
		out = append(out, ai.MatchCandidate{QuestionID: id, Title: fmt.Sprintf("候选问题 %d", id)})
	}
	return out
}

func matchJSON(verdict string, target int64, score float64) string {
	return fmt.Sprintf(
		`{"schema_version":"1.0","verdict":%q,"target_question_id":%d,"score":%v,"reason":"对象、意图与答案可互补"}`,
		verdict, target, score,
	)
}

func TestParseMatchValid(t *testing.T) {
	req := ai.MatchRequest{Candidates: matchCandidates(12, 7)}
	verdict, normalized, err := ParseMatchAndValidate(matchJSON(ai.VerdictSame, 12, 0.873), req)
	if err != nil {
		t.Fatalf("ParseMatchAndValidate: %v", err)
	}
	if verdict.Verdict != ai.VerdictSame || verdict.TargetQuestionID != 12 || verdict.Score != 0.873 {
		t.Fatalf("判定不符: %+v", verdict)
	}
	if normalized != 0 || verdict.Degraded {
		t.Fatalf("合法输入不应归一化或降级: normalized=%d degraded=%v", normalized, verdict.Degraded)
	}
	if verdict.Reason == "" {
		t.Fatalf("reason 应保留")
	}
}

func TestParseMatchThresholds(t *testing.T) {
	cases := []struct {
		name       string
		verdict    string
		score      float64
		want       string
		wantTarget int64
		normalized int
		degraded   bool
	}{
		{"same 0.800 保持 same", ai.VerdictSame, 0.800, ai.VerdictSame, 12, 0, false},
		{"same 0.799 降 related", ai.VerdictSame, 0.799, ai.VerdictRelated, 12, 1, false},
		{"same 0.600 降 related", ai.VerdictSame, 0.600, ai.VerdictRelated, 12, 1, false},
		{"same 0.599 降 different", ai.VerdictSame, 0.599, ai.VerdictDifferent, 0, 1, false},
		{"related 0.600 保持 related", ai.VerdictRelated, 0.600, ai.VerdictRelated, 12, 0, false},
		{"related 0.599 降 different", ai.VerdictRelated, 0.599, ai.VerdictDifferent, 0, 1, false},
		{"related 0.900 不升级 same", ai.VerdictRelated, 0.900, ai.VerdictRelated, 12, 0, false},
	}
	req := ai.MatchRequest{Candidates: matchCandidates(12, 7)}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verdict, normalized, err := ParseMatchAndValidate(matchJSON(tc.verdict, 12, tc.score), req)
			if err != nil {
				t.Fatalf("ParseMatchAndValidate: %v", err)
			}
			if verdict.Verdict != tc.want || verdict.TargetQuestionID != tc.wantTarget ||
				verdict.Score != tc.score || normalized != tc.normalized || verdict.Degraded != tc.degraded {
				t.Fatalf("判定不符: %+v normalized=%d", verdict, normalized)
			}
		})
	}
}

func TestParseMatchCandidateChecks(t *testing.T) {
	t.Run("target 不在候选列表降 different", func(t *testing.T) {
		req := ai.MatchRequest{Candidates: matchCandidates(12, 7)}
		verdict, _, err := ParseMatchAndValidate(matchJSON(ai.VerdictSame, 999, 0.9), req)
		if err != nil {
			t.Fatalf("ParseMatchAndValidate: %v", err)
		}
		if verdict.Verdict != ai.VerdictDifferent || verdict.TargetQuestionID != 0 || !verdict.Degraded {
			t.Fatalf("非法 target 应降 different: %+v", verdict)
		}
		if !strings.Contains(verdict.Reason, "target 不在候选列表") {
			t.Fatalf("reason 应说明 target 不合法: %q", verdict.Reason)
		}
	})

	t.Run("same 缺少 target 降 different", func(t *testing.T) {
		req := ai.MatchRequest{Candidates: matchCandidates(12)}
		raw := `{"schema_version":"1.0","verdict":"same","score":0.9}`
		verdict, _, err := ParseMatchAndValidate(raw, req)
		if err != nil {
			t.Fatalf("ParseMatchAndValidate: %v", err)
		}
		if verdict.Verdict != ai.VerdictDifferent || verdict.TargetQuestionID != 0 || !verdict.Degraded {
			t.Fatalf("缺少 target 应降 different: %+v", verdict)
		}
	})

	t.Run("different 清理非零 target", func(t *testing.T) {
		req := ai.MatchRequest{Candidates: matchCandidates(12)}
		verdict, normalized, err := ParseMatchAndValidate(matchJSON(ai.VerdictDifferent, 12, 0.1), req)
		if err != nil {
			t.Fatalf("ParseMatchAndValidate: %v", err)
		}
		if verdict.Verdict != ai.VerdictDifferent || verdict.TargetQuestionID != 0 || normalized != 1 {
			t.Fatalf("different 必须 target=0: %+v normalized=%d", verdict, normalized)
		}
	})

	t.Run("候选为空强制 different", func(t *testing.T) {
		verdict, _, err := ParseMatchAndValidate(matchJSON(ai.VerdictSame, 12, 0.9), ai.MatchRequest{})
		if err != nil {
			t.Fatalf("ParseMatchAndValidate: %v", err)
		}
		if verdict.Verdict != ai.VerdictDifferent || verdict.TargetQuestionID != 0 || verdict.Score != 0 ||
			verdict.Reason != "候选为空" {
			t.Fatalf("空候选应强制 different: %+v", verdict)
		}
	})
}

func TestParseMatchInvalid(t *testing.T) {
	req := ai.MatchRequest{Candidates: matchCandidates(12)}

	cases := []struct {
		name string
		raw  string
		code apperr.Code
	}{
		{"非法 JSON", "这不是 JSON", apperr.CodeSplitUnparsable},
		{"schema_version 错误", `{"schema_version":"2.0","verdict":"same","target_question_id":12,"score":0.9}`, apperr.CodeSplitUnparsable},
		{"verdict 缺失", `{"schema_version":"1.0","target_question_id":12,"score":0.9}`, apperr.CodeSplitInvalid},
		{"verdict 非法", matchJSON("duplicate", 12, 0.9), apperr.CodeSplitInvalid},
		{"score 缺失", `{"schema_version":"1.0","verdict":"same","target_question_id":12}`, apperr.CodeSplitInvalid},
		{"score 类型错误", `{"schema_version":"1.0","verdict":"same","target_question_id":12,"score":"high"}`, apperr.CodeSplitUnparsable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := ParseMatchAndValidate(tc.raw, req); !apperr.Is(err, tc.code) {
				t.Fatalf("期望 %d，实际 %v", tc.code, err)
			}
		})
	}
}

func TestParseMatchNormalization(t *testing.T) {
	req := ai.MatchRequest{Candidates: matchCandidates(12)}

	t.Run("分数钳制", func(t *testing.T) {
		verdict, normalized, err := ParseMatchAndValidate(matchJSON(ai.VerdictSame, 12, 1.5), req)
		if err != nil {
			t.Fatalf("ParseMatchAndValidate: %v", err)
		}
		if verdict.Score != 1 || verdict.Verdict != ai.VerdictSame || normalized != 1 {
			t.Fatalf("分数应钳制到 1: %+v normalized=%d", verdict, normalized)
		}
	})

	t.Run("reason 截断到 200", func(t *testing.T) {
		raw := fmt.Sprintf(
			`{"schema_version":"1.0","verdict":"same","target_question_id":12,"score":0.9,"reason":%q}`,
			strings.Repeat("理", 250),
		)
		verdict, normalized, err := ParseMatchAndValidate(raw, req)
		if err != nil {
			t.Fatalf("ParseMatchAndValidate: %v", err)
		}
		if n := utf8.RuneCountInString(verdict.Reason); n != 200 {
			t.Fatalf("reason 应为 200 rune，实际 %d", n)
		}
		if normalized != 1 {
			t.Fatalf("reason 截断应计入 normalized，实际 %d", normalized)
		}
	})

	t.Run("未知平台字段忽略", func(t *testing.T) {
		raw := `{"schema_version":"1.0","verdict":"same","target_question_id":12,"score":0.9,"platform":"deepseek","signals":{"object_match":true,"intent_match":true,"answer_complementary":true}}`
		verdict, normalized, err := ParseMatchAndValidate(raw, req)
		if err != nil {
			t.Fatalf("ParseMatchAndValidate: %v", err)
		}
		if verdict.Verdict != ai.VerdictSame || verdict.TargetQuestionID != 12 || normalized != 0 {
			t.Fatalf("平台字段应被忽略: %+v normalized=%d", verdict, normalized)
		}
	})
}
