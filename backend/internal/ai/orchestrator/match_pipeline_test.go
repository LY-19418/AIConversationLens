package orchestrator

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/provider"
	"github.com/ai-conversation-lens/backend/internal/ai/skill"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

const (
	matchSameJSON = `{"schema_version":"1.0","verdict":"same","target_question_id":12,"score":0.873,"reason":"同一个泛型约束问题","signals":{"object_match":true,"intent_match":true,"answer_complementary":true}}`
	matchLowJSON  = `{"schema_version":"1.0","verdict":"same","target_question_id":12,"score":0.799,"reason":"对象相同但目标略有差异"}`
)

func loadMatchSkill(t *testing.T) *skill.Skill {
	t.Helper()
	root, ok := skill.FindRoot(".")
	if !ok {
		t.Fatalf("找不到 skills 目录")
	}
	s, err := skill.Load(filepath.Join(root, "duplicate-detection"))
	if err != nil {
		t.Fatalf("加载 duplicate-detection 技能: %v", err)
	}
	return s
}

func matchRequestFixture() ai.MatchRequest {
	return ai.MatchRequest{
		UserID:       1,
		SegmentID:    7,
		QuestionText: "Go 泛型里 comparable 和 any 有什么区别？",
		AnswerDigest: "any 不保证可比较，comparable 才允许使用 ==。",
		Candidates: []ai.MatchCandidate{
			{
				QuestionID: 12,
				Title:      "Go 泛型 comparable 与 any 的约束差异",
				Keywords:   []string{"go", "泛型", "comparable"},
				Summary:    "对比两者的约束差异与适用场景。",
			},
			{
				QuestionID: 7,
				Title:      "Gin 中间件 Next 与 Abort 的执行差异",
				Keywords:   []string{"gin", "中间件", "next"},
				Summary:    "Next 与 Abort 对中间件链的控制不同。",
			},
		},
	}
}

func TestMatchPipelineDeterministic(t *testing.T) {
	s := loadMatchSkill(t)
	build := func() (*MatchPipeline, *provider.Mock) {
		mock := provider.NewMock()
		mock.Script(provider.KindMatch, matchSameJSON)
		return NewMatchPipeline(mock, s), mock
	}

	first, firstMock := build()
	firstVerdict, err := first.Match(context.Background(), matchRequestFixture())
	if err != nil {
		t.Fatalf("Match: %v", err)
	}
	second, secondMock := build()
	secondVerdict, err := second.Match(context.Background(), matchRequestFixture())
	if err != nil {
		t.Fatalf("Match: %v", err)
	}
	if !reflect.DeepEqual(firstVerdict, secondVerdict) {
		t.Fatalf("同输入应确定:\nfirst=%+v\nsecond=%+v", firstVerdict, secondVerdict)
	}
	if firstVerdict.Verdict != ai.VerdictSame || firstVerdict.TargetQuestionID != 12 || firstVerdict.Score != 0.873 {
		t.Fatalf("判定不符: %+v", firstVerdict)
	}
	if firstMock.CallCount() != 1 || secondMock.CallCount() != 1 {
		t.Fatalf("各应调用一次 Mock: %d/%d", firstMock.CallCount(), secondMock.CallCount())
	}
	call := firstMock.Calls()[0]
	if call.Kind != provider.KindMatch || len(call.Messages) != 2 {
		t.Fatalf("调用类型/消息不符: %+v", call)
	}
	if !strings.Contains(call.Messages[0].Content, "问题归并判定") ||
		!strings.Contains(call.Messages[0].Content, "target_question_id") ||
		!strings.Contains(call.Messages[1].Content, "id=12") {
		t.Fatalf("match 提示词内容不符")
	}
}

func TestMatchPipelineLowConfidence(t *testing.T) {
	s := loadMatchSkill(t)
	mock := provider.NewMock()
	mock.Script(provider.KindMatch, matchLowJSON)
	verdict, err := NewMatchPipeline(mock, s).Match(context.Background(), matchRequestFixture())
	if err != nil {
		t.Fatalf("Match: %v", err)
	}
	if verdict.Verdict != ai.VerdictRelated || verdict.TargetQuestionID != 12 || verdict.Score != 0.799 || verdict.Degraded {
		t.Fatalf("0.799 应降为 related: %+v", verdict)
	}
}

