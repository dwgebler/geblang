package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const inheritedDefaultsSrc = `interface Named {
    func name(): string { return "named"; }
    func hi(): string { return "hi " + this.name(); }
}
interface Titled extends Named {
    func title(): string { return "title"; }
}
class Late extends Person {}
class Person implements Titled {}
Person p = Person();
let a = p.hi();
let b = p.title();
Late l = Late();
let c = l.hi();
`

func TestCheckSeesInheritedInterfaceDefaults(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	_, diags := Source(file, inheritedDefaultsSrc, classCheckOpts(dir))
	if hasError(diags) {
		t.Fatalf("inherited interface defaults must not be rejected: %v", diags)
	}
	_, diags = Source(file, inheritedDefaultsSrc+"let d = p.missing();\n", classCheckOpts(dir))
	if !diagnosticsMention(diags, "Person has no method missing") {
		t.Fatalf("expected an unknown-method error, got %v", diags)
	}
}

func TestCheckSeesInheritedInterfaceDefaultsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	donor := "module idonor;\n\nexport interface Named {\n    func hi(): string { return \"hi\"; }\n}\nexport interface Titled extends Named {}\n"
	if err := os.WriteFile(filepath.Join(dir, "idonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	src := "import idonor;\nclass Person implements idonor.Titled {}\nPerson p = Person();\nlet a = p.hi();\n"
	_, diags := Source(file, src, classCheckOpts(dir))
	if hasError(diags) {
		t.Fatalf("cross-module inherited defaults must not be rejected: %v", diags)
	}
}

func diagnosticsMention(diags []Diagnostic, text string) bool {
	for _, d := range diags {
		if strings.Contains(d.Message, text) {
			return true
		}
	}
	return false
}
