package jsonx

import (
	"encoding/json"
	"testing"
)

func TestDecodeTolerantFenced(t *testing.T) {
	raw := "```json\n{\"a\": 1, \"b\": [1,2,3]}\n```"
	var out map[string]any
	if err := DecodeTolerant([]byte(raw), &out); err != nil {
		t.Fatalf("DecodeTolerant: %v", err)
	}
	if out["a"].(float64) != 1 {
		t.Fatalf("unexpected: %+v", out)
	}
}

func TestDecodeTolerantPrefixAndTrailingComma(t *testing.T) {
	raw := "这是模型输出：\n{\"segments\": [{\"start_seq_no\": 0,},],}\n多余文字"
	var out map[string]any
	if err := DecodeTolerant([]byte(raw), &out); err != nil {
		t.Fatalf("DecodeTolerant: %v", err)
	}
	if _, ok := out["segments"]; !ok {
		t.Fatalf("unexpected: %+v", out)
	}
}

func TestDecodeTolerantNoJSON(t *testing.T) {
	var out map[string]any
	if err := DecodeTolerant([]byte("no json here"), &out); err == nil {
		t.Fatal("expected error")
	}
}

func TestCanonicalSortsKeysAndKeepsArrayOrder(t *testing.T) {
	raw := []byte(`{"b":2,"a":[3,1],"nested":{"z":true,"y":null}}`)
	got, err := Canonical(raw)
	if err != nil {
		t.Fatalf("Canonical: %v", err)
	}
	want := `{"a":[3,1],"b":2,"nested":{"y":null,"z":true}}`
	if string(got) != want {
		t.Fatalf("Canonical = %s, want %s", got, want)
	}
}

func TestCanonicalEquivalentInputs(t *testing.T) {
	a, _ := Canonical([]byte(`{"x":1, "y":[2,3]}`))
	b, _ := Canonical([]byte("{\n  \"y\": [2, 3],\n  \"x\": 1\n}"))
	if string(a) != string(b) {
		t.Fatalf("canonical mismatch: %s vs %s", a, b)
	}
}

func TestCanonicalPreservesNumbers(t *testing.T) {
	got, err := Canonical([]byte(`{"n":10000000000000000001}`))
	if err != nil {
		t.Fatalf("Canonical: %v", err)
	}
	var decoded map[string]json.Number
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded["n"].String() != "10000000000000000001" {
		t.Fatalf("number changed: %s", decoded["n"])
	}
}
