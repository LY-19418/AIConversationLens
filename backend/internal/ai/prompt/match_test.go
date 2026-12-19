package prompt_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/prompt"
	"github.com/ai-conversation-lens/backend/internal/ai/skill"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func loadMatchSkill(t *testing.T) *skill.Skill {
	t.Helper()
	root, ok := skill.FindRoot(".")
	if !ok {
		t.Fatalf("找不到 skills 目录")
	}
	s, err := skill.Load(filepath.Join(root, "duplicate-detection"))
	if err != nil {
		t.Fatalf("加载 match 技能: %v", err)
	}
	return s
}

func matchRequest() ai.MatchRequest {
	return ai.MatchRequest{
		UserID:       1,
		SegmentID:    7,
		QuestionText: "Go 泛型里 comparable 和 any 有什么区别？",
		AnswerDigest: "any 不保证可比较，comparable 才允许使用 ==。",
		Candidates: []ai.MatchCandidate{
			{
				QuestionID:  12,
				Title:       "Go 泛型 comparable 与 any 的约束差异",
				Keywords:    []string{"go", "泛型", "comparable", "any"},
				Summary:     "对比两者的约束差异与适用场景。",
				CategoryIDs: []int64{1, 10},
			},
			{
				QuestionID: 7,
				Title:      "Gin 中间件 Next 与 Abort 的执行差异",
				Keywords:   []string{"gin", "中间件", "next"},
				Summary:    "Next 把控制权交给后续处理器，Abort 终止链路。",
			},
		},
	}
}

func TestBuildMatch(t *testing.T) {
	s := loadMatchSkill(t)
	built, err := prompt.BuildMatch(s.Body, s.Schema, matchRequest())
	if err != nil {
		t.Fatalf("BuildMatch: %v", err)
	}
	if built.Version != prompt.MatchVersion {
		t.Fatalf("version = %q", built.Version)
	}
	if !strings.Contains(built.System, "schema_version") || !strings.Contains(built.System, "target_question_id") ||
		!strings.Contains(built.System, "verdict") {
		t.Fatalf("system 提示缺少 schema 或字段")
	}
	for _, want := range []string{
		"片段问题", "代表回答摘要", "候选问题", "id=12", "id=7",
		"Go 泛型 comparable 与 any 的约束差异", "go,泛型,comparable,any",
		"0.800", "0.600", "target_question_id 必须是候选 id", "different 时 target_question_id=0",
	} {
		if !strings.Contains(built.User, want) {
			t.Fatalf("user 提示缺少 %q:\n%s", want, built.User)
		}
	}
	if strings.Contains(built.System, "platform") || strings.Contains(built.User, "platform") {
		t.Fatalf("match 提示词不应包含 platform 字段")
	}
	if strings.Contains(built.User, "CategoryIDs") || strings.Contains(built.User, "[1 10]") {
		t.Fatalf("match 提示词不应发送目录 id 数组")
	}
}

func TestBuildMatchMissingSkill(t *testing.T) {
	s := loadMatchSkill(t)
	req := matchRequest()
	if _, err := prompt.BuildMatch("", s.Schema, req); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("空技能正文期望 40007，实际 %v", err)
	}
	if _, err := prompt.BuildMatch(s.Body, []byte("{broken"), req); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("非法 schema 期望 40007，实际 %v", err)
	}
	if _, err := prompt.BuildMatch(s.Body, s.Schema, ai.MatchRequest{}); !apperr.Is(err, apperr.CodeInvalidParam) {
		t.Fatalf("空候选期望 10001，实际 %v", err)
	}
}

func TestBuildMatchRepair(t *testing.T) {
	built := prompt.BuildMatchRepair(`{"verdict":"same"}`, "target_question_id 不在候选列表")
	if !strings.Contains(built.User, "target_question_id 不在候选列表") ||
		!strings.Contains(built.User, `{"verdict":"same"}`) {
		t.Fatalf("修复提示不完整: %s", built.User)
	}
	if !strings.HasSuffix(built.Version, "+repair") {
		t.Fatalf("修复提示版本应带 +repair: %s", built.Version)
	}
}
