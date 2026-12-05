package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const branchDonor = `module branch_donor;
export func label(string s): string { return s; }
export class Base {
    ?string tag = null;
    string name = "n";
    func Base() {}
    func rename(string s): void { this.name = s; }
}
export class Derived extends Base {
    func Derived() { parent(); }
}
`

func TestCheckBranchValuesAcrossFieldsMethodsAndModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "branch_donor.gb"), []byte(branchDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import branch_donor;
from branch_donor import Derived, label;
class Local {
    ?string tag = null;
    string name = "n";
    func put(string s): void {}
}
class LocalChild extends Local {}
func run(bool yes, any v): void {
    Local l = LocalChild();
    l.name = yes ? "a" : 3;
    l.tag ??= yes ? 2 : "x";
    l.tag ??= yes ? v : "x";
    l.put(yes ? 1 : "x");
    LocalChild c = LocalChild();
    c.name = yes ? "a" : 4;
    c.put(yes ? "ok" : 5);
    Derived d = Derived();
    d.name = yes ? "a" : 6;
    d.tag ??= yes ? 7 : "x";
    d.rename(yes ? 8 : "x");
    branch_donor.label(yes ? 9 : "x");
    label(yes ? "ok" : 10);
    let parts = "a,b".split(yes ? 11 : ",");
}
`
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))
	want := []string{
		"cannot assign int to string field Local.name @11:7",
		"cannot assign int to ?string field Local.tag @12:7",
		"Local.put expects string for parameter 's', got int @14:7",
		"cannot assign int to string field LocalChild.name @16:7",
		"LocalChild.put expects string for parameter 's', got int @17:7",
		"cannot assign int to string field Derived.name @19:7",
		"cannot assign int to ?string field Derived.tag @20:7",
		"Derived.rename expects string for parameter 's', got int @21:7",
		"branch_donor.label expects string for parameter 's', got int @22:18",
		"label expects string for parameter 's', got int @23:5",
		"string.split expects string for parameter 'separator', got int @24:23",
	}
	if got := errorMessages(diags); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
