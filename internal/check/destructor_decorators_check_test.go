package check

import (
	"strings"
	"testing"
)

func TestDecoratedDestructorChecksClean(t *testing.T) {
	source := "import io;\nimport shapes;\nfunc note(any f, string label): any { return f; }\n" +
		"class C {\n    /** Cleanup. */\n    @note(\"d\")\n    @shapes.Tag\n    func ~C() {\n        io.println(\"bye\");\n    }\n}\n"
	for _, d := range lintDiagnostics(t, source) {
		if d.Severity == SeverityError || d.Rule == "unused-import" {
			t.Fatalf("unexpected diagnostic %+v", d)
		}
	}
}

func TestDestructorDecoratorArgumentErrorsAreReported(t *testing.T) {
	source := "func note(any f, string label): any { return f; }\nclass C {\n    @note(missingName)\n    func ~C() {}\n}\n"
	for _, d := range lintDiagnostics(t, source) {
		if d.Severity == SeverityError && d.Line == 3 && strings.Contains(d.Message, "missingName") {
			return
		}
	}
	t.Fatalf("missing decorator argument error in %+v", lintDiagnostics(t, source))
}
