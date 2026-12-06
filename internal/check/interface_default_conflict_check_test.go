package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckCrossModuleInterfaceDefaultConflicts(t *testing.T) {
	dir := t.TempDir()
	donor := `module cdefs;
export interface A {
    func pick(int a): string { return "A"; }
}
export interface B {
    func pick(int a): string { return "B"; }
}
export interface Over {
    func pick(int a): string { return "int"; }
    func pick(string a): string { return "str"; }
}
export interface Left extends Over {}
export interface Right extends Over {}
export interface Narrow extends A {
    func pick(int a): string { return "narrow"; }
}
`
	if err := os.WriteFile(filepath.Join(dir, "cdefs.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	valid := `import cdefs;
class Diamond implements cdefs.Left, cdefs.Right {}
class Overloads implements cdefs.Over {}
class Derived implements cdefs.A, cdefs.Narrow {}
class Declares implements cdefs.A, cdefs.B {
    func pick(int a): string { return "own"; }
}
enum Shade implements cdefs.Left, cdefs.Right {
    Dark;
}
let s = Overloads().pick("s");
`
	if _, diags := Source(file, valid, classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("overloads, diamonds and overrides must pass: %v", diags)
	}
	cases := map[string]string{
		"import cdefs;\nclass Both implements cdefs.A, cdefs.B {}\n":                                   "class Both inherits multiple defaults for pick from A and B; class must override",
		"import cdefs;\nenum Both implements cdefs.A, cdefs.B {\n    X;\n}\n":                          "enum Both inherits multiple defaults for pick from A and B; enum must override",
		"import cdefs;\ninterface Local extends cdefs.B {}\nclass Both implements cdefs.A, Local {}\n": "class Both inherits multiple defaults for pick from A and B; class must override",
	}
	for src, want := range cases {
		_, diags := Source(file, src, classCheckOpts(dir))
		found := false
		for _, d := range diags {
			if d.Severity == SeverityError && strings.Contains(d.Message, want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("%q: want %q, got %v", src, want, diags)
		}
	}
}
