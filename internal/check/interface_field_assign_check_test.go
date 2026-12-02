package check

import (
	"os"
	"path/filepath"
	"testing"
)

const interfaceFieldAssignDonor = "module ifadonor;\nexport interface Named {\n    string tag;\n}\nexport interface Counted extends Named {\n    int n;\n}\n"

func interfaceFieldAssignDiagnostics(t *testing.T, source string) []Diagnostic {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ifadonor.gb"), []byte(interfaceFieldAssignDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), source, classCheckOpts(dir))
	return diags
}

func TestInterfaceFieldsAssignableFromOutside(t *testing.T) {
	source := `import ifadonor;
interface Named {
    string tag;
}
interface Counted extends Named {
    int n;
}
class Direct implements Named {}
class Deep implements Counted {}
class Remote implements ifadonor.Counted {}
let d = Direct();
d.tag = "a";
let e = Deep();
e.tag = "b";
e.n = 1;
e.n += 2;
let r = Remote();
r.tag = "c";
r.n = 3;
r.n *= 2;
`
	if diags := interfaceFieldAssignDiagnostics(t, source); hasError(diags) {
		t.Fatalf("interface fields must be assignable: %v", diags)
	}
}

func TestInterfaceFieldWritesAreTypeChecked(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"interface Counted {\n    int n;\n}\ninterface Sub extends Counted {}\nclass C implements Sub {}\nlet c = C();\nc.n = \"s\";\n", "cannot assign string to int field C.n"},
		{"import ifadonor;\nclass C implements ifadonor.Counted {}\nlet c = C();\nc.n = \"s\";\n", "cannot assign string to int field C.n"},
		{"interface Named {\n    string tag;\n}\nclass C implements Named {\n    func tag(): string { return \"m\"; }\n}\nlet c = C();\nc.tag = \"x\";\n", "C.tag is a method and cannot be assigned; declare a callable field to swap behaviour"},
	} {
		if diags := interfaceFieldAssignDiagnostics(t, tc.source); !diagnosticsMention(diags, tc.want) {
			t.Fatalf("source %q: expected %q, got %v", tc.source, tc.want, diags)
		}
	}
}
