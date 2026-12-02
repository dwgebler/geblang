package check

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckReportsCrossModuleLinkKindMismatch(t *testing.T) {
	dir := t.TempDir()
	donor := "module lkdonor;\n\nexport class SomeClass {}\nexport interface SomeInterface {}\nexport type ClassAlias = SomeClass;\nexport type IfaceAlias = SomeInterface;\n"
	if err := os.WriteFile(filepath.Join(dir, "lkdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	cases := map[string]string{
		"import lkdonor;\nclass X implements lkdonor.SomeClass {}\n":                      `"lkdonor.SomeClass" is not an interface`,
		"import lkdonor as kb;\nclass Y extends kb.SomeInterface {}\n":                    `"kb.SomeInterface" is not a class`,
		"import lkdonor;\nclass X implements lkdonor.ClassAlias {}\n":                     `"lkdonor.ClassAlias" is not an interface`,
		"from lkdonor import IfaceAlias;\nclass Y extends IfaceAlias {}\n":                `"IfaceAlias" is not a class`,
		"import lkdonor;\ntype Local = lkdonor.SomeClass;\nclass X implements Local {}\n": `"Local" is not an interface`,
	}
	for src, want := range cases {
		_, diags := Source(file, src, classCheckOpts(dir))
		if !diagnosticsMention(diags, want) {
			t.Fatalf("%q: expected %q, got %v", src, want, diags)
		}
	}
	ok := "import lkdonor as kb;\nclass A extends kb.ClassAlias implements kb.SomeInterface, kb.IfaceAlias {}\n"
	if _, diags := Source(file, ok, classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("matching kinds must pass: %v", diags)
	}
}
