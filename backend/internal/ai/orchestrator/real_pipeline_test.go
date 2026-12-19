package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/prompt"
	"github.com/ai-conversation-lens/backend/internal/ai/provider"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

// 测试专用的假密钥与正文标记：只用于断言错误/元数据不泄漏它们。
const (
	testAPIKey      = "sk-test-secret-do-not-leak-9f3a"
	testPromptMark  = "~int 和 int 在约束里有什么区别"
	testUpstreamRaw = "UPSTREAM_BODY_SECRET"
)

// g01SplitJSON 是 G-01（12 条消息）的合法 split-1.0 输出：5 个连续片段。
const g01SplitJSON = `{
  "schema_version": "1.0",
  "range": {"start_seq_no": 0, "end_seq_no": 11},
  "segments": [
    {"segment_index":0,"start_seq_no":0,"end_seq_no":3,"anchor_user_seq_no":0,"answer_seq_no":3,"extends_previous_segment":false,"topic_key":"go-generics-constraints","intent":"concept","title_hint":"Go 泛型 comparable 与 any","confidence":0.93,"is_incomplete_answer":false},
    {"segment_index":1,"start_seq_no":4,"end_seq_no":5,"anchor_user_seq_no":4,"answer_seq_no":5,"extends_previous_segment":false,"topic_key":"map-key-comparable","intent":"why","title_hint":"map 键类型为何必须可比较","confidence":0.90,"is_incomplete_answer":false},
    {"segment_index":2,"start_seq_no":6,"end_seq_no":7,"anchor_user_seq_no":6,"answer_seq_no":7,"extends_previous_segment":false,"topic_key":"any-parameter-acceptance","intent":"why","title_hint":"标准库函数为何接受 any","confidence":0.88,"is_incomplete_answer":false},
    {"segment_index":3,"start_seq_no":8,"end_seq_no":9,"anchor_user_seq_no":8,"answer_seq_no":9,"extends_previous_segment":false,"topic_key":"comparable-vs-ordered","intent":"compare","title_hint":"comparable 与 Ordered 选择","confidence":0.91,"is_incomplete_answer":false},
    {"segment_index":4,"start_seq_no":10,"end_seq_no":11,"anchor_user_seq_no":10,"answer_seq_no":11,"extends_previous_segment":false,"topic_key":"tilde-int-constraints","intent":"concept","title_hint":"~int 与 int 约束的区别","confidence":0.92,"is_incomplete_answer":false}
  ],
  "notes": "五个片段均为 Go 泛型约束相关追问。"
}`

// gapSplitJSON 结构合法但违反 V6（片段之间有空隙），用于验证 schema 校验与修复重试。
const gapSplitJSON = `{
  "schema_version": "1.0",
  "range": {"start_seq_no": 0, "end_seq_no": 11},
  "segments": [
    {"segment_index":0,"start_seq_no":0,"end_seq_no":3,"anchor_user_seq_no":0,"answer_seq_no":3,"extends_previous_segment":false,"topic_key":"go-generics-constraints","intent":"concept","title_hint":"Go 泛型 comparable 与 any","confidence":0.93,"is_incomplete_answer":false},
    {"segment_index":1,"start_seq_no":5,"end_seq_no":11,"anchor_user_seq_no":5,"answer_seq_no":11,"extends_previous_segment":false,"topic_key":"tilde-int-constraints","intent":"concept","title_hint":"~int 与 int 约束的区别","confidence":0.90,"is_incomplete_answer":false}
  ],
  "notes": null
}`

const g01EnrichJSON = `{
  "schema_version": "1.0",
  "items": [{
    "segment_index": 0,
    "title": "Go 泛型 comparable 与 any 的差异",
    "keywords": ["go", "泛型", "comparable", "any"],
    "summary": "对比 comparable 与 any 的约束差异及适用场景。",
    "intent": "compare",
    "category_ids": [10],
    "confidence": 0.9
  }]
}`

type capturedCall struct {
	Path           string
	Authorization  string
	Model          string
	Temperature    float64
	MaxTokens      int
	Stream         bool
	ResponseFormat string
	Messages       []provider.Message
	RawBody        string
}

type fakeOpenAI struct {
	mu      sync.Mutex
	calls   []capturedCall
	handler func(callIndex int, w http.ResponseWriter, r *http.Request, call capturedCall)
	server  *httptest.Server
}

