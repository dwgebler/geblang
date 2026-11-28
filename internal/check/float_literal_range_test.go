package check_test

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/check"
)

func TestCheckRejectsOversizedFloatLiteralsInMethodCalls(t *testing.T) {
	huge := "1" + strings.Repeat("0", 330)
	file := filepath.Join(t.TempDir(), "methods.gb")
	source := "class C { func C() {} func m(float v): void {} static func s(float v): void {} }\nC().m(" + huge + ");\nC.s(" + huge + ");\n"
	_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
	lines := map[int]bool{}
	for _, d := range diags {
		if strings.Contains(d.Message, "is too large for float") {
			lines[d.Line] = true
		}
	}
	if !lines[2] || !lines[3] {
		t.Fatalf("method and static call literals not both rejected: %v", diags)
	}
}
