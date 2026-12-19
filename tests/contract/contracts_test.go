// Package contract 校验 contracts/ 样例的形状与 docs/03 4.4 的状态矩阵。
//
// 这些用例完全离线：只读 JSON 文件，不访问服务。它们的作用是让
// "接口样例" 与 "黑盒断言" 使用同一份事实来源，避免测试自己编字段。
package contract_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const contractsDir = "../../contracts"

// load 读取并解析一个样例文件。
func load(t *testing.T, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(contractsDir, name))
	if err != nil {
		t.Fatalf("读取 %s：%v", name, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("解析 %s：%v", name, err)
	}
	return out
}

func obj(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("缺少字段 %q；实际键=%v", key, keys(m))
	}
	o, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("字段 %q 不是对象：%T", key, v)
	}
	return o
}

func arr(t *testing.T, m map[string]any, key string) []any {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("缺少字段 %q；实际键=%v", key, keys(m))
	}
	a, ok := v.([]any)
	if !ok {
		t.Fatalf("字段 %q 不是数组：%T（null 也不行）", key, v)
	}
	return a
}

func num(t *testing.T, m map[string]any, key string) float64 {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("缺少字段 %q", key)
	}
	f, ok := v.(float64)
	if !ok {
		t.Fatalf("字段 %q 不是数字：%T", key, v)
	}
	return f
}

func str(t *testing.T, m map[string]any, key string) string {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("缺少字段 %q", key)
	}
	s, ok := v.(string)
	if !ok {
		t.Fatalf("字段 %q 不是字符串：%T", key, v)
	}
	return s
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestContractFilesParse 确保每个样例都是合法 JSON；响应样例还必须是完整包裹。
// 请求样例（*.request.json）与查询参数样例（*.query.json）不是包裹，由各自的用例校验。
func TestContractFilesParse(t *testing.T) {
	entries, err := os.ReadDir(contractsDir)
	if err != nil {
		t.Fatalf("读取 contracts：%v", err)
	}
	count, envelopes := 0, 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		count++
		name := e.Name()
		if !strings.Contains(name, ".response.") {
			// 只验证可解析，不按包裹断言。
			t.Run(name, func(t *testing.T) {
				_ = load(t, name)
			})
			continue
		}
		envelopes++
		t.Run(name, func(t *testing.T) {
			env := load(t, e.Name())
			if _, ok := env["code"]; !ok {
				t.Fatalf("缺少 code")
			}
			if str(t, env, "request_id") == "" {
				t.Fatalf("request_id 为空")
			}
			if str(t, env, "message") == "" {
				t.Fatalf("message 为空（4.1.1 规定必含）")
			}
			code := num(t, env, "code")
			data, hasData := env["data"]
			if !hasData {
				t.Fatalf("缺少 data（失败时为 null，也不能省略）")
			}
			if code != 0 {
				if data != nil {
					t.Fatalf("失败响应 data 必须为 null，实际 %T", data)
				}
				return
			}
			if _, ok := data.(map[string]any); !ok {
				t.Fatalf("成功响应 data 必须是对象，实际 %T", data)
			}
		})
	}
	if count == 0 {
		t.Fatalf("contracts 目录没有 JSON 样例")
	}
	if envelopes == 0 {
		t.Fatalf("contracts 目录没有响应样例")
	}
}

// TestA01AndA02 校验健康检查样例。
func TestA01AndA02(t *testing.T) {
	live := load(t, "a01-health.response.json")
	if num(t, live, "code") != 0 {
		t.Fatalf("A-01 code=%v，期望 0", live["code"])
	}
	liveData := obj(t, live, "data")
	if str(t, liveData, "status") != "ok" {
		t.Fatalf("A-01 data.status=%q，期望 ok", liveData["status"])
	}
	if _, hasDB := liveData["db"]; hasDB {
		t.Fatalf("A-01 不查 DB，不应返回 db 字段")
	}

	ready := load(t, "a02-health-ready.response.json")
	readyData := obj(t, ready, "data")
	if str(t, readyData, "status") != "ready" {
		t.Fatalf("A-02 ready.status=%q", readyData["status"])
	}
	if str(t, readyData, "db") != "up" {
		t.Fatalf("A-02 ready.db=%q", readyData["db"])
	}
	if !regexp.MustCompile(`^\d{4}$`).MatchString(str(t, readyData, "migration")) {
		t.Fatalf("A-02 migration=%q，期望 4 位版本号", readyData["migration"])
	}

	notReady := load(t, "a02-health-not-ready.response.json")
	if num(t, notReady, "code") != 50003 {
		t.Fatalf("A-02 not_ready code=%v，期望 50003", notReady["code"])
	}
	if notReady["data"] != nil {
		t.Fatalf("A-02 not_ready data 必须为 null")
	}
}