// newFakeOpenAI 启动本机 httptest 假 OpenAI 兼容服务，记录每次请求并校验协议形状。
func newFakeOpenAI(t *testing.T, handler func(callIndex int, w http.ResponseWriter, r *http.Request, call capturedCall)) *fakeOpenAI {
	t.Helper()
	f := &fakeOpenAI{handler: handler}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var payload struct {
			Model          string             `json:"model"`
			Messages       []provider.Message `json:"messages"`
			Temperature    float64            `json:"temperature"`
			MaxTokens      int                `json:"max_tokens"`
			Stream         bool               `json:"stream"`
			ResponseFormat struct {
				Type string `json:"type"`
			} `json:"response_format"`
		}
		_ = json.Unmarshal(raw, &payload)
		call := capturedCall{
			Path:           r.URL.Path,
			Authorization:  r.Header.Get("Authorization"),
			Model:          payload.Model,
			Temperature:    payload.Temperature,
			MaxTokens:      payload.MaxTokens,
			Stream:         payload.Stream,
			ResponseFormat: payload.ResponseFormat.Type,
			Messages:       payload.Messages,
			RawBody:        string(raw),
		}
		f.mu.Lock()
		idx := len(f.calls)
		f.calls = append(f.calls, call)
		f.mu.Unlock()
		f.handler(idx, w, r, call)
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeOpenAI) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeOpenAI) call(i int) capturedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[i]
}

func writeChatCompletion(w http.ResponseWriter, content string, promptTokens, completionTokens int) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "chatcmpl-fake",
		"choices": []any{map[string]any{
			"index":         0,
			"message":       map[string]any{"role": "assistant", "content": content},
			"finish_reason": "stop",
		}},
		"usage": map[string]any{
			"prompt_tokens":     promptTokens,
			"completion_tokens": completionTokens,
		},
	})
}

func g01SplitRequest(t *testing.T) ai.SplitRequest {
	t.Helper()
	return ai.SplitRequest{
		ConversationID:    1,
		ConversationTitle: "Go 泛型类型约束（构造会话）",
		FromSeqNo:         0,
		Messages:          goldMessages(t),
		MaxSegments:       ai.DefaultMaxSegments,
	}
}

func singleEnrichRequest() ai.PipelineRequest {
	return ai.PipelineRequest{
		UserID:         1,
		ConversationID: 1,
		Segments:       []ai.SegmentView{enrichView()},
		CategoryTree:   enrichTree(),
		Budget:         ai.Budget{MaxNewCategories: 3},
	}
}

// newTestRealPipeline 用本机假服务地址组装真实 Pipeline；退避改为毫秒级避免拖慢测试。
func newTestRealPipeline(t *testing.T, serverURL string, tweak func(*Config)) *RealPipeline {
	t.Helper()
	cfg := Config{
		BaseURL:      serverURL,
		APIKey:       testAPIKey,
		Model:        "deepseek-chat",
		AllowNetwork: true,
		retryDelays:  []time.Duration{time.Millisecond, 2 * time.Millisecond},
	}
	if tweak != nil {
		tweak(&cfg)
	}
	p, err := NewRealPipeline(cfg)
	if err != nil {
		t.Fatalf("NewRealPipeline: %v", err)
	}
	return p
}

func assertNoLeak(t *testing.T, label, text string, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		if secret != "" && strings.Contains(text, secret) {
			t.Fatalf("%s 泄漏敏感内容 %q", label, secret)
		}
	}
}

