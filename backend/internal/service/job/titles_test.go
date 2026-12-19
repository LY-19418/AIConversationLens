package job

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestFallbackTitle 覆盖空标题、超长、纯数字与短内容，保证始终 4~40 rune。
func TestFallbackTitle(t *testing.T) {
	long := strings.Repeat("类型约束", 20)
	longHint := strings.Repeat("自定义结构体比较", 10)
	cases := []struct {
		name       string
		hint       string
		question   string
		convTitle  string
		index      int
		wantPrefix string
	}{
		{"空输入", "", "", "", 0, "未命名问题"},
		{"超长标题截断", longHint, long, "会话", 0, ""},
		{"短问题用会话标题", "", "Hi", "Go 泛型约束讨论", 1, "Go 泛型约束讨论"},
		{"纯数字问题", "", "12345", "GORM 查询优化", 0, "GORM 查询优化"},
		{"问句套话", "如何配置 Gin 中间件", "如何配置 Gin 中间件", "Gin 中间件", 0, "Gin 中间件"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			title := fallbackTitle(c.hint, c.question, c.convTitle, c.index)
			n := utf8.RuneCountInString(title)
			if n < TitleMinRunes || n > TitleMaxRunes {
				t.Fatalf("标题 %q 长度 %d，期望 4~40", title, n)
			}
			if c.wantPrefix != "" && !strings.HasPrefix(title, c.wantPrefix) {
				t.Fatalf("标题 %q 未以 %q 开头", title, c.wantPrefix)
			}
			if titleUsable(title) == false {
				t.Fatalf("标题 %q 未通过可用性校验", title)
			}
		})
	}
}

// TestNormalizeSummary 覆盖空摘要、超长与搬运回答三种兜底。
func TestNormalizeSummary(t *testing.T) {
	question := "Go 泛型里的类型约束，comparable 和 any 到底差在哪？后面还有补充说明。"
	if got := normalizeSummary("", question, ""); got == "" || utf8.RuneCountInString(got) > SummaryFallback {
		t.Fatalf("空摘要回退为 %q", got)
	}

	long := strings.Repeat("这是一个很长的摘要句子。", 40)
	got := normalizeSummary(long, question, "")
	if n := utf8.RuneCountInString(got); n > SummaryMaxRunes {
		t.Fatalf("超长摘要 %d rune，期望 ≤200", n)
	}

	answer := strings.Repeat("这是回答搬运内容。", 15)
	copied := truncateRunes(answer, 120)
	if got := normalizeSummary(copied, question, answer); got == copied || got == "" {
		t.Fatalf("整段搬运回答未回退，got=%q", got)
	}
	short := "这是简短回答。"
	if got := normalizeSummary(short, question, short); got != short {
		t.Fatalf("短回答被误判为搬运：%q", got)
	}
}
