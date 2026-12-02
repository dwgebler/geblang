package check_test

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/check"
)

func TestCheckIncrementTargets(t *testing.T) {
	file := filepath.Join(t.TempDir(), "inc.gb")
	source := "class P { int n = 0; static int total = 0; list<int> xs = [0]; }\n" +
		"let p = P();\n" +
		"p.n++;\n" +
		"--p.n;\n" +
		"P.total++;\n" +
		"p.xs[0]--;\n" +
		"P(1).n++;\n" +
		"5++;\n" +
		"++(p.n + 1);\n" +
		"p?.n--;\n"
	_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
	got := map[int]string{}
	for _, d := range diags {
		got[d.Line] += d.Message + ";"
	}
	for line := 3; line <= 6; line++ {
		if msg, ok := got[line]; ok {
			t.Errorf("line %d: valid increment flagged: %q", line, msg)
		}
	}
	want := map[int]string{
		7:  "P constructor expects no arguments",
		8:  "++ needs a variable, field or index operand",
		9:  "++ needs a variable, field or index operand",
		10: "-- needs a variable, field or index operand",
	}
	for line, msg := range want {
		if !strings.Contains(got[line], msg) {
			t.Errorf("line %d: want %q, got %q", line, msg, got[line])
		}
	}
}
