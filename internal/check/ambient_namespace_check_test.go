package check

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/evaluator"
)

func ambientNamespaceErrors(t *testing.T, src string) []string {
	t.Helper()
	dir := t.TempDir()
	opts := classCheckOpts(dir)
	opts.NativeSymbols = evaluator.NativeModuleSymbols()
	_, diags := Source(filepath.Join(dir, "main.gb"), src, opts)
	var errs []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			errs = append(errs, d.Message)
		}
	}
	return errs
}

func TestCheck_UnknownStringOrBytesStaticWithoutImport_IsRejected(t *testing.T) {
	for _, prelude := range []string{"", "import string;\nimport bytes;\n"} {
		// Arrange
		src := prelude + "string.nosuch();\nlet b = bytes.nosuch(1);\n"
		want := []string{"string has no exported member nosuch", "bytes has no exported member nosuch"}

		// Act
		errs := ambientNamespaceErrors(t, src)

		// Assert
		if strings.Join(errs, "\n") != strings.Join(want, "\n") {
			t.Fatalf("prelude %q: errors %q, want %q", prelude, errs, want)
		}
	}
}

func TestCheck_KnownStringAndBytesStaticsWithoutImport_StayClean(t *testing.T) {
	// Arrange
	src := "import io;\nio.println(string.compare(\"a\", \"b\"));\nio.println(bytes.fromHex(\"00\").toHex());\nio.println(string.type);\nlet f = string.fromCodePoint;\nio.println(f(65));\n"

	// Act
	errs := ambientNamespaceErrors(t, src)

	// Assert
	if len(errs) != 0 {
		t.Fatalf("unexpected errors %q", errs)
	}
}
