package job

import (
	"math"
	"testing"
	"time"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/model"
)

func TestDecideMatchThresholdsAndBoundaries(t *testing.T) {
	cands := []ai.MatchCandidate{
		{QuestionID: 7, Title: "Gin 中间件差异"},
		{QuestionID: 8, Title: "Go 泛型约束"},
	}
	cases := []struct {
		name         string
		verdict      ai.MatchVerdict
		matchErr     error
		cands        []ai.MatchCandidate
		owner        uint64
		wantAction   matchAction
		wantTarget   uint64
		wantScore    float64
		wantDegraded bool
		wantSkipped  bool
	}{
		{"same 0.800 恰好归并", ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 7, Score: 0.800}, nil, cands, 0, actionMerge, 7, 0.800, false, false},
		{"same 0.799 降 related 不合并", ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 7, Score: 0.799}, nil, cands, 0, actionRelated, 7, 0.799, false, false},
		{"same 0.600 related", ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 7, Score: 0.600}, nil, cands, 0, actionRelated, 7, 0.600, false, false},
		{"same 0.599 different", ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 7, Score: 0.599}, nil, cands, 0, actionDifferent, 0, 0.599, false, false},
		{"related 0.800 仍只 related 绝不合并", ai.MatchVerdict{Verdict: ai.VerdictRelated, TargetQuestionID: 7, Score: 0.900}, nil, cands, 0, actionRelated, 7, 0.900, false, false},
		{"related 0.600 related", ai.MatchVerdict{Verdict: ai.VerdictRelated, TargetQuestionID: 8, Score: 0.600}, nil, cands, 0, actionRelated, 8, 0.600, false, false},
		{"related 0.599 different", ai.MatchVerdict{Verdict: ai.VerdictRelated, TargetQuestionID: 7, Score: 0.599}, nil, cands, 0, actionDifferent, 0, 0.599, false, false},
		{"different 高分仍新建", ai.MatchVerdict{Verdict: ai.VerdictDifferent, TargetQuestionID: 0, Score: 0.990}, nil, cands, 0, actionDifferent, 0, 0.990, false, false},
		{"target 不在候选集按 different", ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 99, Score: 0.900}, nil, cands, 0, actionDifferent, 0, 0.900, true, false},
		{"target 指回当前所属问题防自环", ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 7, Score: 0.900}, nil, cands, 7, actionDifferent, 0, 0.900, true, false},
		{"Match 失败降级新建", ai.MatchVerdict{}, assertErr("match failed"), cands, 0, actionDifferent, 0, 0, true, false},
		{"候选为空 skip 不降级", ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 7, Score: 0.900}, nil, nil, 0, actionDifferent, 0, 0, false, true},
		{"Matcher 标记 Degraded 按 different", ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 7, Score: 0.900, Degraded: true}, nil, cands, 0, actionDifferent, 0, 0.900, true, false},
		{"未知 verdict 按 different 降级", ai.MatchVerdict{Verdict: "bogus", TargetQuestionID: 7, Score: 0.900}, nil, cands, 0, actionDifferent, 0, 0.900, true, false},
		{"score>1 钳制到 1 后归并", ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 7, Score: 1.5}, nil, cands, 0, actionMerge, 7, 1, false, false},
		{"score<0 钳制到 0 后新建", ai.MatchVerdict{Verdict: ai.VerdictSame, TargetQuestionID: 7, Score: -0.5}, nil, cands, 0, actionDifferent, 0, 0, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := decideMatch(tc.verdict, tc.matchErr, tc.cands, tc.owner)
			if got.Action != tc.wantAction {
				t.Fatalf("action=%s，期望 %s", got.Action, tc.wantAction)
			}
			if got.TargetQuestionID != tc.wantTarget {
				t.Fatalf("target=%d，期望 %d", got.TargetQuestionID, tc.wantTarget)
			}
			if math.Abs(got.Score-tc.wantScore) > 1e-9 {
				t.Fatalf("score=%.6f，期望 %.6f", got.Score, tc.wantScore)
			}
			if got.Degraded != tc.wantDegraded {
				t.Fatalf("degraded=%v，期望 %v", got.Degraded, tc.wantDegraded)
			}
			if got.Skipped != tc.wantSkipped {
				t.Fatalf("skipped=%v，期望 %v", got.Skipped, tc.wantSkipped)
			}
			if got.Candidates != len(tc.cands) {
				t.Fatalf("candidates=%d，期望 %d", got.Candidates, len(tc.cands))
			}
		})
	}
}

