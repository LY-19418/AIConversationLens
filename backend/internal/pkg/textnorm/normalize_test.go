package textnorm

import "testing"

func TestNormalizeNFKCAndWhitespace(t *testing.T) {
	in := "Ｇｉｎ　中间件\r\n第二行   \r\n\r\n\r\n\r\n第三行\t"
	want := "Gin 中间件\n第二行\n\n\n第三行"
	if got := Normalize(in); got != want {
		t.Fatalf("Normalize() = %q, want %q", got, want)
	}
}

func TestNormalizeTrimsAndCompressesBlankLines(t *testing.T) {
	in := "\n\n  a  \n\n\n\n\nb\n\n\n"
	want := "a\n\n\nb"
	if got := Normalize(in); got != want {
		t.Fatalf("Normalize() = %q, want %q", got, want)
	}
}

func TestNormalizeKeepsCase(t *testing.T) {
	if got := Normalize("  Foo BAR  "); got != "Foo BAR" {
		t.Fatalf("Normalize() = %q", got)
	}
}

func TestRuneCount(t *testing.T) {
	if got := RuneCount("中文abc"); got != 5 {
		t.Fatalf("RuneCount = %d, want 5", got)
	}
}

func TestTruncateRunes(t *testing.T) {
	got, truncated := TruncateRunes("你好世界", 2)
	if got != "你好" || !truncated {
		t.Fatalf("TruncateRunes = (%q,%v)", got, truncated)
	}
	got, truncated = TruncateRunes("abc", 5)
	if got != "abc" || truncated {
		t.Fatalf("TruncateRunes = (%q,%v)", got, truncated)
	}
}
