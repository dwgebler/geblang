package check

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckRejectsLinksToUnexportedTypes(t *testing.T) {
	dir := t.TempDir()
	donor := "module lvdonor;\n\nclass Hidden {}\ninterface Secret {}\nexport class Shown {}\nexport interface Open {}\nexport type Leak = Hidden;\nexport type LeakI = Secret;\nexport type ShownAlias = Shown;\n"
	if err := os.WriteFile(filepath.Join(dir, "lvdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	cases := map[string]string{
		"import lvdonor;\nclass X extends lvdonor.Hidden {}\n":                          `parent class "lvdonor.Hidden" is not declared`,
		"import lvdonor as d;\nclass X extends d.Leak {}\n":                             `parent class "d.Leak" is not declared`,
		"from lvdonor import Leak;\nclass X extends Leak {}\n":                          `parent class "Leak" is not declared`,
		"import lvdonor as d;\ntype L = d.Hidden;\nclass X extends L {}\n":              `parent class "L" is not declared`,
		"import lvdonor as d;\nclass X implements d.Secret {}\n":                        `interface "d.Secret" is not declared`,
		"import lvdonor as d;\nclass X implements d.LeakI {}\n":                         `interface "d.LeakI" is not declared`,
		"import lvdonor as d;\ninterface I extends d.Open, d.Secret {}\n":               `parent interface "d.Secret" is not declared`,
		"import lvdonor as d;\nexport interface I extends d.LeakI {}\n":                 `parent interface "d.LeakI" is not declared`,
		"import lvdonor as d;\nexport class X extends d.Shown implements d.Secret {}\n": `interface "d.Secret" is not declared`,
	}
	for src, want := range cases {
		_, diags := Source(file, src, classCheckOpts(dir))
		if !diagnosticsMention(diags, want) {
			t.Fatalf("%q: expected %q, got %v", src, want, diags)
		}
	}
	ok := "import lvdonor as d;\nclass A extends d.ShownAlias implements d.Open {}\ninterface I extends d.Open {}\nfunc f(d.Hidden h): void {}\n"
	if _, diags := Source(file, ok, classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("exported links must pass: %v", diags)
	}
}