func TestRealPipelineSplitSuccess(t *testing.T) {
	fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
		writeChatCompletion(w, g01SplitJSON, 321, 123)
	})
	p := newTestRealPipeline(t, fake.server.URL, nil)

	result, err := p.Split(context.Background(), g01SplitRequest(t))
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	if fake.callCount() != 1 {
		t.Fatalf("Split 应只调用模型一次，实际 %d", fake.callCount())
	}
	call := fake.call(0)
	if call.Path != "/chat/completions" {
		t.Fatalf("请求路径不符: %s", call.Path)
	}
	if call.Authorization != "Bearer "+testAPIKey {
		t.Fatalf("Authorization 未按显式 APIKey 设置")
	}
	if call.Model != "deepseek-chat" || call.ResponseFormat != "json_object" || call.Stream || call.MaxTokens != 2000 {
		t.Fatalf("请求体协议字段不符: model=%q format=%q stream=%v max_tokens=%d",
			call.Model, call.ResponseFormat, call.Stream, call.MaxTokens)
	}
	if call.Temperature != 0 {
		t.Fatalf("拆分阶段温度应为 0（A3-02），实际 %v", call.Temperature)
	}
	if len(call.Messages) != 2 || call.Messages[0].Role != "system" || call.Messages[1].Role != "user" {
		t.Fatalf("应发送 system + user 两条消息，实际 %+v", call.Messages)
	}
	if !strings.Contains(call.Messages[0].Content, "会话问题拆分") || !strings.Contains(call.Messages[0].Content, "输出 JSON Schema") {
		t.Fatalf("system 未包含 segmentation 技能正文与 schema")
	}
	if !strings.Contains(call.Messages[1].Content, testPromptMark) {
		t.Fatalf("user 未包含窗口消息正文")
	}

	wantBounds := [][2]int{{0, 3}, {4, 5}, {6, 7}, {8, 9}, {10, 11}}
	if len(result.Segments) != len(wantBounds) {
		t.Fatalf("片段数期望 %d，实际 %d", len(wantBounds), len(result.Segments))
	}
	if result.StartSeqNo != 0 || result.EndSeqNo != 11 || result.Normalized != 0 || result.Degraded {
		t.Fatalf("结果范围/归一化不符: %+v", result)
	}
	for i, seg := range result.Segments {
		if seg.StartSeqNo != wantBounds[i][0] || seg.EndSeqNo != wantBounds[i][1] {
			t.Fatalf("片段 %d 边界不符: [%d,%d]", i, seg.StartSeqNo, seg.EndSeqNo)
		}
		if seg.AnchorUserSeqNo != seg.StartSeqNo || seg.AnswerSeqNo != seg.EndSeqNo || seg.ExtendsPrevious {
			t.Fatalf("片段 %d 字段不符: %+v", i, seg)
		}
	}
	if result.Segments[2].TopicKey != "any-parameter-acceptance" || result.Segments[3].Intent != ai.IntentCompare {
		t.Fatalf("片段内容未按模型输出映射: %+v", result.Segments)
	}

	meta := result.Meta
	if meta.Provider != "openai_compat" || meta.Model != "deepseek-chat" {
		t.Fatalf("Meta provider/model 不符: %+v", meta)
	}
	if meta.PromptVersion != prompt.SegmentationVersion || meta.SkillVersion != "1.2.0" {
		t.Fatalf("Meta 版本不符: %+v", meta)
	}
	if meta.TokensIn != 321 || meta.TokensOut != 123 || meta.Stage != "split" || meta.Normalized != 0 {
		t.Fatalf("Meta 用量/阶段不符: %+v", meta)
	}
	assertNoLeak(t, "Split 结果", fmt.Sprintf("%+v", result), testAPIKey)
}

func TestRealPipelineEnrichSuccess(t *testing.T) {
	fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
		writeChatCompletion(w, g01EnrichJSON, 210, 88)
	})
	p := newTestRealPipeline(t, fake.server.URL, nil)

	result, err := p.Enrich(context.Background(), singleEnrichRequest())
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if fake.callCount() != 1 {
		t.Fatalf("Enrich 应只调用模型一次，实际 %d", fake.callCount())
	}
	call := fake.call(0)
	if call.Authorization != "Bearer "+testAPIKey || call.Model != "deepseek-chat" || call.ResponseFormat != "json_object" {
		t.Fatalf("请求头/模型/格式不符: %+v", call)
	}
	if call.Temperature != 0.1 {
		t.Fatalf("Enrich 温度应保持 0.1，实际 %v", call.Temperature)
	}
	if len(call.Messages) != 2 || !strings.Contains(call.Messages[0].Content, "摘要") ||
		!strings.Contains(call.Messages[1].Content, "Go 泛型里 comparable 和 any 有什么区别？") ||
		!strings.Contains(call.Messages[1].Content, "id=10 name=Go") {
		t.Fatalf("enrich 提示词内容不符")
	}

	if len(result.Segments) != 1 {
		t.Fatalf("结果数期望 1，实际 %d", len(result.Segments))
	}
	item := result.Segments[0]
	if item.Title != "Go 泛型 comparable 与 any 的差异" || item.TitleFallback {
		t.Fatalf("标题不符: %+v", item)
	}
	if item.Summary != "对比 comparable 与 any 的约束差异及适用场景。" {
		t.Fatalf("摘要不符: %q", item.Summary)
	}
	if len(item.Keywords) != 4 || len(item.CategoryIDs) != 1 || item.CategoryIDs[0] != 10 {
		t.Fatalf("关键词/目录不符: %+v", item)
	}

	meta := result.Meta
	if meta.Provider != "openai_compat" || meta.Model != "deepseek-chat" {
		t.Fatalf("Meta provider/model 不符: %+v", meta)
	}
	if meta.PromptVersion != prompt.EnrichVersion || meta.SkillVersion != "1.0.0" {
		t.Fatalf("Meta 版本不符: %+v", meta)
	}
	if meta.TokensIn != 210 || meta.TokensOut != 88 || meta.Stage != "enrich" {
		t.Fatalf("Meta 用量/阶段不符: %+v", meta)
	}
	assertNoLeak(t, "Enrich 结果", fmt.Sprintf("%+v", result), testAPIKey)
}

