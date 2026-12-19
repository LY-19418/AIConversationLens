package model_test

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/model"
)

// 本用例对拍 GORM 模型的 UNIQUE KEY 声明与迁移 SQL 中的 DDL，防止再次漂移（R-06）。
// 只比较唯一键（索引名、列、列顺序）；普通索引不是本用例范围。
// 不需要数据库：只读 backend/migrations/*.up.sql 与模型反射结果。

var (
	createTableRe = regexp.MustCompile("(?i)^\\s*CREATE\\s+TABLE\\s+(?:IF\\s+NOT\\s+EXISTS\\s+)?`?([a-zA-Z0-9_]+)`?")
	uniqueKeyRe   = regexp.MustCompile("(?i)^\\s*UNIQUE\\s+KEY\\s+`?([a-zA-Z0-9_]+)`?\\s*\\((.*)\\)\\s*,?\\s*$")
	uniqueTagRe   = regexp.MustCompile(`uniqueIndex:([A-Za-z0-9_]+)(?:,priority:(\d+))?`)
)

// models 返回表名到模型实例的映射，覆盖 model.Tables() 的全部业务表。
func models() map[string]any {
	return map[string]any{
		"users":                model.User{},
		"platforms":            model.Platform{},
		"conversations":        model.Conversation{},
		"messages":             model.Message{},
		"questions":            model.Question{},
		"question_occurrences": model.QuestionOccurrence{},
		"categories":           model.Category{},
		"question_categories":  model.QuestionCategory{},
		"question_relations":   model.QuestionRelation{},
		"split_jobs":           model.SplitJob{},
		"sync_batches":         model.SyncBatch{},
		"question_merge_logs":  model.QuestionMergeLog{},
	}
}

// parseDDL 解析迁移文件中的 UNIQUE KEY，返回 表 -> 索引 -> 有序列。
func parseDDL(t *testing.T, dir string) map[string]map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.up.sql"))
	if err != nil {
		t.Fatalf("glob 迁移文件: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("未找到迁移文件: %s", dir)
	}
	sort.Strings(files)

	out := map[string]map[string][]string{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("读 %s: %v", file, err)
		}
		table := ""
		for _, line := range strings.Split(string(raw), "\n") {
			if m := createTableRe.FindStringSubmatch(line); m != nil {
				table = strings.ToLower(m[1])
				if table == "schema_migrations" { // 由 migrate 包维护，不属于业务模型
					table = ""
					continue
				}
				if out[table] == nil {
					out[table] = map[string][]string{}
				}
				continue
			}
			if table == "" {
				continue
			}
			if strings.HasPrefix(strings.TrimSpace(line), ")") { // 建表语句结束
				table = ""
				continue
			}
			m := uniqueKeyRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			out[table][m[1]] = parseColumns(m[2])
		}
	}
	return out
}

// parseColumns 拆分索引列并去掉反引号、前缀长度与排序方向。
func parseColumns(raw string) []string {
	parts := strings.Split(raw, ",")
	cols := make([]string, 0, len(parts))
	for _, p := range parts {
		c := strings.ToLower(strings.TrimSpace(p))
		c = strings.TrimSuffix(c, " desc")
		c = strings.TrimSuffix(c, " asc")
		if i := strings.Index(c, "("); i >= 0 {
			c = c[:i]
		}
		c = strings.Trim(c, "` ")
		if c != "" {
			cols = append(cols, c)
		}
	}
	return cols
}

// modelIndexes 从 gorm tag 提取唯一键，按 priority 排序（缺省 priority 视为 0，保持字段顺序）。
func modelIndexes(t *testing.T, value any) map[string][]string {
	t.Helper()
	type col struct {
		name     string
		priority int
		order    int
	}
	grouped := map[string][]col{}
	typ := reflect.TypeOf(value)
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := field.Tag.Get("gorm")
		if tag == "" {
			continue
		}
		for _, part := range strings.Split(tag, ";") {
			m := uniqueTagRe.FindStringSubmatch(part)
			if m == nil {
				continue
			}
			priority := 0
			if m[2] != "" {
				priority = atoi(m[2])
			}
			grouped[m[1]] = append(grouped[m[1]], col{name: columnOf(field), priority: priority, order: i})
		}
	}

	out := map[string][]string{}
	for name, cols := range grouped {
		sort.SliceStable(cols, func(a, b int) bool {
			if cols[a].priority != cols[b].priority {
				return cols[a].priority < cols[b].priority
			}
			return cols[a].order < cols[b].order
		})
		for _, c := range cols {
			out[name] = append(out[name], c.name)
		}
	}
	return out
}

// columnOf 取 gorm tag 的 column，缺省按 GORM 命名规则 snake_case。
func columnOf(field reflect.StructField) string {
	for _, part := range strings.Split(field.Tag.Get("gorm"), ";") {
		if strings.HasPrefix(part, "column:") {
			return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(part, "column:")))
		}
	}
	var b strings.Builder
	for i, r := range field.Name {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r + ('a' - 'A'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

// TestModelUniqueIndexesMatchMigrations 对拍模型与 DDL 的唯一键。
func TestModelUniqueIndexesMatchMigrations(t *testing.T) {
	ddl := parseDDL(t, filepath.Join("..", "..", "migrations"))
	reg := models()

	for _, table := range model.Tables() {
		if _, ok := reg[table]; !ok {
			t.Fatalf("模型注册表缺少业务表 %q", table)
		}
	}

	for table, ddlIndexes := range ddl {
		value, ok := reg[table]
		if !ok {
			t.Errorf("迁移中的表 %q 没有对应模型", table)
			continue
		}
		modelIdx := modelIndexes(t, value)

		for name, want := range ddlIndexes {
			got, ok := modelIdx[name]
			if !ok {
				t.Errorf("%s 缺少唯一键 %s(%s)：模型 tag 未声明", table, name, strings.Join(want, ", "))
				continue
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s 唯一键 %s 列不一致：DDL=(%s)，模型=(%s)",
					table, name, strings.Join(want, ", "), strings.Join(got, ", "))
			}
		}
		for name, got := range modelIdx {
			if _, ok := ddlIndexes[name]; !ok {
				t.Errorf("%s 模型声明了 DDL 中不存在的唯一键 %s(%s)", table, name, strings.Join(got, ", "))
			}
		}
	}
}