// TestA03RequestSamples 校验请求样例的必填字段与批次约束。
func TestA03RequestSamples(t *testing.T) {
	for _, name := range []string{"a03-sync.request.inserted.json", "a03-sync.request.incremental.json", "a03-sync.request.rejected.json"} {
		t.Run(name, func(t *testing.T) {
			req := load(t, name)
			if str(t, req, "client_version") == "" || str(t, req, "adapter_version") == "" {
				t.Fatalf("client_version/adapter_version 不能为空")
			}
			if str(t, req, "collected_at") == "" {
				t.Fatalf("collected_at 不能为空")
			}
			conv := obj(t, req, "conversation")
			platform := str(t, conv, "platform")
			switch platform {
			case "deepseek", "doubao", "kimi":
			default:
				t.Fatalf("platform=%q 不在字典内", platform)
			}
			if str(t, conv, "platform_conversation_id") == "" {
				t.Fatalf("platform_conversation_id 不能为空")
			}
			msgs := arr(t, req, "messages")
			if len(msgs) == 0 {
				t.Fatalf("messages 为空（样例应覆盖至少一条）")
			}
			if len(msgs) > 500 {
				t.Fatalf("messages=%d，超过 500 上限", len(msgs))
			}
			prev := -1.0
			for i, raw := range msgs {
				m, ok := raw.(map[string]any)
				if !ok {
					t.Fatalf("messages[%d] 不是对象", i)
				}
				idx := num(t, m, "client_index")
				if idx <= prev {
					t.Fatalf("messages[%d].client_index=%v 未严格递增", i, idx)
				}
				prev = idx
				role := str(t, m, "role")
				if role != "user" && role != "assistant" && role != "system" {
					t.Fatalf("messages[%d].role=%q", i, role)
				}
				if str(t, m, "content") == "" {
					t.Fatalf("messages[%d].content 为空", i)
				}
				if str(t, m, "collected_at") == "" {
					t.Fatalf("messages[%d].collected_at 为空", i)
				}
			}
			if opts, ok := req["options"].(map[string]any); ok {
				if v, ok := opts["base_seq_no"]; ok && v != nil {
					if num(t, opts, "base_seq_no") < -1 {
						t.Fatalf("options.base_seq_no=%v < -1", v)
					}
				}
			}
		})
	}
}