func TestRealPipelineRetriesAfter429(t *testing.T) {
	fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
		if idx == 0 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"` + testUpstreamRaw + `"}`))
			return
		}
		writeChatCompletion(w, g01SplitJSON, 55, 66)
	})
	// retryDelays 故意设成 5s：若没有遵循 Retry-After: 0，会在 ctx 1s 超时前卡住并失败。
	p := newTestRealPipeline(t, fake.server.URL, func(cfg *Config) {
		cfg.retryDelays = []time.Duration{5 * time.Second, 5 * time.Second}
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	started := time.Now()
	result, err := p.Split(ctx, g01SplitRequest(t))
	if err != nil {
		t.Fatalf("429 后重试应成功: %v", err)
	}
	if fake.callCount() != 2 {
		t.Fatalf("期望 429 后重试 1 次成功（共 2 次调用），实际 %d", fake.callCount())
	}
	if elapsed := time.Since(started); elapsed > 900*time.Millisecond {
		t.Fatalf("未遵循 Retry-After: 0，耗时 %v", elapsed)
	}
	if len(result.Segments) != 5 || result.Meta.TokensIn != 55 || result.Meta.TokensOut != 66 {
		t.Fatalf("重试后的结果/Meta 不符: %+v", result)
	}
	assertNoLeak(t, "429 重试结果", fmt.Sprintf("%+v", result), testAPIKey, testUpstreamRaw)
}

func TestRealPipelineRetriesThenMapsUpstreamFailures(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		want      apperr.Code
		wantCalls int
	}{
		{"503 重试 2 次后 40001", http.StatusServiceUnavailable, apperr.CodeModelUnavailable, 3},
		{"500 重试 2 次后 40001", http.StatusInternalServerError, apperr.CodeModelUnavailable, 3},
		{"429 无 Retry-After 重试 2 次后 40006", http.StatusTooManyRequests, apperr.CodeModelRateLimited, 3},
		{"401 不重试直接 40001", http.StatusUnauthorized, apperr.CodeModelUnavailable, 1},
		{"400 不重试直接 40001", http.StatusBadRequest, apperr.CodeModelUnavailable, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":"` + testUpstreamRaw + `"}`))
			})
			p := newTestRealPipeline(t, fake.server.URL, nil)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			_, err := p.Split(ctx, g01SplitRequest(t))
			if !apperr.Is(err, tc.want) {
				t.Fatalf("期望错误码 %d，实际 %v", tc.want, err)
			}
			if got := apperr.From(err).Code; got != tc.want {
				t.Fatalf("业务码期望 %d，实际 %d", tc.want, got)
			}
			if fake.callCount() != tc.wantCalls {
				t.Fatalf("调用次数期望 %d，实际 %d", tc.wantCalls, fake.callCount())
			}
			assertNoLeak(t, "上游错误", fmt.Sprintf("%+v", err), testAPIKey, testUpstreamRaw, testPromptMark)
		})
	}
}