func TestMatchPipelineRepair(t *testing.T) {
	s := loadMatchSkill(t)

	t.Run("非法 JSON 修复后成功", func(t *testing.T) {
		mock := provider.NewMock()
		mock.Script(provider.KindMatch, "这不是 JSON", matchSameJSON)
		verdict, err := NewMatchPipeline(mock, s).Match(context.Background(), matchRequestFixture())
		if err != nil {
			t.Fatalf("修复后应成功: %v", err)
		}
		if verdict.Verdict != ai.VerdictSame || verdict.TargetQuestionID != 12 {
			t.Fatalf("判定不符: %+v", verdict)
		}
		if mock.CallCount() != 2 {
			t.Fatalf("应调用 1 次原始 + 1 次修复，实际 %d", mock.CallCount())
		}
		repair := mock.Calls()[1]
		if !strings.Contains(repair.Messages[0].Content, "JSON 修复器") ||
			!strings.Contains(repair.Messages[1].Content, "失败原因") {
			t.Fatalf("修复提示不完整")
		}
	})

	t.Run("两次非法 JSON 返回 40003", func(t *testing.T) {
		mock := provider.NewMock()
		mock.Script(provider.KindMatch, "不是 JSON", "仍然不是 JSON")
		_, err := NewMatchPipeline(mock, s).Match(context.Background(), matchRequestFixture())
		if !apperr.Is(err, apperr.CodeSplitUnparsable) {
			t.Fatalf("期望 40003，实际 %v", err)
		}
		if mock.CallCount() != 2 {
			t.Fatalf("总调用应 ≤2，实际 %d", mock.CallCount())
		}
	})
}

func TestMatchPipelineInvalidTargetFallsBackDifferent(t *testing.T) {
	s := loadMatchSkill(t)
	mock := provider.NewMock()
	mock.Script(provider.KindMatch, `{"schema_version":"1.0","verdict":"same","target_question_id":999,"score":0.9}`)
	verdict, err := NewMatchPipeline(mock, s).Match(context.Background(), matchRequestFixture())
	if err != nil {
		t.Fatalf("target 非法不应返回错误: %v", err)
	}
	if verdict.Verdict != ai.VerdictDifferent || verdict.TargetQuestionID != 0 || !verdict.Degraded {
		t.Fatalf("target 非法应降 different: %+v", verdict)
	}
}

func TestMatchPipelineEmptyCandidatesSkipsModel(t *testing.T) {
	s := loadMatchSkill(t)
	mock := provider.NewMock()
	verdict, err := NewMatchPipeline(mock, s).Match(context.Background(), ai.MatchRequest{})
	if err != nil {
		t.Fatalf("Match: %v", err)
	}
	if verdict.Verdict != ai.VerdictDifferent || verdict.TargetQuestionID != 0 || verdict.Reason != "候选为空" {
		t.Fatalf("空候选应直接 different: %+v", verdict)
	}
	if mock.CallCount() != 0 {
		t.Fatalf("空候选不应调用模型，实际 %d", mock.CallCount())
	}
}

func TestMatchPipelineConfigAndContextErrors(t *testing.T) {
	s := loadMatchSkill(t)
	if _, err := NewMatchPipeline(nil, s).Match(context.Background(), matchRequestFixture()); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("缺 Provider 期望 40007，实际 %v", err)
	}
	if _, err := NewMatchPipeline(provider.NewMock(), nil).Match(context.Background(), matchRequestFixture()); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("缺技能期望 40007，实际 %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewMatchPipeline(provider.NewMock(), s).Match(ctx, matchRequestFixture()); !apperr.Is(err, apperr.CodeModelTimeout) {
		t.Fatalf("已取消 context 期望 40002，实际 %v", err)
	}
}
