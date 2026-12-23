package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const boundCallbackDonor = `module cbdonor;
import io;
import errors;

export func show(string label, Error e): void {
    let names = [];
    for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
    io.println("${label}: ${e.message} ${names}");
}

export class Scaler {
    int factor;
    func Scaler(int factor) { this.factor = factor; }
    func scale(int x): int { return x * this.factor; }
    func checked(int x): int {
        if (x == 2) {
            any z = 0;
            try { let q = 1 / z; } catch (Error e) { show("donor", e); }
        }
        return x;
    }
    func boom(int x): int {
        if (x == 2) { throw ValueError("boom ${x}"); }
        return x;
    }
}
`

const boundCallbackLocal = `import io;
import cbdonor;

class Local {
    int base;
    func Local(int base) { this.base = base; }
    func add(int x): int { return x + this.base; }
    func even(int x): bool { return x % 2 == 0; }
    func desc(int a, int b): int { return b - a; }
    func nested(int x): int {
        let parts = [x, 1].map(this.add);
        return parts[0] + parts[1];
    }
    func fail(int x): int {
        if (x == 3) { throw ValueError("bad ${x}"); }
        return x;
    }
}
let l = Local(10);
`

func TestParityBoundMethodCallbacksKeepResultsAndTraces(t *testing.T) {
	main := boundCallbackLocal + `io.println([1, 2, 3].map(l.add));
io.println([1, 2, 3, 4].filter(l.even));
io.println([3, 1, 2].sort(l.desc));
io.println([1, 2, 3].map(l.nested));
io.println([1, 2, 3].map(cbdonor.Scaler(3).scale));
io.println([1, 2, 3].map(cbdonor.Scaler(1).checked));
try { [1, 2, 3].map(l.fail); } catch (ValueError e) { cbdonor.show("caught", e); }
try { [1, 2, 3].map(cbdonor.Scaler(1).boom); } catch (ValueError e) { cbdonor.show("caught donor", e); }
for (let int i = 0; i < 3; i++) { io.println([i].map(l.add)); }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"cbdonor.gb": boundCallbackDonor}, main)
	if ev != vm {
		t.Fatalf("bound method callbacks diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "[11, 12, 13]\n[2, 4]\n[3, 2, 1]\n[22, 23, 24]\n[3, 6, 9]\n" +
		"donor: decimal division by zero [\"Scaler.checked:18\", \"<top level>:25\"]\n[1, 2, 3]\n" +
		"caught: bad 3 [\"Local.fail:15\", \"<top level>:26\"]\n" +
		"caught donor: boom 2 [\"Scaler.boom:23\", \"<top level>:27\"]\n[10]\n[11]\n[12]\n"
	if vm != want {
		t.Fatalf("output %q, want %q", vm, want)
	}
}

func TestParityUncaughtBoundMethodCallbackTrace(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cbdonor.gb"), []byte(boundCallbackDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := depthLimitOutputs(t, dir, boundCallbackLocal+"io.println([1, 2].map(l.nested));\n[1, 2, 3].map(l.fail);\n", 10000)
	want := "[22, 23]\nuncaught ValueError: bad 3\n  at Local.fail (line 15)\n  at <top level> (line 21)"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
	ev, vm = depthLimitOutputs(t, dir, "import cbdonor;\nlet s = cbdonor.Scaler(1);\n[1, 2, 3].map(s.boom);\n", 10000)
	want = "uncaught ValueError: boom 2\n  at Scaler.boom (cbdonor.gb:23)\n  at <top level> (line 3)"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
