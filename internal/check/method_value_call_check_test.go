package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckCallsThroughMethodValues(t *testing.T) {
	dir := t.TempDir()
	donor := `module mvdonor;
export class Remote {
    func go(int a, int b): int { return a + b; }
    static func make(int n): Remote { return Remote(); }
}
`
	if err := os.WriteFile(filepath.Join(dir, "mvdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	prelude := `import mvdonor;
interface Greeter {
    func greet(string who): string { return who; }
}
class C implements Greeter {
    func m(int v): int { return v; }
    func o(int v): int { return v; }
    func o(string s): int { return 1; }
    func sum(int ...xs): int { return 0; }
    static func make(int n): C { return C(); }
}
class Sub extends C {}
let c = C();
Greeter g = c;
let own = c.m;
func inherited = Sub().m;
const over = c.o;
let greet = c.greet;
let viaIface = g.greet;
let total = c.sum;
let remote = mvdonor.Remote().go;
let make = C.make;
let remoteMake = mvdonor.Remote.make;
let rebound = c.m;
rebound = c.o;
any opaque = c.m;
`
	valid := prelude + `let ok = [own(1), inherited(2), over(1), over("a"), greet("x"), viaIface("y"), total(), total(1, 2), remote(1, 2), make(1), remoteMake(2)];
rebound("x");
opaque("x");
func shadow(): void {
    let own = func(string s): int { return 1; };
    own("x");
}
`
	if _, diags := Source(file, valid, classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("valid method-value calls must pass: %v", diags)
	}
	cases := map[string]string{
		`own("x");`:                     "C.m expects int for parameter 'v', got string",
		`inherited("x");`:               "Sub.m expects int for parameter 'v', got string",
		`over(true);`:                   "no matching overload for C.o: got (bool)",
		`greet(1);`:                     "C.greet expects string for parameter 'who', got int",
		`viaIface(1);`:                  "Greeter.greet expects string for parameter 'who', got int",
		`total(1, "x");`:                "C.sum expects int for parameter 'xs', got string",
		`remote(1);`:                    "no matching overload for mvdonor.Remote.go",
		`remote(1, 2, 3);`:              "no matching overload for mvdonor.Remote.go",
		`own(zz: 1);`:                   "no matching overload for C.m",
		`make("x");`:                    "C.make expects int for parameter 'n', got string",
		`remoteMake("x");`:              "mvdonor.Remote.make expects int for parameter 'n', got string",
		`[1].map(own)[0]; own(v: "s");`: "C.m expects int for parameter 'v', got string",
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
