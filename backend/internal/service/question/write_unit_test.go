package question

import (
	"strings"
	"testing"

	"github.com/ai-conversation-lens/backend/internal/pkg/apperr"
)

func TestValidateManualTitle(t *testing.T) {
	ok := []struct {
		in   string
		want string
	}{
		{"锁", "锁"},
		{"  Redis  ", "Redis"},
		{strings.Repeat("长", 40), strings.Repeat("长", 40)},
		{"Next 与 Abort 的区别？", "Next 与 Abort 的区别？"},
	}
	for _, c := range ok {
		got, err := validateManualTitle(c.in)
		if err != nil {
			t.Fatalf("validateManualTitle(%q) 不应失败: %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("validateManualTitle(%q)=%q，期望 %q", c.in, got, c.want)
		}
	}

	bad := []string{
		"", "   ", strings.Repeat("长", 41), "12345", "a\nb", "a\rb",
	}
	for _, in := range bad {
		if _, err := validateManualTitle(in); !apperr.Is(err, apperr.CodeInvalidParam) {
			t.Fatalf("validateManualTitle(%q) 应返回 10001: %v", in, err)
		}
	}
}

func TestDigitsOnly(t *testing.T) {
	if !digitsOnly("12345") || !digitsOnly("０１２") {
		t.Fatal("纯数字判定失败")
	}
	if digitsOnly("123a") || digitsOnly("") {
		t.Fatal("非纯数字被误判")
	}
}

func TestDedupeIDs(t *testing.T) {
	got := dedupeIDs([]uint64{3, 1, 3, 0, 1})
	want := []uint64{3, 1, 0}
	if len(got) != len(want) {
		t.Fatalf("去重结果=%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("去重顺序不符: %v", got)
		}
	}
}
