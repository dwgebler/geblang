package check

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckCrossModuleOverloadNoMatchNamesReceiver(t *testing.T) {
	dir := t.TempDir()
	donor := "module ovres;\n\nexport class Base {\n    func only(int x): string { return \"b\"; }\n    func two(int x): string { return \"i\"; }\n    func two(string s): string { return \"s\"; }\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "ovres.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	src := `import ovres;
class Child extends ovres.Base {
    func only(int x): string { return "c"; }
}
class Plain extends ovres.Base {}
Child c = Child();
Plain p = Plain();
let a = c.only("x");
let b = p.two(true);
`
	_, diags := Source(file, src, classCheckOpts(dir))
	for _, want := range []string{"no matching overload for Child.only: got (string)", "no matching overload for Plain.two: got (bool)"} {
		if !diagnosticsMention(diags, want) {
			t.Fatalf("expected %q, got %v", want, diags)
		}
	}
}
