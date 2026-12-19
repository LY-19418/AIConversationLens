package pagination

import (
	"testing"
	"time"
)

func TestCursorRoundTrip(t *testing.T) {
	now := time.UnixMilli(1700000000123).UTC()
	encoded := Encode(now, 42)
	got, err := Decode(encoded)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got.TimeMS != now.UnixMilli() || got.ID != 42 {
		t.Fatalf("got %+v", got)
	}
}

func TestDecodeInvalid(t *testing.T) {
	for _, raw := range []string{"!!!", "bm90LWEtY3Vyc29y", "MTIz"} {
		if _, err := Decode(raw); err == nil {
			t.Fatalf("Decode(%q) 应失败", raw)
		}
	}
}

func TestParsePageSize(t *testing.T) {
	if n, err := ParsePageSize(""); err != nil || n != DefaultPageSize {
		t.Fatalf("default = %d, %v", n, err)
	}
	if n, err := ParsePageSize("100"); err != nil || n != 100 {
		t.Fatalf("100 = %d, %v", n, err)
	}
	for _, raw := range []string{"0", "101", "-1", "abc"} {
		if _, err := ParsePageSize(raw); err == nil {
			t.Fatalf("ParsePageSize(%q) 应失败", raw)
		}
	}
}

func TestEncodeValuesNegativeTime(t *testing.T) {
	// 0 是合法的毫秒时间戳（1970），id 必须非负。
	c, err := Decode(EncodeValues(0, 0))
	if err != nil || c.TimeMS != 0 || c.ID != 0 {
		t.Fatalf("got %+v, %v", c, err)
	}
}
