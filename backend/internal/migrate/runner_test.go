package migrate

import "testing"

func TestSplitStatements(t *testing.T) {
	sql := `
-- 注释里的分号; 不应切分
CREATE TABLE a (id INT);
INSERT INTO a VALUES (1), (2);
INSERT INTO b VALUES ('x;y', "z;w");
`
	got := SplitStatements(sql)
	if len(got) != 3 {
		t.Fatalf("statements = %d: %#v", len(got), got)
	}
	if got[1] != "INSERT INTO a VALUES (1), (2)" {
		t.Fatalf("second = %q", got[1])
	}
}

func TestSplitStatementsHashComment(t *testing.T) {
	got := SplitStatements("# comment;\nSELECT 1;")
	if len(got) != 1 || got[0] != "SELECT 1" {
		t.Fatalf("got = %#v", got)
	}
}

func TestSplitStatementsEmpty(t *testing.T) {
	if got := SplitStatements("  -- only comment\n"); len(got) != 0 {
		t.Fatalf("got = %#v", got)
	}
}
