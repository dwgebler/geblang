package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckAssertThrowsMessageMustBeAString(t *testing.T) {
	dir := t.TempDir()
	src := `import test;

class Boom {
    func Boom() { throw ValueError("ctor"); }
}

class A extends test.Test {
    func ok(): void {
        this.assertThrows(() => { throw ValueError("x"); }, "x");
        this.assertThrows(Boom);
        this.assertThrowsOf(Boom, ValueError, "ctor");
        this.assertThrowsOf(() => { throw ValueError("x"); }, "ValueError");
    }

    func swapped(): void {
        this.assertThrows(ValueError, () => { throw ValueError("x"); });
    }

    func numericMessage(): void {
        this.assertThrowsOf(() => { throw ValueError("x"); }, ValueError, 5);
    }
}
`

	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))

	var errs []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			errs = append(errs, d.Message)
		}
	}
	joined := strings.Join(errs, "\n")
	if len(errs) != 2 || !strings.Contains(joined, "A.assertThrows: got (ValueError, func())") || !strings.Contains(joined, "A.assertThrowsOf: got (func(), ValueError, int)") {
		t.Fatalf("errors %v, want the swapped and numeric-message calls rejected", errs)
	}
}
