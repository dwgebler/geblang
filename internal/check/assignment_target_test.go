package check_test

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/check"
)

func TestCheckAnalyzesAssignmentTargetObjects(t *testing.T) {
	file := filepath.Join(t.TempDir(), "targets.gb")
	source := "class P { string n = \"a\"; list<int> xs = [0]; }\nP(1).n = \"x\";\nP(2).xs[0] = 1;\nlet p = P();\np.xs[P(3).xs[0]] = 2;\np.n += \"b\";\n"
	_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
	got := map[int]string{}
	for _, d := range diags {
		got[d.Line] += d.Message + ";"
	}
	for line, want := range map[int]string{2: "P constructor expects no arguments", 3: "P constructor expects no arguments", 5: "P constructor expects no arguments"} {
		if !strings.Contains(got[line], want) {
			t.Errorf("line %d: want %q, got %q", line, want, got[line])
		}
	}
	if msg, ok := got[6]; ok {
		t.Errorf("compound assignment to a valid field flagged: %q", msg)
	}
}
