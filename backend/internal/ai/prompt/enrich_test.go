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

func loadEnrichSkill(t *testing.T) *skill.Skill {
	t.Helper()
	root, ok := skill.FindRoot(".")
	if !ok {
		t.Fatalf("找不到 skills 目录")
	}
	s, err := skill.Load(filepath.Join(root, "conversation-enrichment"))
	if err != nil {
		t.Fatalf("加载 enrich 技能: %v", err)
	}
	return s
}

func TestBuildEnrich(t *testing.T) {
	s := loadEnrichSkill(t)
	req := ai.PipelineRequest{
		Segments: []ai.SegmentView{{
			Segment:      ai.Segment{StartSeqNo: 0, EndSeqNo: 2, TitleHint: "Go 泛型类型约束"},
			QuestionText: "Go 泛型里 comparable 和 any 有什么区别？",
			AnswerText:   "any 不保证可比较。",
		}},
		CategoryTree: []ai.CategoryNode{
			{ID: 1, Name: "编程开发", Level: 1},
			{ID: 10, Name: "Go", ParentID: 1, Level: 2},
			{ID: 9, Name: "未分类", Level: 1, IsSystem: true},
		},
		Budget: ai.Budget{MaxNewCategories: 3, UsedToday: 1},
	}

	built, err := prompt.BuildEnrich(s.Body, s.Schema, req)
	if err != nil {
		t.Fatalf("BuildEnrich: %v", err)
	}
	if built.Version != prompt.EnrichVersion {
		t.Fatalf("version = %q", built.Version)
	}
	if !strings.Contains(built.System, "schema_version") || !strings.Contains(built.System, "category_ids") {
		t.Fatalf("system 提示缺少 schema 或规则")
	}
	for _, want := range []string{"目录树", "id=10", "name=Go", "new_categories 预算：本次最多 2 个", "[片段 0]", "comparable"} {
		if !strings.Contains(built.User, want) {
			t.Fatalf("user 提示缺少 %q:\n%s", want, built.User)
		}
	}
	if strings.Contains(built.User, "platform") {
		t.Fatalf("提示词不应包含 platform 字段")
	}
}

func TestBuildEnrichMissingSkill(t *testing.T) {
	s := loadEnrichSkill(t)
	req := ai.PipelineRequest{Segments: []ai.SegmentView{{QuestionText: "q"}}}
	if _, err := prompt.BuildEnrich("", s.Schema, req); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("空技能正文期望 40007，实际 %v", err)
	}
	if _, err := prompt.BuildEnrich(s.Body, []byte("{broken"), req); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("非法 schema 期望 40007，实际 %v", err)
	}
}