type assertErr string

func (e assertErr) Error() string { return string(e) }

func TestRankRecallCandidatesOrderLimitAndNoise(t *testing.T) {
	base := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { v := base.Add(d); return &v }
	src := recallSource{
		Question: "Gin 中间件 Next 与 Abort 的区别",
		Title:    "Gin 中间件 Next 与 Abort 的差异",
		Summary:  "对比 Next 与 Abort 对中间件链的控制",
		Keywords: "gin 中间件 next abort",
	}
	mk := func(id uint64, title, summary, keywords string, last *time.Time) model.Question {
		s := summary
		return model.Question{
			ID: id, UserID: 1, Title: title, Summary: &s, Keywords: keywords,
			Status: model.QuestionReady, LastDiscussedAt: last,
		}
	}

	// 明显无关的问题不得被召回；全噪声关键词（Mock 填位词/泛化问句词）不算重叠。
	rows := []model.Question{
		mk(1, "Docker Compose 网络桥接排障", "容器网络桥接配置", "docker compose network bridge", at(0)),
		mk(2, "Gin 中间件 Next 与 Abort 深度解析", "对比 Next 与 Abort 对中间件链的控制", "gin 中间件 next abort", at(time.Hour)),
		mk(3, "Gin 中间件 Next 与 Abort 深度解析", "对比 Next 与 Abort 对中间件链的控制", "gin 中间件 next abort", at(2*time.Hour)),
		mk(4, "Gin 中间件的请求处理流程", "说明 Gin 中间件注册与执行流程", "gin 中间件", at(3*time.Hour)),
	}
	hits := rankRecallCandidates(src, rows, MaxMatchCandidates)
	if len(hits) != 3 {
		t.Fatalf("召回 %d 条（%+v），期望 3 条且排除无关问题", len(hits), hits)
	}
	for _, h := range hits {
		if h.row.ID == 1 {
			t.Fatalf("无关的 Docker 问题被误召回")
		}
	}
	// 2/3 重叠分相同，按 last_discussed_at 降序：3 在 2 前；4 关键词命中更少排后。
	if hits[0].row.ID != 3 || hits[1].row.ID != 2 || hits[2].row.ID != 4 {
		t.Fatalf("召回顺序=[%d,%d,%d]，期望 [3,2,4]", hits[0].row.ID, hits[1].row.ID, hits[2].row.ID)
	}
	if hits[0].score != hits[1].score {
		t.Fatalf("同内容候选重叠分应相同：%d vs %d", hits[0].score, hits[1].score)
	}
	if hits[0].score <= hits[2].score {
		t.Fatalf("高重叠候选应排在低重叠候选之前：%d vs %d", hits[0].score, hits[2].score)
	}

	// 截断 Top10：12 个同分候选只返回 10 条，同分按 last_discussed_at 降序。
	many := make([]model.Question, 0, 12)
	for i := uint64(1); i <= 12; i++ {
		many = append(many, mk(i, "Gin 中间件 Next 与 Abort 深度解析", "对比 Next 与 Abort", "gin 中间件 next abort", at(time.Duration(i)*time.Hour)))
	}
	top := rankRecallCandidates(src, many, MaxMatchCandidates)
	if len(top) != 10 {
		t.Fatalf("Top 截断后 %d 条，期望 10", len(top))
	}
	for i, h := range top {
		wantID := uint64(12 - i)
		if h.row.ID != wantID {
			t.Fatalf("第 %d 条候选 id=%d，期望 %d（同分按 last_discussed_at 降序）", i, h.row.ID, wantID)
		}
	}

	// 候选为空/仅虚词重叠：返回 0 条。
	unrelated := recallSource{Question: "Go 泛型 comparable 怎么用", Title: "Go 泛型 comparable 类型约束", Summary: "类型约束用法", Keywords: "go 泛型 comparable"}
	cand := mk(9, "Docker Compose 网络桥接排障", "容器网络桥接配置", "docker compose question topic general", at(0))
	if score := overlapScore(unrelated, cand); score != 0 {
		t.Fatalf("无关候选 overlapScore=%d，期望 0", score)
	}
	generic := recallSource{Question: "如何处理事务", Title: "如何处理事务", Summary: "事务处理", Keywords: "question topic general"}
	cand2 := mk(10, "如何配置 Nginx", "Nginx 配置方法", "question topic general", at(0))
	if score := overlapScore(generic, cand2); score != 0 {
		t.Fatalf("仅“如何”等虚词重叠不应召回：score=%d", score)
	}
}
