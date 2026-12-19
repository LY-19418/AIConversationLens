// Package skill 加载 skills/ 下的技能配置。
//
// SKILL.md 的 front-matter 只支持扁平的 key: value，不引入 YAML 依赖；
// 缺少 SKILL.md 或 schema.json 一律返回 40007（CodeSkillMissing）。
package skill

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// Skill 是一个已加载的技能。
type Skill struct {
	Name               string
	Version            string
	SchemaVersion      string
	MaxInputMessages   int
	MaxInputRunes      int
	OverlapMessages    int
	SingleMessageLimit int
	Meta               map[string]string
	Body               string
	Schema             json.RawMessage
	Dir                string
}

var (
	namePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,63}$`)
	versionFilter = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$`)
)

// Load 读取 dir 下的 SKILL.md 与 schema.json。
func Load(dir string) (*Skill, error) {
	mdPath := filepath.Join(dir, "SKILL.md")
	raw, err := os.ReadFile(mdPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, missing("SKILL.md", mdPath)
		}
		return nil, apperr.New(apperr.CodeSkillMissing).WithCause(err)
	}

	meta, body, err := parseFrontMatter(string(raw))
	if err != nil {
		return nil, err
	}

	s := &Skill{
		Meta:   meta,
		Body:   strings.TrimSpace(body),
		Dir:    dir,
		Schema: nil,
	}
	s.Name = strings.TrimSpace(meta["name"])
	s.Version = strings.TrimSpace(meta["version"])
	s.SchemaVersion = strings.TrimSpace(meta["schema_version"])

	if s.Name == "" {
		return nil, badMeta(mdPath, "缺少 front-matter: name")
	}
	if !namePattern.MatchString(s.Name) {
		return nil, badMeta(mdPath, "name 只允许小写字母、数字与连字符")
	}
	if s.Version == "" {
		return nil, badMeta(mdPath, "缺少 front-matter: version")
	}
	if !versionFilter.MatchString(s.Version) {
		return nil, badMeta(mdPath, "version 必须是 x.y.z 形式")
	}
	if s.SchemaVersion == "" {
		return nil, badMeta(mdPath, "缺少 front-matter: schema_version")
	}
	if s.Body == "" {
		return nil, badMeta(mdPath, "SKILL.md 正文为空")
	}

	if s.MaxInputMessages, err = intMeta(meta, "max_input_messages", 40); err != nil {
		return nil, badMeta(mdPath, err.Error())
	}
	if s.MaxInputRunes, err = intMeta(meta, "max_input_runes", 12000); err != nil {
		return nil, badMeta(mdPath, err.Error())
	}
	if s.OverlapMessages, err = intMeta(meta, "overlap_messages", 2); err != nil {
		return nil, badMeta(mdPath, err.Error())
	}
	if s.SingleMessageLimit, err = intMeta(meta, "single_message_limit", 8000); err != nil {
		return nil, badMeta(mdPath, err.Error())
	}
	if s.MaxInputMessages < 1 || s.MaxInputMessages > 40 {
		return nil, badMeta(mdPath, "max_input_messages 必须在 1~40")
	}

	schemaPath := filepath.Join(dir, "schema.json")
	schemaRaw, err := os.ReadFile(schemaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, missing("schema.json", schemaPath)
		}
		return nil, apperr.New(apperr.CodeSkillMissing).WithCause(err)
	}
	if !json.Valid(schemaRaw) {
		return nil, missing("合法的 schema.json", schemaPath)
	}
	s.Schema = json.RawMessage(schemaRaw)

	return s, nil
}

// parseFrontMatter 解析 --- 包裹的扁平 key: value。
func parseFrontMatter(text string) (map[string]string, string, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, "", apperr.NewDetail(apperr.CodeSkillMissing, "front-matter", "文件必须以 --- 开头")
	}

	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, "", apperr.NewDetail(apperr.CodeSkillMissing, "front-matter", "缺少结束的 ---")
	}

	meta := make(map[string]string, end-1)
	for i := 1; i < end; i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			return nil, "", apperr.NewDetail(apperr.CodeSkillMissing, "front-matter", "只支持 key: value 形式")
		}
		key := strings.TrimSpace(line[:colon])
		value := strings.TrimSpace(line[colon+1:])
		value = strings.Trim(value, `"'`)
		if key == "" {
			return nil, "", apperr.NewDetail(apperr.CodeSkillMissing, "front-matter", "key 不能为空")
		}
		meta[key] = value
	}

	body := strings.Join(lines[end+1:], "\n")
	return meta, body, nil
}

func intMeta(meta map[string]string, key string, fallback int) (int, error) {
	raw, ok := meta[key]
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return 0, errors.New(key + " 必须是正整数")
	}
	return n, nil
}

func missing(what, path string) *apperr.Error {
	return apperr.NewDetail(apperr.CodeSkillMissing, "skill", "缺少 "+what+"："+path)
}

func badMeta(path, reason string) *apperr.Error {
	return apperr.NewDetail(apperr.CodeSkillMissing, "front-matter", path+"："+reason)
}
