package formatter_test

import (
	"strings"
	"testing"

	"geblang/internal/formatter"
)

func TestFormatFieldAndIndexIncrements(t *testing.T) {
	cases := []string{
		"c.x++;",
		"++c.x;",
		"--this.level;",
		"xs[i]--;",
		"rows[i++][j]++;",
		"let v = ++c.x + c.y--;",
		"let n = - --c.x;",
		"let m = - -x;",
		"let p = -(-x);",
	}
	for _, src := range cases {
		out, err := formatter.Format([]byte(src))
		if err != nil {
			t.Fatalf("Format(%q) errored: %v", src, err)
		}
		if got := strings.TrimRight(string(out), "\n"); got != src {
			t.Errorf("Format(%q) = %q", src, got)
		}
	}
}
