package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const unknownFieldMessageDonor = `module ufmdonor;

export class Base {
    int n = 1;
    func poke(): void { this.zip += 1; }
}
`

func TestUnknownFieldMessageEveryAccessParity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ufmdonor.gb"), []byte(unknownFieldMessageDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import ufmdonor as donor;

class C {
    int x = 1;
    func bump(): void { this.nope++; }
}
class D extends C {}
class Local extends donor.Base {}

func show(string tag, any f): void {
    try {
        f();
    } catch (Error e) {
        io.println("${tag}: ${typeof(e)}: ${e.message}");
    }
}

any c = C();
any d = D();
any b = donor.Base();
any l = Local();
show("read", () => c.nope);
show("write", () => { c.nope = 1; });
show("compound", () => { c.nope += 1; });
show("postfix", () => { c.nope++; });
show("prefix", () => { --c.nope; });
show("method", () => { c.bump(); });
show("subclass", () => { d.nope *= 2; });
show("foreign read", () => b.nope);
show("foreign write", () => { b.nope = 1; });
show("foreign method", () => { b.poke(); });
show("local read", () => l.nope);
show("local compound", () => { l.nope -= 1; });
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("unknown field messages diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "read: RuntimeError: C has no field nope\n" +
		"write: RuntimeError: C has no field nope\n" +
		"compound: RuntimeError: C has no field nope\n" +
		"postfix: RuntimeError: C has no field nope\n" +
		"prefix: RuntimeError: C has no field nope\n" +
		"method: RuntimeError: C has no field nope\n" +
		"subclass: RuntimeError: D has no field nope\n" +
		"foreign read: RuntimeError: Base has no field nope\n" +
		"foreign write: RuntimeError: Base has no field nope\n" +
		"foreign method: RuntimeError: Base has no field zip\n" +
		"local read: RuntimeError: Local has no field nope\n" +
		"local compound: RuntimeError: Local has no field nope\n"
	if ev != want {
		t.Fatalf("unknown field messages output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}