func TestRealPipelineTimeoutMapping(t *testing.T) {
	t.Run("单次调用超时返回 40002 且不重试", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			select {
			case <-r.Context().Done():
			case <-time.After(500 * time.Millisecond):
			}
		})
		p := newTestRealPipeline(t, fake.server.URL, func(cfg *Config) {
			cfg.Timeout = 60 * time.Millisecond
		})
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		started := time.Now()
		_, err := p.Split(ctx, g01SplitRequest(t))
		if !apperr.Is(err, apperr.CodeModelTimeout) {
			t.Fatalf("超时期望 40002，实际 %v", err)
		}
		if fake.callCount() != 1 {
			t.Fatalf("超时不应重试，实际调用 %d 次", fake.callCount())
		}
		if elapsed := time.Since(started); elapsed > 800*time.Millisecond {
			t.Fatalf("超时未及时返回: %v", elapsed)
		}
		assertNoLeak(t, "超时错误", fmt.Sprintf("%+v", err), testAPIKey, testPromptMark)
	})

	t.Run("调用方 context 截止返回 40002 且不重试", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			select {
			case <-r.Context().Done():
			case <-time.After(500 * time.Millisecond):
			}
		})
		p := newTestRealPipeline(t, fake.server.URL, func(cfg *Config) {
			cfg.Timeout = 5 * time.Second
		})
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
		defer cancel()
		_, err := p.Split(ctx, g01SplitRequest(t))
		if !apperr.Is(err, apperr.CodeModelTimeout) {
			t.Fatalf("context 截止期望 40002，实际 %v", err)
		}
		if fake.callCount() != 1 {
			t.Fatalf("context 截止后不应重试，实际调用 %d 次", fake.callCount())
		}
	})
}

func TestRealPipelineInvalidJSONAndRepair(t *testing.T) {
	t.Run("Split 非法 JSON 修复重试一次后成功", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			if idx == 0 {
				writeChatCompletion(w, "这不是 JSON，也没有任何对象", 11, 22)
				return
			}
			writeChatCompletion(w, g01SplitJSON, 50, 60)
		})
		p := newTestRealPipeline(t, fake.server.URL, nil)
		result, err := p.Split(context.Background(), g01SplitRequest(t))
		if err != nil {
			t.Fatalf("修复后应成功: %v", err)
		}
		if fake.callCount() != 2 {
			t.Fatalf("期望 1 次原始调用 + 1 次修复调用，实际 %d", fake.callCount())
		}
		repairCall := fake.call(1)
		if len(repairCall.Messages) != 2 || repairCall.Messages[0].Role != "system" {
			t.Fatalf("修复调用消息角色不符: %+v", repairCall.Messages)
		}
		if !strings.Contains(repairCall.Messages[0].Content, "JSON 修复器") ||
			!strings.Contains(repairCall.Messages[1].Content, "上一次输出不符合要求") ||
			!strings.Contains(repairCall.Messages[1].Content, "问题整理结果无法解析") ||
			!strings.Contains(repairCall.Messages[1].Content, "这不是 JSON，也没有任何对象") {
			t.Fatalf("修复提示未携带上次错误原因或上次输出")
		}
		if len(result.Segments) != 5 {
			t.Fatalf("修复后片段数期望 5，实际 %d", len(result.Segments))
		}
		if result.Meta.PromptVersion != prompt.SegmentationVersion+"+repair" {
			t.Fatalf("修复路径 prompt_version 不符: %q", result.Meta.PromptVersion)
		}
		if result.Meta.TokensIn != 61 || result.Meta.TokensOut != 82 {
			t.Fatalf("两次调用 token 应累加: in=%d out=%d", result.Meta.TokensIn, result.Meta.TokensOut)
		}
	})

	t.Run("Split 非法 JSON 两次仍失败返回 40003", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			writeChatCompletion(w, "完全不是 JSON", 5, 5)
		})
		p := newTestRealPipeline(t, fake.server.URL, nil)
		_, err := p.Split(context.Background(), g01SplitRequest(t))
		if !apperr.Is(err, apperr.CodeSplitUnparsable) {
			t.Fatalf("期望 40003，实际 %v", err)
		}
		if fake.callCount() != 2 {
			t.Fatalf("修复重试总量应 ≤2 次调用，实际 %d", fake.callCount())
		}
	})

	t.Run("Split schema 校验失败两次仍失败返回 40004", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			writeChatCompletion(w, gapSplitJSON, 5, 5)
		})
		p := newTestRealPipeline(t, fake.server.URL, nil)
		_, err := p.Split(context.Background(), g01SplitRequest(t))
		if !apperr.Is(err, apperr.CodeSplitInvalid) {
			t.Fatalf("期望 40004，实际 %v", err)
		}
		if fake.callCount() != 2 {
			t.Fatalf("schema 失败应重试一次，共 2 次调用，实际 %d", fake.callCount())
		}
		repairPrompt := fake.call(1).Messages[1].Content
		if !strings.Contains(repairPrompt, "segments[1].start_seq_no") {
			t.Fatalf("修复提示未指出 schema 失败字段")
		}
	})

	t.Run("Split schema 校验失败修复后成功", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			if idx == 0 {
				writeChatCompletion(w, gapSplitJSON, 5, 5)
				return
			}
			writeChatCompletion(w, g01SplitJSON, 7, 8)
		})
		p := newTestRealPipeline(t, fake.server.URL, nil)
		result, err := p.Split(context.Background(), g01SplitRequest(t))
		if err != nil {
			t.Fatalf("修复后应成功: %v", err)
		}
		if fake.callCount() != 2 || len(result.Segments) != 5 {
			t.Fatalf("修复结果不符: calls=%d segments=%d", fake.callCount(), len(result.Segments))
		}
		if result.Meta.PromptVersion != prompt.SegmentationVersion+"+repair" || result.Meta.Normalized != 0 {
			t.Fatalf("Meta 不符: %+v", result.Meta)
		}
	})

	t.Run("Enrich 非法 JSON 返回 40003 且不重试", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			writeChatCompletion(w, "这不是 JSON", 5, 5)
		})
		p := newTestRealPipeline(t, fake.server.URL, nil)
		_, err := p.Enrich(context.Background(), singleEnrichRequest())
		if !apperr.Is(err, apperr.CodeSplitUnparsable) {
			t.Fatalf("期望 40003，实际 %v", err)
		}
		if fake.callCount() != 1 {
			t.Fatalf("Enrich 不应追加修复调用，实际 %d", fake.callCount())
		}
	})

	t.Run("HTTP 200 但响应信封不是 JSON 返回 40001 且不重试", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>" + testUpstreamRaw + "</html>"))
		})
		p := newTestRealPipeline(t, fake.server.URL, nil)
		_, err := p.Split(context.Background(), g01SplitRequest(t))
		if !apperr.Is(err, apperr.CodeModelUnavailable) {
			t.Fatalf("期望 40001，实际 %v", err)
		}
		if fake.callCount() != 1 {
			t.Fatalf("非法响应信封不应重试，实际 %d", fake.callCount())
		}
		assertNoLeak(t, "信封错误", fmt.Sprintf("%+v", err), testAPIKey, testUpstreamRaw, testPromptMark)
	})
}

