package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const inheritedOverloadClasses = `
class Formatter {
    func format(string s): string { return "s"; }
    func format(int n): string { return "i"; }
}
class Loud extends Formatter {
    func format(string s): string { return "L"; }
}
class Quiet extends Loud {
    func format(bool b): string { return "b"; }
}
`

func overloadErrors(diags []Diagnostic) []string {
	var out []string
	for _, d := range diags {
		if strings.Contains(d.Message, "no matching overload") {
			out = append(out, d.Message)
		}
	}
	return out
}

func TestCheckAcceptsInheritedOverloads(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := inheritedOverloadClasses + `
interface Describer {
    func describe(int n): string;
    func describe(string s): string;
}
class BaseDescriber {
    func describe(int n): string { return "i"; }
}
class FullDescriber extends BaseDescriber implements Describer {
    func describe(string s): string { return "s"; }
}
class Box<T> {
    func put(T value): string { return "box"; }
}
class StringBox extends Box<string> {
    func put(string value, int times): string { return "times"; }
}
Loud loud = Loud();
let a = loud.format(42);
let b = loud.format("x");
Quiet quiet = Quiet();
let c = quiet.format(1);
let d = quiet.format(true);
let e = quiet.format("y");
let f = StringBox().put("g");
`
	_, diags := Source(file, src, classCheckOpts(dir))
	if hasError(diags) {
		t.Fatalf("inherited overloads must not be rejected statically: %v", diags)
	}
}

func TestCheckStillRejectsCallNoInheritedOverloadAccepts(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := inheritedOverloadClasses + `
Quiet quiet = Quiet();
let a = quiet.format(1.5f);
`
	_, diags := Source(file, src, classCheckOpts(dir))
	errs := overloadErrors(diags)
	if len(errs) != 1 || !strings.Contains(errs[0], "no matching overload for Quiet.format: got (float)") {
		t.Fatalf("expected one no-matching-overload error, got %v", diags)
	}
}

func TestCheckInheritedOverloadsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	donor := "module ovdonor;\n\nexport class Formatter {\n    func format(string s): string { return \"s\"; }\n    func format(int n): string { return \"i\"; }\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "ovdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	src := `import ovdonor;
class Loud extends ovdonor.Formatter {
    func format(string s): string { return "L"; }
}
Loud loud = Loud();
let a = loud.format(42);
let b = loud.format("x");
`
	_, diags := Source(file, src, classCheckOpts(dir))
	if hasError(diags) {
		t.Fatalf("cross-module inherited overloads must not be rejected statically: %v", diags)
	}
	_, diags = Source(file, src+"let c = loud.format(true);\n", classCheckOpts(dir))
	errs := overloadErrors(diags)
	if len(errs) != 1 || !strings.Contains(errs[0], "no matching overload for Loud.format: got (bool)") {
		t.Fatalf("expected one no-matching-overload error, got %v", diags)
	}
}
