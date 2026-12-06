package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckVariadicCalls(t *testing.T) {
	dir := t.TempDir()
	donor := `module vdonor;
export interface Tagger {
    func tags(string label, int ...xs): int { return 1; }
}
export class Remote implements Tagger {
    func sum(int ...xs): int { return 0; }
}
export func join(string sep, string ...parts): string { return sep; }
`
	if err := os.WriteFile(filepath.Join(dir, "vdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	prelude := `import vdonor;
from vdonor import join;
class C {
    func m(string label, int ...xs): int { return 1; }
    func o(int a): int { return 1; }
    func o(string label, int ...xs): int { return 2; }
}
class Sub extends C {}
func f(string label, int ...xs): int { return 1; }
list<any> anys = [1, 2];
list<int> ints = [1];
list<string> strs = ["a"];
`
	valid := prelude + `let a = [C().m("a"), C().m("a", 1, 2), Sub().m("a", 3), C().o(1), C().o("a", 1)];
let b = [C().m("a", ...anys), C().m("a", ...ints), C().m(...anys), C().m(...strs), C().m("a", xs: 1), C().m(label: "a")];
let c = [vdonor.Remote().sum(1, 2), vdonor.Remote().sum(...ints), vdonor.Remote().tags("a", 1), vdonor.join(",", "a", "b"), join(",", ...strs)];
let d = [f("a", ...anys), f("a", ...ints), f(...strs)];
`
	if _, diags := Source(file, valid, classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("valid variadic calls must pass: %v", diags)
	}
	cases := map[string]string{
		`C().m("a", 1, "x");`:              "C.m expects int for parameter 'xs', got string",
		`Sub().m("a", 1, "x");`:            "Sub.m expects int for parameter 'xs', got string",
		`C().m(1);`:                        "C.m expects string for parameter 'label', got int",
		`C().m("a", ...strs);`:             "C.m expects int for parameter 'xs', got string",
		`C().m("a", 1, ...strs);`:          "C.m expects int for parameter 'xs', got string",
		`C().m("a", xs: "x");`:             "C.m expects int for parameter 'xs', got string",
		`C().o("a", 1, "x");`:              "no matching overload for C.o: got (string, int, string)",
		`C().o(true);`:                     "no matching overload for C.o: got (bool)",
		`vdonor.Remote().sum(1, "x");`:     "vdonor.Remote.sum expects int for parameter 'xs', got string",
		`vdonor.Remote().sum(...strs);`:    "vdonor.Remote.sum expects int for parameter 'xs', got string",
		`vdonor.Remote().tags("a", true);`: "vdonor.Remote.tags expects int for parameter 'xs', got bool",
		`vdonor.join(",", "a", 2);`:        "vdonor.join expects string for parameter 'parts', got int",
		`join(",", ...ints);`:              "join expects string for parameter 'parts', got int",
		`f("a", ...strs);`:                 "f expects int for parameter 'xs', got string",
	}
	for call, want := range cases {
		_, diags := Source(file, prelude+call+"\n", classCheckOpts(dir))
		found := false
		for _, d := range diags {
			found = found || (d.Severity == SeverityError && strings.Contains(d.Message, want))
		}
		if !found {
			t.Fatalf("%s: want %q, got %v", call, want, diags)
		}
	}
}