func TestRealPipelineRejectsEmptyWindowWithoutCallingModel(t *testing.T) {
	fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
		t.Errorf("空窗口不应调用模型")
	})
	p := newTestRealPipeline(t, fake.server.URL, nil)
	_, err := p.Split(context.Background(), ai.SplitRequest{MaxSegments: ai.DefaultMaxSegments})
	if !apperr.Is(err, apperr.CodeSplitInvalid) {
		t.Fatalf("空窗口期望 40004，实际 %v", err)
	}
	if fake.callCount() != 0 {
		t.Fatalf("空窗口不应出网，实际 %d 次", fake.callCount())
	}
}

func TestRealPipelineAllowNetworkFalseBlocksAllRequests(t *testing.T) {
	fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
		t.Errorf("AllowNetwork=false 时不应有任何网络请求")
	})

	t.Run("显式禁用网络", func(t *testing.T) {
		p := newTestRealPipeline(t, fake.server.URL, func(cfg *Config) {
			cfg.AllowNetwork = false
		})
		if _, err := p.Split(context.Background(), g01SplitRequest(t)); !apperr.Is(err, apperr.CodeModelUnavailable) {
			t.Fatalf("Split 期望 40001，实际 %v", err)
		}
		if _, err := p.Enrich(context.Background(), singleEnrichRequest()); !apperr.Is(err, apperr.CodeModelUnavailable) {
			t.Fatalf("Enrich 期望 40001，实际 %v", err)
		}
		verdict, err := p.Match(context.Background(), ai.MatchRequest{
			QuestionText: "Go 泛型里 comparable 和 any 有什么区别？",
			Candidates:   []ai.MatchCandidate{{QuestionID: 7, Title: "Go 泛型里 comparable 和 any 有什么区别？"}},
		})
		if err != nil {
			t.Fatalf("Match 不应报错: %v", err)
		}
		if verdict.Verdict != ai.VerdictDifferent || verdict.TargetQuestionID != 0 || verdict.Score != 0 || !verdict.Degraded {
			t.Fatalf("Match 应安全返回 different: %+v", verdict)
		}
		if fake.callCount() != 0 {
			t.Fatalf("实际出网 %d 次", fake.callCount())
		}
	})

	t.Run("未配置密钥也能构造但不出网", func(t *testing.T) {
		p, err := NewRealPipeline(Config{BaseURL: fake.server.URL, AllowNetwork: false})
		if err != nil {
			t.Fatalf("AllowNetwork=false 时构造不应失败: %v", err)
		}
		if p.model != "deepseek-chat" || p.providerName != "openai_compat" {
			t.Fatalf("默认 provider/model 不符: %q/%q", p.providerName, p.model)
		}
		if _, err := p.Split(context.Background(), g01SplitRequest(t)); !apperr.Is(err, apperr.CodeModelUnavailable) {
			t.Fatalf("Split 期望 40001，实际 %v", err)
		}
		if fake.callCount() != 0 {
			t.Fatalf("实际出网 %d 次", fake.callCount())
		}
	})

	t.Run("环境变量不会被读取", func(t *testing.T) {
		t.Setenv("DEEPSEEK_API_KEY", "sk-env-secret")
		t.Setenv("OPENAI_API_KEY", "sk-env-secret")
		t.Setenv("AILENS_AI_API_KEY", "sk-env-secret")
		p := newTestRealPipeline(t, fake.server.URL, func(cfg *Config) {
			cfg.APIKey = ""
		})
		if _, err := p.Split(context.Background(), g01SplitRequest(t)); !apperr.Is(err, apperr.CodeModelUnavailable) {
			t.Fatalf("Split 期望 40001，实际 %v", err)
		}
		if _, err := p.Enrich(context.Background(), singleEnrichRequest()); !apperr.Is(err, apperr.CodeModelUnavailable) {
			t.Fatalf("Enrich 期望 40001，实际 %v", err)
		}
		if fake.callCount() != 0 {
			t.Fatalf("实际出网 %d 次", fake.callCount())
		}
	})
}

