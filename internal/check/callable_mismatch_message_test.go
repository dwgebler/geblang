package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckCallableMismatchNamesTheSignature(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	src := `type IntFn = func(int): int;

func apply(IntFn f): int { return f(1); }
func label(string s): int { return s.length(); }
func gen<T>(T x): string { return "g"; }

apply(label);
apply((string s, int n) => 1);
apply(gen);
IntFn v = label;
list<IntFn> xs = [label];
`

	// Act
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))

	// Assert
	var errs []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			errs = append(errs, d.Message)
		}
	}
	joined := strings.Join(errs, "\n")
	for _, want := range []string{
		"got (func(string): int), expected (func(int): int)",
		"got (func(string, int)), expected (func(int): int)",
		"got (func(T): string), expected (func(int): int)",
		"cannot assign func(string): int to IntFn v",
		"cannot use func(string): int as func(int): int element of list xs",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("errors %v, want one containing %q", errs, want)
		}
	}
}
