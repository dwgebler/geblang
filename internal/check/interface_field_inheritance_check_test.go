package check

import (
	"os"
	"path/filepath"
	"testing"
)

const interfaceFieldCheckDonor = "module icfdonor;\nexport interface Named {\n    string tag;\n}\nexport interface Titled extends Named {}\nexport interface IntTag {\n    int tag;\n}\n"

func TestCheckInterfaceFieldsAcrossChains(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "icfdonor.gb"), []byte(interfaceFieldCheckDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	accepted := `import icfdonor;
interface Named {
    string tag;
}
interface Titled extends Named {
    string title;
}
interface Again {
    string tag;
}
class Person implements Titled, Again {
    func Person() {
        this.tag = "t";
        this.title = "x";
    }
}
class Remote implements icfdonor.Titled, Again {}
class Own implements Titled, icfdonor.IntTag {
    string tag;
}
string a = Person().tag;
string b = Remote().tag;
`
	if _, diags := Source(file, accepted, classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("inherited interface fields must not be rejected: %v", diags)
	}
	want := "class X inherits field tag from Named (string) and IntTag (int) with conflicting types"
	for _, src := range []string{
		"interface Named {\n    string tag;\n}\ninterface Titled extends Named {}\ninterface IntTag {\n    int tag;\n}\nclass X implements Titled, IntTag {}\n",
		"import icfdonor;\nclass X implements icfdonor.Titled, icfdonor.IntTag {}\n",
		"import icfdonor;\ninterface Sub extends icfdonor.Titled {}\nclass X implements Sub, icfdonor.IntTag {}\n",
	} {
		_, diags := Source(file, src, classCheckOpts(dir))
		if !diagnosticsMention(diags, want) {
			t.Fatalf("source %q: expected a field conflict error, got %v", src, diags)
		}
	}
}
