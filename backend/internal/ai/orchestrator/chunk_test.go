package orchestrator

import (
	"strings"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/ai"
)

func makeMessages(n, runesPerMessage int) []ai.Msg {
	msgs := make([]ai.Msg, 0, n)
	body := strings.Repeat("字", runesPerMessage)
	for i := 0; i < n; i++ {
		role := ai.RoleAssistant
		if i%2 == 0 {
			role = ai.RoleUser
		}
		msgs = append(msgs, ai.Msg{SeqNo: i, Role: role, Content: body})
	}
	return msgs
}

func TestBuildWindowsRespectsLimits(t *testing.T) {
	msgs := makeMessages(100, 100)
	windows, err := BuildWindows(msgs, DefaultChunkOptions())
	if err != nil {
		t.Fatalf("BuildWindows: %v", err)
	}
	if len(windows) < 2 {
		t.Fatalf("100 条消息应至少切 2 窗，实际 %d", len(windows))
	}
	if windows[0].StartSeqNo != 0 {
		t.Fatalf("首窗应从 0 开始，实际 %d", windows[0].StartSeqNo)
	}
	if windows[len(windows)-1].EndSeqNo != 99 {
		t.Fatalf("末窗应覆盖 99，实际 %d", windows[len(windows)-1].EndSeqNo)
	}

	covered := make(map[int]bool, 100)
	for i, w := range windows {
		if len(w.Messages) > MaxWindowMessages {
			t.Fatalf("窗口 %d 超过 %d 条", i, MaxWindowMessages)
		}
		if w.ContentRunes > MaxWindowRunes {
			t.Fatalf("窗口 %d 超过 %d rune", i, MaxWindowRunes)
		}
		if i > 0 {
			if w.StartSeqNo > windows[i-1].EndSeqNo {
				t.Fatalf("窗口 %d 与上一窗不连续: %d > %d", i, w.StartSeqNo, windows[i-1].EndSeqNo)
			}
			if w.OverlapPrefix > OverlapMessages {
				t.Fatalf("窗口 %d 重叠 %d 条，超过 %d", i, w.OverlapPrefix, OverlapMessages)
			}
			if w.OverlapPrefix != OverlapMessages {
				t.Fatalf("窗口 %d 重叠 %d 条，期望 %d", i, w.OverlapPrefix, OverlapMessages)
			}
		}
		for _, msg := range w.Messages {
			covered[msg.SeqNo] = true
		}
	}
	for i := 0; i < 100; i++ {
		if !covered[i] {
			t.Fatalf("seq %d 未被任何窗口覆盖", i)
		}
	}
}

func TestBuildWindowsRuneBudget(t *testing.T) {
	msgs := makeMessages(40, 500)
	windows, err := BuildWindows(msgs, DefaultChunkOptions())
	if err != nil {
		t.Fatalf("BuildWindows: %v", err)
	}
	if len(windows) < 2 {
		t.Fatalf("20000 rune 应切窗，实际 %d 窗", len(windows))
	}
	for i, w := range windows {
		if w.ContentRunes > MaxWindowRunes {
			t.Fatalf("窗口 %d 有 %d rune，超过上限", i, w.ContentRunes)
		}
	}
}

func TestSingleLongMessageTruncated(t *testing.T) {
	msgs := []ai.Msg{
		{SeqNo: 0, Role: ai.RoleUser, Content: strings.Repeat("长", 9000)},
		{SeqNo: 1, Role: ai.RoleAssistant, Content: "短回答"},
	}
	windows, err := BuildWindows(msgs, DefaultChunkOptions())
	if err != nil {
		t.Fatalf("BuildWindows: %v", err)
	}
	if len(windows) != 1 {
		t.Fatalf("期望 1 窗，实际 %d", len(windows))
	}
	w := windows[0]
	if !w.Truncated {
		t.Fatalf("应标记截断")
	}
	if !strings.HasSuffix(w.Messages[0].Content, TruncationMarker) {
		t.Fatalf("截断消息缺少标注: %q", tail(w.Messages[0].Content, 20))
	}
	if w.OriginalRunes != 9003 {
		t.Fatalf("OriginalRunes = %d，期望 9003", w.OriginalRunes)
	}
	if got := len([]rune(w.Messages[0].Content)); got != SingleMessageLimit+len([]rune(TruncationMarker)) {
		t.Fatalf("截断后 %d rune，期望 %d", got, SingleMessageLimit+len([]rune(TruncationMarker)))
	}
}

func TestBuildWindowsRejectsUnordered(t *testing.T) {
	msgs := []ai.Msg{
		{SeqNo: 2, Role: ai.RoleUser, Content: "b"},
		{SeqNo: 1, Role: ai.RoleAssistant, Content: "a"},
	}
	if _, err := BuildWindows(msgs, DefaultChunkOptions()); err == nil {
		t.Fatalf("乱序 seq 应报错")
	}
}

func TestBuildWindowsEmpty(t *testing.T) {
	windows, err := BuildWindows(nil, DefaultChunkOptions())
	if err != nil {
		t.Fatalf("空输入不应报错: %v", err)
	}
	if len(windows) != 0 {
		t.Fatalf("空输入应返回 0 窗，实际 %d", len(windows))
	}
}

func tail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:])
}
