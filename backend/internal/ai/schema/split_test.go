package schema_test

import (
	"encoding/json"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/ai"
	"github.com/ai-conversation-lens/backend/internal/ai/schema"
	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func baseDoc() map[string]any {
	return map[string]any{
		"schema_version": "1.0",
		"range": map[string]any{
			"start_seq_no": 0,
			"end_seq_no":   5,
		},
		"segments": []any{
			segment(0, 0, 2, 1),
			segment(1, 3, 5, 4),
		},
		"notes": nil,
	}
}

func segment(index, start, end, answer int) map[string]any {
	return map[string]any{
		"segment_index":            index,
		"start_seq_no":             start,
		"end_seq_no":               end,
		"anchor_user_seq_no":       start,
		"answer_seq_no":            answer,
		"extends_previous_segment": false,
		"topic_key":                "topic-" + string(rune('a'+index)),
		"intent":                   ai.IntentOther,
		"title_hint":               "中间件区别",
		"confidence":               0.9,
		"is_incomplete_answer":     false,
	}
}

func encode(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

func baseWindow() schema.Window {
	return schema.Window{
		StartSeqNo: 0,
		EndSeqNo:   5,
		Messages: []ai.Msg{
			{SeqNo: 0, Role: ai.RoleUser, Content: "问题一"},
			{SeqNo: 1, Role: ai.RoleAssistant, Content: "回答一"},
			{SeqNo: 2, Role: ai.RoleAssistant, Content: "补充一"},
			{SeqNo: 3, Role: ai.RoleUser, Content: "问题二"},
			{SeqNo: 4, Role: ai.RoleAssistant, Content: "回答二"},
			{SeqNo: 5, Role: ai.RoleAssistant, Content: "补充二"},
		},
	}
}

func TestValidateV1ToV12(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(map[string]any) schema.Window
		wantCode apperr.Code
	}{
		{
			name: "V1 schema_version 不符",
			mutate: func(doc map[string]any) schema.Window {
				doc["schema_version"] = "0.9"
				return baseWindow()
			},
			wantCode: apperr.CodeSplitUnparsable,
		},
		{
			name: "V2 range 与窗口不一致",
			mutate: func(doc map[string]any) schema.Window {
				doc["range"] = map[string]any{"start_seq_no": 0, "end_seq_no": 4}
				return baseWindow()
			},
			wantCode: apperr.CodeSplitUnparsable,
		},
		{
			name: "V3 segments 为空",
			mutate: func(doc map[string]any) schema.Window {
				doc["segments"] = []any{}
				return baseWindow()
			},
			wantCode: apperr.CodeSplitInvalid,
		},
		{
			name: "V4 segment_index 不连续",
			mutate: func(doc map[string]any) schema.Window {
				doc["segments"].([]any)[1].(map[string]any)["segment_index"] = 2
				return baseWindow()
			},
			wantCode: apperr.CodeSplitInvalid,
		},
		{
			name: "V5 首段未从 range.start 开始",
			mutate: func(doc map[string]any) schema.Window {
				doc["segments"].([]any)[0].(map[string]any)["start_seq_no"] = 1
				return baseWindow()
			},
			wantCode: apperr.CodeSplitInvalid,
		},
		{
			name: "V6 相邻段有洞",
			mutate: func(doc map[string]any) schema.Window {
				doc["segments"].([]any)[1].(map[string]any)["start_seq_no"] = 4
				return baseWindow()
			},
			wantCode: apperr.CodeSplitInvalid,
		},
		{
			name: "V7 start 大于 end",
			mutate: func(doc map[string]any) schema.Window {
				doc["segments"] = []any{
					segment(0, 0, 1, 1),
					segment(1, 2, 1, -1),
					segment(2, 2, 5, 3),
				}
				return baseWindow()
			},
			wantCode: apperr.CodeSplitInvalid,
		},
		{
			name: "V8 起点不是 user",
			mutate: func(doc map[string]any) schema.Window {
				win := baseWindow()
				win.Messages[3].Role = ai.RoleAssistant
				return win
			},
			wantCode: apperr.CodeSplitInvalid,
		},
		{
			name: "V12 每条消息一个片段",
			mutate: func(doc map[string]any) schema.Window {
				doc["range"] = map[string]any{"start_seq_no": 0, "end_seq_no": 1}
				doc["segments"] = []any{
					segment(0, 0, 0, -1),
					segment(1, 1, 1, -1),
				}
				return schema.Window{
					StartSeqNo: 0,
					EndSeqNo:   1,
					Messages: []ai.Msg{
						{SeqNo: 0, Role: ai.RoleUser, Content: "问题一"},
						{SeqNo: 1, Role: ai.RoleUser, Content: "问题二"},
					},
				}
			},
			wantCode: apperr.CodeSplitInvalid,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := baseDoc()
			win := tt.mutate(doc)
			_, err := schema.ParseAndValidate(encode(t, doc), win, 40)
			if !apperr.Is(err, tt.wantCode) {
				t.Fatalf("期望 %d，实际 %v", tt.wantCode, err)
			}
		})
	}
}

