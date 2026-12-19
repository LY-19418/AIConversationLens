package skill_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/ai/skill"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func writeSkill(t *testing.T, dir, frontMatter, body string, withSchema bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	content := frontMatter + "\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	if withSchema {
		if err := os.WriteFile(filepath.Join(dir, "schema.json"), []byte(`{"type":"object"}`), 0o644); err != nil {
			t.Fatalf("write schema.json: %v", err)
		}
	}
}

const goodFrontMatter = `---
name: demo-skill
version: 1.0.0
schema_version: 1.0
max_input_messages: 40
max_input_runes: 12000
overlap_messages: 2
single_message_limit: 8000
---`

func TestLoadRealSkill(t *testing.T) {
	root, ok := skill.FindRoot(".")
	if !ok {
		t.Fatalf("找不到 skills 目录")
	}
	s, err := skill.Load(filepath.Join(root, "conversation-segmentation"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.Name != "conversation-segmentation" {
		t.Fatalf("name = %q", s.Name)
	}
	if s.Version != "1.2.0" {
		t.Fatalf("version = %q", s.Version)
	}
	if s.SchemaVersion != "1.0" {
		t.Fatalf("schema_version = %q", s.SchemaVersion)
	}
	if s.MaxInputMessages != 40 || s.MaxInputRunes != 12000 || s.OverlapMessages != 2 || s.SingleMessageLimit != 8000 {
		t.Fatalf("窗口参数未正确解析: %+v", s)
	}
	if !json.Valid(s.Schema) {
		t.Fatalf("schema.json 不是合法 JSON")
	}
	if !strings.Contains(s.Body, "问题拆分") {
		t.Fatalf("正文未加载")
	}
}

func TestLoadEnrichSkill(t *testing.T) {
	root, ok := skill.FindRoot(".")
	if !ok {
		t.Fatalf("找不到 skills 目录")
	}
	s, err := skill.Load(filepath.Join(root, "conversation-enrichment"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.Name != "conversation-enrichment" || s.Version != "1.0.0" || s.SchemaVersion != "1.0" {
		t.Fatalf("front-matter 不符: %+v", s)
	}
	if !json.Valid(s.Schema) || !strings.Contains(s.Body, "摘要") {
		t.Fatalf("enrich 技能正文或 schema 未加载")
	}
}

func TestLoadDuplicateDetectionSkill(t *testing.T) {
	root, ok := skill.FindRoot(".")
	if !ok {
		t.Fatalf("找不到 skills 目录")
	}
	s, err := skill.Load(filepath.Join(root, "duplicate-detection"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.Name != "duplicate-detection" || s.Version != "1.0.0" || s.SchemaVersion != "1.0" {
		t.Fatalf("front-matter 不符: %+v", s)
	}
	if !json.Valid(s.Schema) || !strings.Contains(s.Body, "归并") {
		t.Fatalf("match 技能正文或 schema 未加载")
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := skill.Load(t.TempDir())
	if !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("缺文件期望 40007，实际 %v", err)
	}
}

func TestLoadMissingSchema(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo-skill")
	writeSkill(t, dir, goodFrontMatter, "正文", false)
	_, err := skill.Load(dir)
	if !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("缺 schema 期望 40007，实际 %v", err)
	}
}

func TestBadFrontMatter(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{"没有开头 ---", "name: x\n---\n正文"},
		{"没有结束 ---", "---\nname: x\nversion: 1.0.0"},
		{"缺少 name", "---\nversion: 1.0.0\nschema_version: 1.0\n---\n正文"},
		{"版本格式错误", "---\nname: x\nversion: 1.0\nschema_version: 1.0\n---\n正文"},
		{"正文为空", "---\nname: x\nversion: 1.0.0\nschema_version: 1.0\n---\n"},
		{"参数非法", "---\nname: x\nversion: 1.0.0\nschema_version: 1.0\nmax_input_messages: 41\n---\n正文"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "demo")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(tc.content), 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}
			if err := os.WriteFile(filepath.Join(dir, "schema.json"), []byte(`{}`), 0o644); err != nil {
				t.Fatalf("write schema: %v", err)
			}
			_, err := skill.Load(dir)
			if !apperr.Is(err, apperr.CodeSkillMissing) {
				t.Fatalf("期望 40007，实际 %v", err)
			}
		})
	}
}

func TestRegistry(t *testing.T) {
	root, ok := skill.FindRoot(".")
	if !ok {
		t.Fatalf("找不到 skills 目录")
	}
	reg := skill.NewRegistry()
	if err := reg.Load(root); err != nil {
		t.Fatalf("Load: %v", err)
	}
	s, err := reg.MustGet("conversation-segmentation")
	if err != nil {
		t.Fatalf("MustGet: %v", err)
	}
	if s.Version == "" {
		t.Fatalf("技能版本为空")
	}
	names := reg.Names()
	if len(names) != 1 || names[0] != "conversation-segmentation" {
		t.Fatalf("Names = %v", names)
	}
	if _, err := reg.MustGet("missing"); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("缺技能期望 40007，实际 %v", err)
	}
	if err := skill.NewRegistry().Load(t.TempDir()); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("空目录期望 40007，实际 %v", err)
	}
}

func TestRegistryRegister(t *testing.T) {
	reg := skill.NewRegistry()
	if err := reg.Register(nil); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("nil 技能期望 40007，实际 %v", err)
	}
	if err := reg.Register(&skill.Skill{Name: "x", Version: "1.0.0"}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, ok := reg.Get("x"); !ok {
		t.Fatalf("未注册成功")
	}
}