// TestA03StateMatrix 校验 4.4.6 / 4.4.7 的状态矩阵在样例里被完整表达。
func TestA03StateMatrix(t *testing.T) {
	t.Run("inserted", func(t *testing.T) {
		env := load(t, "a03-sync.response.inserted.json")
		data := obj(t, env, "data")
		if obj(t, data, "conversation")["sync_state"] != "synced" {
			t.Fatalf("sync_state 应为 synced")
		}
		batch := obj(t, data, "batch")
		results := arr(t, data, "results")
		if float64(len(results)) != num(t, batch, "inserted") {
			t.Fatalf("results=%d 与 inserted=%v 不一致", len(results), batch["inserted"])
		}
		for i, raw := range results {
			r := raw.(map[string]any)
			if r["status"] != "inserted" {
				t.Fatalf("results[%d].status=%v", i, r["status"])
			}
			if r["seq_no"] == nil || r["message_id"] == nil {
				t.Fatalf("results[%d] 的 seq_no/message_id 不能为 null", i)
			}
		}
		if obj(t, data, "split_job")["status"] != "queued" {
			t.Fatalf("split_job.status 应为 queued")
		}
	})

	t.Run("unchanged", func(t *testing.T) {
		env := load(t, "a03-sync.response.unchanged.json")
		data := obj(t, env, "data")
		batch := obj(t, data, "batch")
		if num(t, batch, "inserted") != 0 || num(t, batch, "unchanged") == 0 {
			t.Fatalf("unchanged 样例计数不合法：%v", batch)
		}
		if results := arr(t, data, "results"); len(results) != 0 {
			t.Fatalf("全为 unchanged 时 results 必须为空数组，实际 %d 条", len(results))
		}
		if data["split_job"] != nil {
			t.Fatalf("无新增时 split_job 应为 null")
		}
	})

	t.Run("partial", func(t *testing.T) {
		env := load(t, "a03-sync.response.partial.json")
		data := obj(t, env, "data")
		if obj(t, data, "conversation")["sync_state"] != "partial" {
			t.Fatalf("sync_state 应为 partial")
		}
		batch := obj(t, data, "batch")
		if num(t, batch, "inserted") == 0 || num(t, batch, "rejected") == 0 {
			t.Fatalf("partial 必须同时有 inserted 与 rejected：%v", batch)
		}
		assertRejectedShape(t, data)
	})

	t.Run("rejected", func(t *testing.T) {
		env := load(t, "a03-sync.response.rejected.json")
		data := obj(t, env, "data")
		if obj(t, data, "conversation")["sync_state"] != "failed" {
			t.Fatalf("全部拒绝时 sync_state 应为 failed")
		}
		if obj(t, data, "cursor")["max_seq_no"].(float64) != -1 {
			t.Fatalf("全部拒绝时 max_seq_no 应为 -1")
		}
		batch := obj(t, data, "batch")
		if num(t, batch, "inserted") != 0 {
			t.Fatalf("全部拒绝时 inserted 应为 0")
		}
		assertRejectedShape(t, data)
	})

	t.Run("replay", func(t *testing.T) {
		env := load(t, "a03-sync.response.replay.json")
		data := obj(t, env, "data")
		if data["idempotent_replay"] != true {
			t.Fatalf("重放样例必须 idempotent_replay=true")
		}
	})
}

// assertRejectedShape 断言 rejected 条目的字段为显式 null（不是缺省）。
func assertRejectedShape(t *testing.T, data map[string]any) {
	t.Helper()
	found := false
	for i, raw := range arr(t, data, "results") {
		r, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("results[%d] 不是对象", i)
		}
		if r["status"] != "rejected" {
			continue
		}
		found = true
		for _, field := range []string{"message_id", "seq_no"} {
			v, exists := r[field]
			if !exists {
				t.Fatalf("results[%d] 缺少 %q 键，契约要求显式 null", i, field)
			}
			if v != nil {
				t.Fatalf("results[%d].%s=%v，期望 null", i, field, v)
			}
		}
		if _, ok := r["error_code"]; !ok {
			t.Fatalf("results[%d] 缺少 error_code", i)
		}
		if _, ok := r["error_message"]; !ok {
			t.Fatalf("results[%d] 缺少 error_message", i)
		}
	}
	if !found {
		t.Fatalf("样例里没有 rejected 条目，无法校验该分支")
	}
}

// assertKeySet 校验对象键集合恰好等于 want（忽略顺序）。
func assertKeySet(t *testing.T, label string, m map[string]any, want ...string) {
	t.Helper()
	got := append([]string(nil), keys(m)...)
	sort.Strings(got)
	w := append([]string(nil), want...)
	sort.Strings(w)
	if strings.Join(got, ",") != strings.Join(w, ",") {
		t.Fatalf("%s 字段集合不一致：\n got=%v\nwant=%v", label, got, w)
	}
}

