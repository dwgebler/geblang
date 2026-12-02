package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheck_NonLiteralFieldDecoratorArgument_IsAnErrorAtItsPosition(t *testing.T) {
	dir := t.TempDir()
	source := "func boom(): int { return 3; }\nfunc scaled(int k, int v): int { return v * k; }\nclass A {\n    @scaled(boom()) int x = 1;\n    @scaled(2) static int y = 1;\n}\n"

	_, diags := Source(filepath.Join(dir, "main.gb"), source, classCheckOpts(dir))

	var errs []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			errs = append(errs, d.String())
		}
	}
	want := "4:13: error[type]: decorator @scaled: unsupported decorator argument expression boom(); arguments must be literals, literal collections, types or functions"
	if len(errs) != 1 || !strings.HasSuffix(errs[0], want) {
		t.Fatalf("errors %q, want exactly one ending %q", errs, want)
	}
}

func TestCheck_LiteralDecoratorArguments_AreClean(t *testing.T) {
	dir := t.TempDir()
	source := "class User {}\n@meta(-1, -2.5, [1, -2], {\"k\": true}, null, User, (int n) => n)\nfunc f(@tag(\"p\") int x): void {}\n"

	_, diags := Source(filepath.Join(dir, "main.gb"), source, classCheckOpts(dir))

	for _, d := range diags {
		if d.Severity == SeverityError {
			t.Fatalf("unexpected error %s", d.String())
		}
	}
}