func TestValidatePass(t *testing.T) {
	result, err := schema.ParseAndValidate(encode(t, baseDoc()), baseWindow(), 40)
	if err != nil {
		t.Fatalf("合法输入不应失败: %v", err)
	}
	if result.Normalized != 0 {
		t.Fatalf("Normalized = %d，期望 0", result.Normalized)
	}
	if len(result.Segments) != 2 || result.StartSeqNo != 0 || result.EndSeqNo != 5 {
		t.Fatalf("结果不符合预期: %+v", result)
	}
}

func TestNormalizeV9V10V11(t *testing.T) {
	doc := baseDoc()
	segments := doc["segments"].([]any)
	segments[0].(map[string]any)["anchor_user_seq_no"] = 99 // V9
	segments[0].(map[string]any)["answer_seq_no"] = 3       // V10：是 user，不是 assistant
	segments[1].(map[string]any)["extends_previous_segment"] = true
	segments[1].(map[string]any)["answer_seq_no"] = 99 // V10：越界

	result, err := schema.ParseAndValidate(encode(t, doc), baseWindow(), 40)
	if err != nil {
		t.Fatalf("V9/V10/V11 应归一化而非失败: %v", err)
	}
	if result.Normalized != 4 {
		t.Fatalf("Normalized = %d，期望 4", result.Normalized)
	}
	if result.Segments[0].AnchorUserSeqNo != 0 {
		t.Fatalf("V9 未修正: %+v", result.Segments[0])
	}
	if result.Segments[0].AnswerSeqNo != -1 || result.Segments[1].AnswerSeqNo != -1 {
		t.Fatalf("V10 未修正: %+v", result.Segments)
	}
	if result.Segments[1].ExtendsPrevious {
		t.Fatalf("V11 未修正")
	}
}

func TestNormalizePass(t *testing.T) {
	doc := baseDoc()
	doc["segments"].([]any)[0].(map[string]any)["extends_previous_segment"] = true // 第 0 段允许
	doc["segments"].([]any)[1].(map[string]any)["answer_seq_no"] = -1

	result, err := schema.ParseAndValidate(encode(t, doc), baseWindow(), 40)
	if err != nil {
		t.Fatalf("合法输入不应失败: %v", err)
	}
	if result.Normalized != 0 {
		t.Fatalf("Normalized = %d，期望 0", result.Normalized)
	}
	if !result.Segments[0].ExtendsPrevious {
		t.Fatalf("第 0 段的 extends_previous 不应被清除")
	}
}

func TestFieldConstraints(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"topic_key 非法", func(doc map[string]any) {
			doc["segments"].([]any)[0].(map[string]any)["topic_key"] = "Topic Key"
		}},
		{"intent 非法", func(doc map[string]any) {
			doc["segments"].([]any)[0].(map[string]any)["intent"] = "unknown"
		}},
		{"title_hint 过短", func(doc map[string]any) {
			doc["segments"].([]any)[0].(map[string]any)["title_hint"] = "短"
		}},
		{"confidence 越界", func(doc map[string]any) {
			doc["segments"].([]any)[0].(map[string]any)["confidence"] = 1.2
		}},
		{"缺少 is_incomplete_answer", func(doc map[string]any) {
			delete(doc["segments"].([]any)[0].(map[string]any), "is_incomplete_answer")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := baseDoc()
			tt.mutate(doc)
			_, err := schema.ParseAndValidate(encode(t, doc), baseWindow(), 40)
			if !apperr.Is(err, apperr.CodeSplitInvalid) {
				t.Fatalf("期望 40004，实际 %v", err)
			}
		})
	}
}

func TestParseRepair(t *testing.T) {
	rawText := `这是模型的解释：
` + "```json" + `
{
  "schema_version": "1.0",
  "range": { "start_seq_no": 0, "end_seq_no": 5 },
  "segments": [
    {"segment_index":0,"start_seq_no":0,"end_seq_no":2,"anchor_user_seq_no":0,"answer_seq_no":1,"extends_previous_segment":false,"topic_key":"topic-a","intent":"other","title_hint":"中间件区别","confidence":0.9,"is_incomplete_answer":false,},
    {"segment_index":1,"start_seq_no":3,"end_seq_no":5,"anchor_user_seq_no":3,"answer_seq_no":4,"extends_previous_segment":false,"topic_key":"topic-b","intent":"other","title_hint":"索引与查询","confidence":0.8,"is_incomplete_answer":false,}
  ],
  "notes": null,
}
` + "```" + `
以上。`
	if _, err := schema.ParseAndValidate(rawText, baseWindow(), 40); err != nil {
		t.Fatalf("代码块与尾逗号应被修复: %v", err)
	}
}

