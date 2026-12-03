package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func narrowingDiagnostics(t *testing.T, src string) []string {
	t.Helper()
	dir := t.TempDir()
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))
	var out []string
	for _, d := range diags {
		out = append(out, d.Message)
	}
	return out
}

func TestCheckAssignInNarrowedBranchUsesDeclaredType(t *testing.T) {
	src := `class Shape {}
class Circle extends Shape {}
func pick(any input): any {
    any value = input;
    if (value instanceof string) {
        value = null;
    }
    return value;
}
func nullable(?string s): ?string {
    if (s != null) {
        s = null;
    }
    return s;
}
func andChain(any a, any b): any {
    if (a instanceof string && b instanceof int) {
        a = b;
        a += 1;
    }
    return a;
}
func base(Shape s): Shape {
    if (s instanceof Circle) {
        s = Shape();
    }
    return s;
}
func plain(any v): any {
    v = null;
    return v;
}
`
	if diags := narrowingDiagnostics(t, src); len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
}

func TestCheckAssignInNarrowedBranchStillRejectsDeclaredMismatch(t *testing.T) {
	src := `class Shape {}
class Circle extends Shape {}
func g(?string s): void {
    if (s != null) {
        s = 5;
    }
}
func m(Shape s): void {
    if (s instanceof Circle) {
        s = "x";
    }
}
`
	diags := strings.Join(narrowingDiagnostics(t, src), "\n")
	for _, want := range []string{"cannot assign int to ?string s", "cannot assign string to Shape s"} {
		if !strings.Contains(diags, want) {
			t.Fatalf("missing %q in:\n%s", want, diags)
		}
	}
}

func TestCheckNarrowingFollowsAssignedValue(t *testing.T) {
	cases := map[string]string{
		"same block": `func f(any v): string {
    if (v instanceof string) {
        v = 5;
        return v.upper();
    }
    return "";
}
`,
		"and chain": `func f(any a, bool ok): string {
    if (a instanceof string && ok) {
        a = 5;
        return a.upper();
    }
    return "";
}
`,
	}
	for name, src := range cases {
		diags := strings.Join(narrowingDiagnostics(t, src), "\n")
		if !strings.Contains(diags, "int has no method upper") {
			t.Fatalf("%s: expected the assigned int type to apply, got:\n%s", name, diags)
		}
	}
}

func TestCheckAssignmentDropsNarrowingAfterJoin(t *testing.T) {
	cases := map[string]string{
		"nested block": `func f(any v): string {
    if (v instanceof string) {
        if (v.length() > 0) {
            v = 5;
        }
        return v.upper();
    }
    return "";
}
`,
		"while body": `func f(any v): string {
    if (v instanceof string) {
        while (v.length() > 0) {
            v = 5;
        }
        return v.upper();
    }
    return "";
}
`,
		"for update": `func f(any v): string {
    if (v instanceof int) {
        for (int i = 0; i < 2; v = "s") {
            i++;
        }
        return v.upper();
    }
    return "";
}
`,
		"nested narrowing": `class Shape {}
class Circle extends Shape {
    func radius(): int { return 1; }
}
func f(any v): any {
    if (v instanceof Shape) {
        if (v instanceof Circle) {
            v = 5;
        }
        return v;
    }
    return null;
}
`,
		"closure": `func f(any v): string {
    if (v instanceof string) {
        let g = func(): void { v = 9; };
        g();
        return v.upper();
    }
    return "";
}
`,
	}
	for name, src := range cases {
		if diags := narrowingDiagnostics(t, src); len(diags) != 0 {
			t.Fatalf("%s: unexpected diagnostics: %v", name, diags)
		}
	}
}

func TestCheckLoopAssignmentRevertsNarrowingForEarlierReads(t *testing.T) {
	src := `func f(any v): int {
    if (v instanceof int) {
        int total = 0;
        while (total < 3) {
            total += v.upper();
            v = "s";
        }
        return total;
    }
    return 0;
}
`
	for _, d := range narrowingDiagnostics(t, src) {
		if strings.Contains(d, "int has no method upper") {
			t.Fatalf("read before a loop-body assignment must not keep the narrowing: %s", d)
		}
	}
}
