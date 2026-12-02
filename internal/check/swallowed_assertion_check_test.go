package check

import (
	"path/filepath"
	"testing"
)

func TestCheckWarnsOnSwallowedTestAssertions(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main_test.gb")
	src := `import test;

class Base extends test.Test {
    func fail(string m): void {}
}

class T extends test.Test {
    @test
    func a(): void {
        try {
            run();
            this.fail("x");
        } catch (Error e) {
        }
        try {
            this.assertEquals(1, 2);
        } catch (AssertionError e) {
        }
        try {
            this.assertTrue(false);
        } catch {
        }
        try {
            this.assertNull(1);
        } catch (any e) {
        }
        try {
            if (true) {
                try {
                    this.assertFalse(true);
                } catch (RuntimeError e) {
                }
            }
        } catch (ValueError | Error e) {
        }
    }

    @test
    func notFlagged(): void {
        try {
            this.fail("x");
        } catch (RuntimeError e) {
        }
        try {
            run();
        } catch (Error e) {
            this.fail("in catch");
        }
        try {
            let f = func(): void { this.fail("deferred"); };
        } catch (Error e) {
        }
        try {
            this.skip("no");
        } catch (Error e) {
        }
    }
}

class Own extends Base {
    @test
    func overridden(): void {
        try {
            this.fail("own");
        } catch (Error e) {
        }
    }
}

class Plain {
    func fail(string m): void {}
    func f(): void {
        try {
            this.fail("plain");
        } catch (Error e) {
        }
    }
}

func run(): void {}
`
	opts := classCheckOpts(dir)
	opts.Lint = true
	_, diags := Source(file, src, opts)
	var lines []int
	for _, d := range diags {
		if d.Rule == "swallowed-assertion" {
			if d.Severity != SeverityWarning {
				t.Errorf("swallowed-assertion must be a warning: %+v", d)
			}
			lines = append(lines, d.Line)
		}
	}
	want := []int{12, 16, 20, 24, 30}
	if len(lines) != len(want) {
		t.Fatalf("swallowed-assertion lines %v, want %v; diagnostics: %v", lines, want, diags)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("swallowed-assertion lines %v, want %v", lines, want)
		}
	}
}
