package check

import (
	"strings"
	"testing"
)

func TestDecoratedEnumMethodChecksClean(t *testing.T) {
	source := "import io;\nimport shapes;\nfunc note(any f, string label): any { return f; }\n" +
		"enum Size {\n    Small, Large;\n\n    /** Label. */\n    @note(\"l\")\n    @shapes.Tag\n    func label(): string {\n        return this.variant;\n    }\n}\n" +
		"io.println(Size.Small.label());\n"
	for _, d := range lintDiagnostics(t, source) {
		if d.Severity == SeverityError || d.Rule == "unused-import" {
			t.Fatalf("unexpected diagnostic %+v", d)
		}
	}
}

func TestEnumMethodDecoratorArgumentErrorsAreReported(t *testing.T) {
	source := "func note(any f, string label): any { return f; }\nenum Size {\n    Small;\n    @note(missingName)\n    func label(): string { return \"s\"; }\n}\n"
	for _, d := range lintDiagnostics(t, source) {
		if d.Severity == SeverityError && d.Line == 4 && strings.Contains(d.Message, "missingName") {
			return
		}
	}
	t.Fatalf("missing decorator argument error in %+v", lintDiagnostics(t, source))
}

func TestCheckWarnsOnQualifiedDecoratorOnEnumMethod(t *testing.T) {
	source := "import aspects;\nenum Size {\n    Small;\n    @aspects.wrap\n    func label(): string { return \"s\"; }\n}\n"
	for _, d := range qualifiedDecoratorDiagnostics(t, source) {
		if d.Rule == "decorator" && d.Severity == SeverityWarning && d.Line == 4 && strings.HasPrefix(d.Message, "@aspects.wrap is metadata only") {
			return
		}
	}
	t.Fatalf("missing qualified decorator warning in %+v", qualifiedDecoratorDiagnostics(t, source))
}