func TestParseUnrecoverable(t *testing.T) {
	cases := []string{
		"完全不是 JSON",
		`{"schema_version":"1.0","range":{"start_seq_no":0`,
		`[1,2,3]`,
	}
	for _, raw := range cases {
		if _, err := schema.ParseAndValidate(raw, baseWindow(), 40); !apperr.Is(err, apperr.CodeSplitUnparsable) {
			t.Fatalf("输入 %q 期望 40003，实际 %v", raw, err)
		}
	}
}

func TestLeadingAssistantPreamble(t *testing.T) {
	doc := map[string]any{
		"schema_version": "1.0",
		"range":          map[string]any{"start_seq_no": 0, "end_seq_no": 5},
		"segments": []any{
			segment(0, 1, 2, 2),
			segment(1, 3, 5, 4),
		},
	}
	win := schema.Window{
		StartSeqNo: 0,
		EndSeqNo:   5,
		Messages: []ai.Msg{
			{SeqNo: 0, Role: ai.RoleAssistant, Content: "开场白"},
			{SeqNo: 1, Role: ai.RoleUser, Content: "问题一"},
			{SeqNo: 2, Role: ai.RoleAssistant, Content: "回答一"},
			{SeqNo: 3, Role: ai.RoleUser, Content: "问题二"},
			{SeqNo: 4, Role: ai.RoleAssistant, Content: "回答二"},
			{SeqNo: 5, Role: ai.RoleAssistant, Content: "补充二"},
		},
	}
	if _, err := schema.ParseAndValidate(encode(t, doc), win, 40); err != nil {
		t.Fatalf("前置 assistant 上下文应允许: %v", err)
	}
}

// R-05：单条消息窗口只有一个片段是合法结果，V12 不应触发。
func TestV12SingleMessageWindowAllowed(t *testing.T) {
	doc := map[string]any{
		"schema_version": "1.0",
		"range":          map[string]any{"start_seq_no": 0, "end_seq_no": 0},
		"segments":       []any{segment(0, 0, 0, -1)},
	}
	win := schema.Window{
		StartSeqNo: 0,
		EndSeqNo:   0,
		Messages:   []ai.Msg{{SeqNo: 0, Role: ai.RoleUser, Content: "只有一个问题"}},
	}

	result, err := schema.ParseAndValidate(encode(t, doc), win, 40)
	if err != nil {
		t.Fatalf("单条消息窗口应通过 V12: %v", err)
	}
	if len(result.Segments) != 1 || result.Segments[0].StartSeqNo != 0 || result.Segments[0].EndSeqNo != 0 {
		t.Fatalf("单条消息片段不符合预期: %+v", result.Segments)
	}
	if result.Normalized != 0 {
		t.Fatalf("单条消息窗口不应产生归一化: %d", result.Normalized)
	}
}

// R-05：2 条消息仍不允许 2 个片段（每条消息一个问题）。
func TestV12TwoMessagesTwoSegmentsRejected(t *testing.T) {
	doc := map[string]any{
		"schema_version": "1.0",
		"range":          map[string]any{"start_seq_no": 0, "end_seq_no": 1},
		"segments": []any{
			segment(0, 0, 0, -1),
			segment(1, 1, 1, -1),
		},
	}
	win := schema.Window{
		StartSeqNo: 0,
		EndSeqNo:   1,
		Messages: []ai.Msg{
			{SeqNo: 0, Role: ai.RoleUser, Content: "问题一"},
			{SeqNo: 1, Role: ai.RoleUser, Content: "问题二"},
		},
	}

	if _, err := schema.ParseAndValidate(encode(t, doc), win, 40); !apperr.Is(err, apperr.CodeSplitInvalid) {
		t.Fatalf("2 条消息 2 个片段期望 40004，实际 %v", err)
	}
}

// R-05：V12 放宽不得放松 V8，单条 assistant 消息仍不能作为片段起点。
func TestV8StillRequiresUserStartOnSingleMessage(t *testing.T) {
	doc := map[string]any{
		"schema_version": "1.0",
		"range":          map[string]any{"start_seq_no": 0, "end_seq_no": 0},
		"segments":       []any{segment(0, 0, 0, -1)},
	}
	win := schema.Window{
		StartSeqNo: 0,
		EndSeqNo:   0,
		Messages:   []ai.Msg{{SeqNo: 0, Role: ai.RoleAssistant, Content: "只有一条回答"}},
	}

	if _, err := schema.ParseAndValidate(encode(t, doc), win, 40); !apperr.Is(err, apperr.CodeSplitInvalid) {
		t.Fatalf("单条 assistant 作为起点期望 40004，实际 %v", err)
	}
}
