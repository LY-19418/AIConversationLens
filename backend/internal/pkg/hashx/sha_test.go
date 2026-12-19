package hashx

import "testing"

func TestSHA256Hex(t *testing.T) {
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := SHA256Hex("abc"); got != want {
		t.Fatalf("SHA256Hex(abc) = %s", got)
	}
}

func TestSHA256HexLength(t *testing.T) {
	if n := len(SHA256Hex("中文")); n != 64 {
		t.Fatalf("len = %d, want 64", n)
	}
}

func TestSHA1HexLength(t *testing.T) {
	if n := len(SHA1Hex("https://chat.deepseek.com/a/chat/s/xxx")); n != 40 {
		t.Fatalf("len = %d, want 40", n)
	}
}

func TestConstantTimeEqual(t *testing.T) {
	if !ConstantTimeEqual("abc", "abc") {
		t.Fatal("相等字符串应返回 true")
	}
	if ConstantTimeEqual("abc", "abd") || ConstantTimeEqual("abc", "ab") {
		t.Fatal("不相等字符串应返回 false")
	}
}
