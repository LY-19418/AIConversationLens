package category

import (
	"strings"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func TestNormalizeCategoryName(t *testing.T) {
	ok := []struct {
		in   string
		want string
	}{
		{"  数据库  ", "数据库"},
		{"AI 与模型", "AI 与模型"},
		{"Go 开发", "Go 开发"},
		{strings.Repeat("长", 12), strings.Repeat("长", 12)},
	}
	for _, c := range ok {
		got, err := normalizeCategoryName(c.in)
		if err != nil {
			t.Fatalf("normalizeCategoryName(%q) 不应失败: %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("normalizeCategoryName(%q)=%q，期望 %q", c.in, got, c.want)
		}
	}

	bad := []string{
		"", "A", strings.Repeat("长", 13), "a/b", "a.b", "a，b", "a·b", "a!b", "  ",
	}
	for _, in := range bad {
		if _, err := normalizeCategoryName(in); !apperr.Is(err, apperr.CodeInvalidParam) {
			t.Fatalf("normalizeCategoryName(%q) 应返回 10001: %v", in, err)
		}
	}
}
