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

func loadSkill(t *testing.T) *skill.Skill {
	t.Helper()
	root, ok := skill.FindRoot(".")
	if !ok {
		t.Fatalf("找不到 skills 目录")
	}
	s, err := skill.Load(filepath.Join(root, "conversation-segmentation"))
	if err != nil {
		t.Fatalf("加载技能: %v", err)
	}
	return s
}

func TestBuildSegmentation(t *testing.T) {
	s := loadSkill(t)
	req := ai.SplitRequest{
		ConversationTitle: "Gin 中间件",
		FromSeqNo:         10,
		Messages: []ai.Msg{
			{SeqNo: 10, Role: ai.RoleUser, Content: "Next 和 Abort 有什么区别？"},
			{SeqNo: 11, Role: ai.RoleAssistant, Content: "Next 交给后续处理器。"},
			{SeqNo: 12, Role: ai.RoleUser, Content: "那 Abort 呢？"},
		},
		TailContext: []ai.Msg{{SeqNo: 9, Role: ai.RoleAssistant, Content: "上一段回答"}},
		MaxSegments: 40,
	}

	built, err := prompt.BuildSegmentation(s.Body, s.Schema, req)
	if err != nil {
		t.Fatalf("BuildSegmentation: %v", err)
	}
	if built.Version != prompt.SegmentationVersion {
		t.Fatalf("version = %q", built.Version)
	}
	if !strings.Contains(built.System, "schema_version") || !strings.Contains(built.System, "start_seq_no") {
		t.Fatalf("system 提示缺少 schema 或规则")
	}
	if !strings.Contains(built.User, `"seq_no":10`) || !strings.Contains(built.User, "窗口范围：start_seq_no=10") {
		t.Fatalf("user 提示缺少窗口或消息: %s", built.User)
	}
	if !strings.Contains(built.User, "上一已确认片段") {
		t.Fatalf("user 提示缺少 TailContext")
	}
	for _, want := range []string{"新开一段", "同一工具链", "代码修订", "回到已经结束的旧主题", "不要把两个独立问题合成一段",
		"同一工具链/构建链的症状变化", "换到另一套做法或新机制层", "针对刚给出的回答细节", "正例：Python 装饰器", "反例：Vite 构建",
		"反例：Go 泛型约束", "留在新段内", "标题自检"} {
		if !strings.Contains(built.User, want) {
			t.Fatalf("user 提示缺少边界规则 %q", want)
		}
	}
	if !strings.Contains(built.System, "同一工具链") || !strings.Contains(built.System, "新的独立问题") ||
		!strings.Contains(built.System, "目标为准") || !strings.Contains(built.System, "换到另一套做法或新机制层") ||
		!strings.Contains(built.System, "正例（该切）") || !strings.Contains(built.System, "反例（不该切）") {
		t.Fatalf("system 技能正文缺少子话题边界规则")
	}
	if strings.Contains(built.User, `"platform"`) {
		t.Fatalf("提示词不应包含 platform 字段")
	}
}

func TestSegmentationVersionSync(t *testing.T) {
	s := loadSkill(t)
	if prompt.SegmentationVersion != "seg-1.2.0" {
		t.Fatalf("prompt 版本 = %q，期望 seg-1.2.0", prompt.SegmentationVersion)
	}
	if s.Version != "1.2.0" {
		t.Fatalf("skill 版本 = %q，期望 1.2.0", s.Version)
	}
}

func TestBuildSegmentationMissingSkill(t *testing.T) {
	s := loadSkill(t)
	req := ai.SplitRequest{Messages: []ai.Msg{{SeqNo: 0, Role: ai.RoleUser, Content: "q"}}}
	if _, err := prompt.BuildSegmentation("", s.Schema, req); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("空技能正文期望 40007，实际 %v", err)
	}
	if _, err := prompt.BuildSegmentation(s.Body, []byte("{not json"), req); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("非法 schema 期望 40007，实际 %v", err)
	}
}

func TestBuildRepair(t *testing.T) {
	built := prompt.BuildRepair(`{"segments":[]}`, "segments 不能为空")
	if !strings.Contains(built.User, "segments 不能为空") || !strings.Contains(built.User, `{"segments":[]}`) {
		t.Fatalf("修复提示不完整: %s", built.User)
	}
	if !strings.HasSuffix(built.Version, "+repair") {
		t.Fatalf("修复提示版本应带 +repair: %s", built.Version)
	}
}
