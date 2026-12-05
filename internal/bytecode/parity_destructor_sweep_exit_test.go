package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const destructorSweepExitDonor = `module destructor_sweep_exit_donor;
import io;
import sys;

export class Closer {
    int code;
    func Closer(int code) { this.code = code; }
    func ~Closer() { io.println("closer ${this.code}"); sys.exit(this.code); }
}
`

func TestParityDestructorExitAtProgramEnd(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "destructor_sweep_exit_donor.gb"), []byte(destructorSweepExitDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, source, want string
		code               int
	}{
		{"normal end", `import io; import sys;
class A { func ~A() { io.println("dtor"); sys.exit(7); } }
let a = A();
io.println("end");`, "end\ndtor\n", 7},
		{"explicit zero exit", `import io; import sys;
class A { func ~A() { io.println("dtor"); sys.exit(7); } }
let a = A();
sys.exit(0);`, "dtor\n", 7},
		{"non-zero main exit wins", `import io; import sys;
class A { func ~A() { io.println("dtor"); sys.exit(7); } }
let a = A();
sys.exit(3);`, "dtor\n", 3},
		{"last destructor exit wins", `import io; import sys;
class A { func ~A() { io.println("dtor A"); sys.exit(7); } }
class B { func ~B() { io.println("dtor B"); sys.exit(8); } }
let a = A(); let b = B();`, "dtor B\ndtor A\n", 7},
		{"remaining destructors run", `import io; import sys;
class A { func ~A() { io.println("dtor A"); } }
class B { func ~B() { io.println("dtor B"); sys.exit(8); } }
let a = A(); let b = B();`, "dtor B\ndtor A\n", 8},
		{"cross-module class", `import io; import destructor_sweep_exit_donor as donor;
let c = donor.Closer(9);
io.println("end");`, "end\ncloser 9\n", 9},
		{"del mid-program still exits", `import io; import sys;
class A { func ~A() { io.println("dtor"); sys.exit(5); } }
func f(): void { A a = A(); del a; io.println("unreached"); }
f();`, "dtor\n", 5},
	}
	for _, c := range cases {
		evOut, evCode, vmOut, vmCode := exitParityOutputs(t, dir, c.source)
		if evOut != c.want || evCode != c.code {
			t.Fatalf("%s evaluator: exit %d output %q, want exit %d output %q", c.name, evCode, evOut, c.code, c.want)
		}
		if vmOut != c.want || vmCode != c.code {
			t.Fatalf("%s vm: exit %d output %q, want exit %d output %q", c.name, vmCode, vmOut, c.code, c.want)
		}
	}
}
