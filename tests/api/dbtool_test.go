// 数据库辅助工具：仅供 Q2-02 闭环用例与清理使用。
//
// 设计说明：
//   - 主用例仍然只走 HTTP，不 import 后端代码；
//   - 闭环用例需要「等 worker 把 job 处理完」与「按前缀清理会话/问题/片段/job」，
//     这两件事在 M1 还没有对应的 HTTP 接口（A-07/A-17~A-19 未实现），
//     因此通过本机 mysql 客户端做只读查询与清理。
//   - 找不到 mysql 客户端时：依赖它的用例 t.Skip 并写明原因，不伪装通过。
package api_test

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// 默认值与 AGENTS.md 第三节一致：项目本地实例 127.0.0.1:3307/ai_lens_dev，root 空密码。
const (
	defaultMySQLBin = `D:\builder\MySQL80\bin\mysql.exe`
	defaultDBHost   = "127.0.0.1"
	defaultDBPort   = "3307"
	defaultDBName   = "ai_lens_dev"
	defaultDBUser   = "root"
)

func mysqlBin() string {
	if v := strings.TrimSpace(os.Getenv("AILENS_MYSQL_BIN")); v != "" {
		return v
	}
	if _, err := os.Stat(defaultMySQLBin); err == nil {
		return defaultMySQLBin
	}
	return ""
}

func dbEnv(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

// mysqlArgs 返回客户端参数；密码为空时不传 -p。
func mysqlArgs() []string {
	args := []string{
		"-h", dbEnv("AILENS_DB_HOST", defaultDBHost),
		"-P", dbEnv("AILENS_DB_PORT", defaultDBPort),
		"-u", dbEnv("AILENS_DB_USER", defaultDBUser),
	}
	if pw := os.Getenv("AILENS_DB_PASSWORD"); pw != "" {
		args = append(args, "-p"+pw)
	}
	args = append(args,
		"-D", dbEnv("AILENS_DB_NAME", defaultDBName),
		"--default-character-set=utf8mb4",
		"-N", "-B",
	)
	return args
}

// requireMySQL 在用例开始处调用：没有客户端就 skip，并说明用途。
func requireMySQL(t *testing.T) string {
	t.Helper()
	bin := mysqlBin()
	if bin == "" {
		t.Skipf("未找到 mysql 客户端（可用 AILENS_MYSQL_BIN 指定），跳过需要直连 3307 的闭环/清理步骤")
	}
	return bin
}

// sqlExec 执行一组语句；出错直接 Fatal。用于用例自己的数据准备与清理。
func sqlExec(t *testing.T, stmts ...string) {
	t.Helper()
	bin := requireMySQL(t)
	args := append(mysqlArgs(), "-e", strings.Join(stmts, "; "))
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("执行 SQL 失败：%v；输出=%s", err, strings.TrimSpace(string(out)))
	}
}

// sqlExecBestEffort 用于 t.Cleanup：失败只记日志，不覆盖原用例的失败原因。
func sqlExecBestEffort(t *testing.T, stmts ...string) {
	t.Helper()
	bin := mysqlBin()
	if bin == "" {
		t.Logf("清理跳过：未找到 mysql 客户端；请按 tests/README.md §5 手工清理")
		return
	}
	args := append(mysqlArgs(), "-e", strings.Join(stmts, "; "))
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		t.Logf("清理 SQL 失败：%v；输出=%s", err, strings.TrimSpace(string(out)))
	}
}

// sqlScalar 返回单行单列字符串；查询失败或无行时返回空串。
func sqlScalar(t *testing.T, query string) string {
	t.Helper()
	bin := mysqlBin()
	if bin == "" {
		return ""
	}
	args := append(mysqlArgs(), "-e", query)
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		t.Logf("查询失败：%v；输出=%s", err, strings.TrimSpace(string(out)))
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 {
		return ""
	}
	return strings.TrimSpace(lines[0])
}

// sqlCount 返回整数计数；查询失败返回 -1，便于用例区分「0」与「没查到」。
func sqlCount(t *testing.T, query string) int {
	t.Helper()
	raw := sqlScalar(t, query)
	if raw == "" {
		return -1
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		t.Logf("计数结果无法解析：%q", raw)
		return -1
	}
	return n
}

// cleanupConversationByID 按会话 id 清理派生数据；问题通过片段反查，避免依赖调用方收集 id。
// 顺序：归并日志 → 目录关联 → 问题 → 片段 → job → 幂等批 → 消息 → 会话。
// 归并日志（question_merge_logs）无外键，Q3-01 起按本会话片段的 occurrence_id 一并清理自己产生的审计行。
func cleanupConversationByID(t *testing.T, conversationID uint64) {
	t.Helper()
	if conversationID == 0 {
		return
	}
	id := strconv.FormatUint(conversationID, 10)
	sqlExecBestEffort(t,
		"DELETE FROM question_merge_logs WHERE occurrence_id IN (SELECT id FROM question_occurrences WHERE conversation_id = "+id+")",
		"DELETE qc FROM question_categories qc JOIN question_occurrences o ON o.question_id = qc.question_id WHERE o.conversation_id = "+id,
		"DELETE FROM questions WHERE id IN (SELECT question_id FROM question_occurrences WHERE conversation_id = "+id+")",
		"DELETE FROM question_occurrences WHERE conversation_id = "+id,
		"DELETE FROM split_jobs WHERE conversation_id = "+id,
		"DELETE FROM sync_batches WHERE conversation_id = "+id,
		"DELETE FROM messages WHERE conversation_id = "+id,
		"DELETE FROM conversations WHERE id = "+id,
	)
}

// cleanupConversationData 在 cleanupConversationByID 之前先处理显式列出的问题 id，
// 覆盖「片段已被删、问题还在」的用例（如 A-12 30013 探针），并清掉涉及这些问题 id 的归并日志。
func cleanupConversationData(t *testing.T, conversationID uint64, questionIDs []uint64) {
	t.Helper()
	if len(questionIDs) > 0 {
		ids := make([]string, 0, len(questionIDs))
		for _, q := range questionIDs {
			ids = append(ids, strconv.FormatUint(q, 10))
		}
		list := strings.Join(ids, ",")
		sqlExecBestEffort(t,
			"DELETE FROM question_merge_logs WHERE from_question_id IN ("+list+") OR to_question_id IN ("+list+")",
			"DELETE FROM question_categories WHERE question_id IN ("+list+")",
			"DELETE FROM questions WHERE id IN ("+list+")",
		)
	}
	cleanupConversationByID(t, conversationID)
}