// TestQ301SamplesShape 校验 Q3-01 涉及的 contracts：a08 summary 五键、a17~a20 与 a22/a23 样例字段集合。
func TestQ301SamplesShape(t *testing.T) {
	jobKeys := []string{
		"id", "conversation_id", "job_type", "status", "attempt", "max_attempts", "from_seq_no", "to_seq_no",
		"error_code", "error_message", "provider", "model", "prompt_version", "skill_version", "stats",
		"created_at", "started_at", "finished_at", "duration_ms", "can_retry",
	}

	t.Run("a08 summary 五键且分项和等于 total", func(t *testing.T) {
		data := obj(t, load(t, "a08-questions.response.json"), "data")
		summary := obj(t, data, "summary")
		assertKeySet(t, "a08 data.summary", summary, "total", "processing", "ready", "needs_retry", "incomplete")
		sum := num(t, summary, "processing") + num(t, summary, "ready") + num(t, summary, "needs_retry") + num(t, summary, "incomplete")
		if sum != num(t, summary, "total") {
			t.Fatalf("a08 样例 summary 分项之和=%v ≠ total=%v", sum, summary["total"])
		}
		if num(t, summary, "total") != num(t, obj(t, data, "page"), "total") {
			t.Fatalf("a08 样例 summary.total 与 page.total 不一致")
		}
	})

	t.Run("a17 job 20 字段", func(t *testing.T) {
		env := load(t, "a17-job.response.json")
		assertKeySet(t, "a17 data", obj(t, env, "data"), jobKeys...)
	})

	t.Run("a18 items[] 复用 A-17 job 字段，page 按 4.1.3", func(t *testing.T) {
		env := load(t, "a18-jobs.response.json")
		data := obj(t, env, "data")
		assertKeySet(t, "a18 data", data, "items", "page")
		assertKeySet(t, "a18 page", obj(t, data, "page"), "page_size", "next_cursor", "has_more", "total")
		items := arr(t, data, "items")
		if len(items) == 0 {
			t.Fatalf("a18 样例 items 为空")
		}
		for i, raw := range items {
			it, ok := raw.(map[string]any)
			if !ok {
				t.Fatalf("a18 items[%d] 不是对象", i)
			}
			assertKeySet(t, "a18 items[]", it, jobKeys...)
			if it["status"] == "succeeded" || it["status"] == "skipped" || it["status"] == "canceled" {
				if it["can_retry"] != false {
					t.Fatalf("a18 items[%d] 终态 %v 的 can_retry 应为 false", i, it["status"])
				}
			}
		}
	})

	t.Run("a19 data 与 job 字段", func(t *testing.T) {
		for _, name := range []string{"a19-job-retry.response.json", "a19-job-retry.idempotent.response.json"} {
			data := obj(t, load(t, name), "data")
			assertKeySet(t, name+" data", data, "idempotent", "job")
			assertKeySet(t, name+" job", obj(t, data, "job"), jobKeys...)
		}
	})

	t.Run("a20 概览 11 字段", func(t *testing.T) {
		data := obj(t, load(t, "a20-overview.response.json"), "data")
		assertKeySet(t, "a20 data", data,
			"conversation_count", "question_count", "processing_count", "needs_retry_count",
			"sync_pending_count", "sync_syncing_count", "sync_failed_count", "sync_partial_count",
			"incomplete_count", "uncategorized_count", "last_synced_at")
	})

	t.Run("a22 detach 响应/请求字段", func(t *testing.T) {
		normal := obj(t, load(t, "a22-detach.response.json"), "data")
		already := obj(t, load(t, "a22-detach.already.response.json"), "data")
		want := []string{"new_question_id", "occurrence_id", "from_question_id", "already_detached", "inherited", "from_question_occurrence_count"}
		assertKeySet(t, "a22 正常 data", normal, want...)
		assertKeySet(t, "a22 幂等 data", already, want...)
		assertKeySet(t, "a22 inherited", obj(t, normal, "inherited"), "title", "summary", "categories")
		if normal["already_detached"] != false || already["already_detached"] != true {
			t.Fatalf("a22 样例 already_detached 标记不符")
		}
		if already["new_question_id"] != normal["new_question_id"] {
			t.Fatalf("a22 幂等样例应返回同一 new_question_id")
		}
		assertKeySet(t, "a22 请求", load(t, "a22-detach.request.json"), "category_ids")
	})

	t.Run("a23 relink 响应/请求字段", func(t *testing.T) {
		normal := obj(t, load(t, "a23-relink.response.json"), "data")
		already := obj(t, load(t, "a23-relink.already.response.json"), "data")
		want := []string{"occurrence_id", "from_question_id", "to_question_id", "already_linked", "source_question_deleted", "target_occurrence_count"}
		assertKeySet(t, "a23 正常 data", normal, want...)
		assertKeySet(t, "a23 幂等 data", already, want...)
		if normal["already_linked"] != false || already["already_linked"] != true {
			t.Fatalf("a23 样例 already_linked 标记不符")
		}
		assertKeySet(t, "a23 请求", load(t, "a23-relink.request.json"), "target_question_id")
	})
}
