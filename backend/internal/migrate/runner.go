// Package migrate 执行 backend/migrations/*.up.sql，并用 schema_migrations 记录版本。
//
// 约定（docs/08 §5）：按文件名升序串行执行；每支迁移只记录一次；
// 重复执行幂等；已应用文件的校验和变化会报错，避免静默漂移。
package migrate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gorm.io/gorm"
)

const schemaMigrationsTable = "schema_migrations"

// File 是一支迁移文件。
type File struct {
	Version  string
	Name     string
	Path     string
	Checksum string
	SQL      string
}

// Applied 是 schema_migrations 的一行。
type Applied struct {
	Version   string `gorm:"column:version;primaryKey" json:"version"`
	AppliedAt string `gorm:"column:applied_at" json:"applied_at"`
	Checksum  string `gorm:"column:checksum" json:"checksum"`
}

// TableName 返回表名。
func (Applied) TableName() string { return schemaMigrationsTable }

// Plan 是一次迁移的执行计划与结果。
type Plan struct {
	Applied []File
	Skipped []File
}

// Load 读取目录下的 *.up.sql，按文件名升序返回。
func Load(dir string) ([]File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("migrate: 读取目录 %s: %w", dir, err)
	}
	files := make([]File, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		version := strings.SplitN(name, "_", 2)[0]
		path := filepath.Join(dir, name)
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("migrate: 读取 %s: %w", name, err)
		}
		sum := sha256.Sum256(body)
		files = append(files, File{
			Version:  version,
			Name:     name,
			Path:     path,
			Checksum: hex.EncodeToString(sum[:]),
			SQL:      string(body),
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, nil
}

// Run 执行尚未应用的迁移。返回本次执行了哪些、跳过了哪些。
func Run(gdb *gorm.DB, dir string) (Plan, error) {
	var plan Plan
	files, err := Load(dir)
	if err != nil {
		return plan, err
	}
	if err := ensureTable(gdb); err != nil {
		return plan, err
	}

	applied, err := appliedMap(gdb)
	if err != nil {
		return plan, err
	}

	for _, f := range files {
		if prev, ok := applied[f.Version]; ok {
			if prev != "" && prev != f.Checksum {
				return plan, fmt.Errorf("migrate: %s 已应用但内容已变化（校验和不一致）", f.Name)
			}
			plan.Skipped = append(plan.Skipped, f)
			continue
		}
		if err := applyFile(gdb, f); err != nil {
			return plan, err
		}
		plan.Applied = append(plan.Applied, f)
	}
	return plan, nil
}

func ensureTable(gdb *gorm.DB) error {
	stmt := "CREATE TABLE IF NOT EXISTS " + schemaMigrationsTable + ` (
		version    VARCHAR(64) NOT NULL,
		applied_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
		checksum   CHAR(64)    NOT NULL,
		PRIMARY KEY (version)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='迁移版本记录'`
	if err := gdb.Exec(stmt).Error; err != nil {
		return fmt.Errorf("migrate: 创建 schema_migrations: %w", err)
	}
	return nil
}

func appliedMap(gdb *gorm.DB) (map[string]string, error) {
	type row struct {
		Version  string
		Checksum string
	}
	var rows []row
	if err := gdb.Table(schemaMigrationsTable).Select("version, checksum").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("migrate: 读取 schema_migrations: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Version] = r.Checksum
	}
	return out, nil
}

func applyFile(gdb *gorm.DB, f File) error {
	statements := SplitStatements(f.SQL)
	if len(statements) == 0 {
		return fmt.Errorf("migrate: %s 没有可执行语句", f.Name)
	}

	err := gdb.Transaction(func(tx *gorm.DB) error {
		for _, stmt := range statements {
			if err := tx.Exec(stmt).Error; err != nil {
				return fmt.Errorf("migrate: %s 执行失败: %w", f.Name, err)
			}
		}
		return tx.Exec(
			"INSERT INTO "+schemaMigrationsTable+" (version, applied_at, checksum) VALUES (?, UTC_TIMESTAMP(3), ?)",
			f.Version, f.Checksum,
		).Error
	})
	if err != nil {
		return err
	}
	return nil
}

// Status 返回已应用的最大版本、迁移文件中的最大版本与是否一致。
func Status(gdb *gorm.DB, dir string) (current string, expected string, upToDate bool, err error) {
	files, loadErr := Load(dir)
	if loadErr == nil && len(files) > 0 {
		expected = files[len(files)-1].Version
	}

	var versions []string
	if gdb != nil {
		if err = gdb.Table(schemaMigrationsTable).Order("version ASC").Pluck("version", &versions).Error; err != nil {
			err = nil // 表还不存在时视为未迁移
			versions = nil
		}
	}
	if len(versions) > 0 {
		current = versions[len(versions)-1]
	}
	upToDate = expected != "" && current == expected
	if loadErr != nil && !os.IsNotExist(loadErr) {
		return current, expected, upToDate, loadErr
	}
	return current, expected, upToDate, nil
}

// SplitStatements 按分号切分 SQL，尊重单引号、双引号、反引号与 -- 行注释。
func SplitStatements(sql string) []string {
	var out []string
	var b strings.Builder
	var quote byte
	inLineComment := false

	flush := func() {
		stmt := strings.TrimSpace(b.String())
		if stmt != "" {
			out = append(out, stmt)
		}
		b.Reset()
	}

	for i := 0; i < len(sql); i++ {
		c := sql[i]
		if inLineComment {
			if c == '\n' {
				inLineComment = false
				b.WriteByte(c)
			}
			continue
		}
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && quote != '`' && i+1 < len(sql) {
				i++
				b.WriteByte(sql[i])
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
			b.WriteByte(c)
		case '-':
			if i+1 < len(sql) && sql[i+1] == '-' {
				inLineComment = true
				i++
			} else {
				b.WriteByte(c)
			}
		case '#':
			inLineComment = true
		case ';':
			flush()
		default:
			b.WriteByte(c)
		}
	}
	flush()
	return out
}
