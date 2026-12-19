// Command migrate 执行 backend/migrations 下的 *.up.sql，并核对 12 张业务表与种子。
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"sort"

	"github.com/ai-conversation-lens/backend/internal/config"
	"github.com/ai-conversation-lens/backend/internal/db"
	"github.com/ai-conversation-lens/backend/internal/migrate"
	"github.com/ai-conversation-lens/backend/internal/model"
)

func main() {
	configPath := flag.String("config", "", "配置文件路径")
	dir := flag.String("dir", "", "迁移目录（默认取配置 migrate.dir）")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("配置加载失败: %v", err)
	}
	migrateDir := cfg.Migrate.Dir
	if *dir != "" {
		migrateDir = *dir
	}

	if err := db.EnsureDatabase(cfg.DB); err != nil {
		log.Fatalf("建库失败: %v", err)
	}

	gdb, err := db.Open(cfg.DB)
	if err != nil {
		log.Fatalf("连接数据库失败: %v", err)
	}

	plan, err := migrate.Run(gdb, migrateDir)
	if err != nil {
		log.Fatalf("迁移失败: %v", err)
	}

	fmt.Printf("applied=%d skipped=%d\n", len(plan.Applied), len(plan.Skipped))
	for _, f := range plan.Applied {
		fmt.Printf("  applied %s\n", f.Name)
	}
	for _, f := range plan.Skipped {
		fmt.Printf("  skipped %s\n", f.Name)
	}

	// 核对：12 张业务表 + schema_migrations，种子计数 1/3/9。
	var tables []string
	if err := gdb.Raw("SHOW TABLES").Scan(&tables).Error; err != nil {
		log.Fatalf("读取表清单失败: %v", err)
	}
	sort.Strings(tables)
	fmt.Printf("tables=%d\n", len(tables))
	for _, t := range tables {
		fmt.Printf("  %s\n", t)
	}

	missing := make([]string, 0)
	have := make(map[string]struct{}, len(tables))
	for _, t := range tables {
		have[t] = struct{}{}
	}
	for _, t := range model.Tables() {
		if _, ok := have[t]; !ok {
			missing = append(missing, t)
		}
	}
	if len(missing) > 0 {
		log.Fatalf("缺少业务表: %v", missing)
	}

	count := func(table string) int64 {
		var n int64
		if err := gdb.Table(table).Count(&n).Error; err != nil {
			log.Fatalf("统计 %s 失败: %v", table, err)
		}
		return n
	}
	users, platforms, categories := count("users"), count("platforms"), count("categories")
	fmt.Printf("seed users=%d platforms=%d categories=%d\n", users, platforms, categories)
	if users < 1 || platforms < 3 || categories < 9 {
		log.Fatalf("种子数量不符合预期（期望 >=1/3/9）")
	}

	current, expected, ok, err := migrate.Status(gdb, migrateDir)
	if err != nil {
		log.Fatalf("读取迁移状态失败: %v", err)
	}
	fmt.Printf("migration current=%s expected=%s up_to_date=%v\n", current, expected, ok)
	if !ok {
		os.Exit(1)
	}
}