func TestRealPipelineMatchSuccess(t *testing.T) {
	fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
		writeChatCompletion(w, matchSameJSON, 88, 44)
	})
	p := newTestRealPipeline(t, fake.server.URL, nil)

	verdict, err := p.Match(context.Background(), matchRequestFixture())
	if err != nil {
		t.Fatalf("Match: %v", err)
	}
	if verdict.Verdict != ai.VerdictSame || verdict.TargetQuestionID != 12 ||
		verdict.Score != 0.873 || verdict.Degraded {
		t.Fatalf("判定不符: %+v", verdict)
	}
	if fake.callCount() != 1 {
		t.Fatalf("Match 应调用模型一次，实际 %d", fake.callCount())
	}
	call := fake.call(0)
	if call.Path != "/chat/completions" || call.Authorization != "Bearer "+testAPIKey {
		t.Fatalf("请求路径/鉴权不符: %+v", call)
	}
	if call.Model != "deepseek-chat" || call.ResponseFormat != "json_object" || call.MaxTokens != matchMaxTokens {
		t.Fatalf("Match 请求体不符: model=%q format=%q max_tokens=%d", call.Model, call.ResponseFormat, call.MaxTokens)
	}
	if !strings.Contains(call.Messages[0].Content, "问题归并判定") ||
		!strings.Contains(call.Messages[0].Content, "target_question_id") ||
		!strings.Contains(call.Messages[1].Content, "id=12") ||
		!strings.Contains(call.Messages[1].Content, "id=7") {
		t.Fatalf("match 提示词内容不符")
	}
	assertNoLeak(t, "Match 结果", fmt.Sprintf("%+v", verdict), testAPIKey, testPromptMark)
}

