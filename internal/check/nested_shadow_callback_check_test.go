package check

import (
	"path/filepath"
	"testing"
)

func TestCheck_NestedFunctionShadowingTopLevel_HintsArrowFromOwnSignature(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := `func cb(func(int): int fn): int { return fn(1); }
func o(): int {
    func cb(func(string): int fn): int { return fn("abc"); }
    return cb((s) => s.length());
}
`

	// Act
	_, diags := Source(file, src, classCheckOpts(dir))

	// Assert
	for _, d := range diags {
		if d.Severity == SeverityError {
			t.Errorf("unexpected error: %s", d.Message)
		}
	}
}