func TestRealPipelineMatchDegradesSafely(t *testing.T) {
	t.Run("模型两次非法 JSON 降 different 且不报错", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			writeChatCompletion(w, "这不是 JSON", 5, 5)
		})
		p := newTestRealPipeline(t, fake.server.URL, nil)
		verdict, err := p.Match(context.Background(), matchRequestFixture())
		if err != nil {
			t.Fatalf("Match 不应向调用方返回错误: %v", err)
		}
		if verdict.Verdict != ai.VerdictDifferent || verdict.TargetQuestionID != 0 ||
			verdict.Score != 0 || !verdict.Degraded {
			t.Fatalf("非法 JSON 应安全降 different: %+v", verdict)
		}
		if !strings.Contains(verdict.Reason, "40003") {
			t.Fatalf("reason 应带安全业务码: %q", verdict.Reason)
		}
		if fake.callCount() != 2 {
			t.Fatalf("应原始 + 修复共 2 次调用，实际 %d", fake.callCount())
		}
		assertNoLeak(t, "降级原因", verdict.Reason, testAPIKey, testPromptMark)
	})

	t.Run("上游 5xx 降 different 且不报错", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"` + testUpstreamRaw + `"}`))
		})
		p := newTestRealPipeline(t, fake.server.URL, nil)
		verdict, err := p.Match(context.Background(), matchRequestFixture())
		if err != nil {
			t.Fatalf("Match 不应向调用方返回错误: %v", err)
		}
		if verdict.Verdict != ai.VerdictDifferent || verdict.TargetQuestionID != 0 || !verdict.Degraded {
			t.Fatalf("上游失败应安全降 different: %+v", verdict)
		}
		if fake.callCount() != 3 {
			t.Fatalf("5xx 应重试 2 次后降级，共 3 次调用，实际 %d", fake.callCount())
		}
		assertNoLeak(t, "上游失败原因", verdict.Reason, testAPIKey, testUpstreamRaw, testPromptMark)
	})

	t.Run("候选为空不调用模型且不标记降级", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			t.Errorf("空候选不应调用模型")
		})
		p := newTestRealPipeline(t, fake.server.URL, nil)
		verdict, err := p.Match(context.Background(), ai.MatchRequest{})
		if err != nil {
			t.Fatalf("Match: %v", err)
		}
		if verdict.Verdict != ai.VerdictDifferent || verdict.TargetQuestionID != 0 ||
			verdict.Score != 0 || verdict.Degraded || verdict.Reason != "候选为空" {
			t.Fatalf("空候选应直接 different: %+v", verdict)
		}
		if fake.callCount() != 0 {
			t.Fatalf("空候选不应出网，实际 %d 次", fake.callCount())
		}
	})

	t.Run("context 取消降 different 且不报错", func(t *testing.T) {
		fake := newFakeOpenAI(t, func(idx int, w http.ResponseWriter, r *http.Request, call capturedCall) {
			t.Errorf("context 已取消不应出网")
		})
		p := newTestRealPipeline(t, fake.server.URL, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		verdict, err := p.Match(ctx, matchRequestFixture())
		if err != nil {
			t.Fatalf("Match 不应向调用方返回错误: %v", err)
		}
		if verdict.Verdict != ai.VerdictDifferent || !verdict.Degraded {
			t.Fatalf("context 取消应安全降 different: %+v", verdict)
		}
		if fake.callCount() != 0 {
			t.Fatalf("context 已取消不应出网，实际 %d 次", fake.callCount())
		}
	})
}

func TestNewRealPipelineConfigValidation(t *testing.T) {
	if _, err := NewRealPipeline(Config{SkillsDir: t.TempDir()}); !apperr.Is(err, apperr.CodeSkillMissing) {
		t.Fatalf("缺少技能期望 40007，实际 %v", err)
	}

	p, err := NewRealPipeline(Config{
		BaseURL: "http://127.0.0.1:1", APIKey: testAPIKey, Model: "custom-model",
		AllowNetwork: false, Provider: "custom-provider",
	})
	if err != nil {
		t.Fatalf("NewRealPipeline: %v", err)
	}
	if p.provider.Name() != "custom-provider" || p.provider.Model() != "custom-model" {
		t.Fatalf("显式 Provider/Model 未生效: %s/%s", p.provider.Name(), p.provider.Model())
	}
	if p.enrich == nil || p.enrich.provider == nil || p.enrich.skill == nil {
		t.Fatalf("EnrichPipeline 未正确组装")
	}
	if p.segSkill == nil || p.segSkill.Version == "" || len(p.segSkill.Schema) == 0 {
		t.Fatalf("segmentation 技能未加载完整")
	}
	if p.matcher == nil || p.matcher.provider == nil || p.matchSkill == nil ||
		p.matchSkill.Version == "" || len(p.matchSkill.Schema) == 0 {
		t.Fatalf("MatchPipeline 未正确组装")
	}
}
