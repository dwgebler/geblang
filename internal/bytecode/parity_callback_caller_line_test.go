package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const callerLineDonor = `module cldonor;
import io;
import errors;

export func show(Error e): void {
    let names = [];
    for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
    io.println(names);
}

func fail(): void { any z = 0; let q = 1 / z; }

export class Remote {
    func trace(int x): int { try { fail(); } catch (Error e) { show(e); } return x; }
    func boom(int x): int { fail(); return x; }
    func selfMap(): void { [1].map(this.trace); }
    func selfMapBoom(): void { [1].map(this.boom); }
}

export func apply(list<int> xs, any cb): any { return xs.map(cb); }
`

const callerLineLocal = `import io;
import errors;
import cldonor;

func fail(): void { any z = 0; let q = 1 / z; }
class Local {
    func trace(int x): int { try { fail(); } catch (Error e) { cldonor.show(e); } return x; }
    func pass(int x): bool { try { fail(); } catch (Error e) { cldonor.show(e); } return true; }
    func dflt(int x, int y = 2): int { try { fail(); } catch (Error e) { cldonor.show(e); } return x; }
    func vari(int ...xs): int { try { fail(); } catch (Error e) { cldonor.show(e); } return 1; }
    func cmp(int a, int b): int { try { fail(); } catch (Error e) { cldonor.show(e); } return a - b; }
    func boom(int x): int { fail(); return x; }
    func viaMap(): void { [1].map(this.trace); }
}
class Sub extends Local {}
class Box<T> {
    func gen<U>(U x): U { try { fail(); } catch (Error e) { cldonor.show(e); } return x; }
}
let l = Local();
`

func TestParityCallbackBoundMethodCallerLines(t *testing.T) {
	main := callerLineLocal + `[1].map(l.trace);
[1].map(Sub().trace);
[1].filter(l.pass);
[1].any(l.pass);
[1].find(l.pass);
[1].map(l.dflt);
[1].map(l.vari);
[3, 1].sort(l.cmp);
{1}.map(l.trace);
[1].map(Box<int>().gen);
l.viaMap();
func inner(): void {
    [1].map(l.trace);
    [1].reduce(func(int a, int b): int { return l.trace(b); }, 0);
}
inner();
`
	ev, vm := parityModuleOutputs(t, map[string]string{"cldonor.gb": callerLineDonor}, main)
	if ev != vm {
		t.Fatalf("callback caller lines diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `["fail:5", "Local.trace:7", "<top level>:20"]
["fail:5", "Local.trace:7", "<top level>:21"]
["fail:5", "Local.pass:8", "<top level>:22"]
["fail:5", "Local.pass:8", "<top level>:23"]
["fail:5", "Local.pass:8", "<top level>:24"]
["fail:5", "Local.dflt:9", "<top level>:25"]
["fail:5", "Local.vari:10", "<top level>:26"]
["fail:5", "Local.cmp:11", "<top level>:27"]
["fail:5", "Local.trace:7", "<top level>:28"]
["fail:5", "Box.gen:17", "<top level>:29"]
["fail:5", "Local.trace:7", "Local.viaMap:13", "<top level>:30"]
["fail:5", "Local.trace:7", "inner:32", "<top level>:35"]
["fail:5", "Local.trace:7", "<closure>:33", "inner:33", "<top level>:35"]
`
	if vm != want {
		t.Fatalf("output %q, want %q", vm, want)
	}
}

func TestParityCallbackBoundMethodCallerLinesCrossModule(t *testing.T) {
	main := callerLineLocal + `let r = cldonor.Remote();
r.selfMap();
cldonor.apply([1], l.trace);
cldonor.apply([1], r.trace);
func outer(): void {
    r.selfMap();
    cldonor.apply([1], l.trace);
}
outer();
try { r.selfMapBoom(); } catch (Error e) { cldonor.show(e); }
func viaApply(): void { cldonor.apply([1], l.boom); }
try { viaApply(); } catch (Error e) { cldonor.show(e); }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"cldonor.gb": callerLineDonor}, main)
	if ev != vm {
		t.Fatalf("cross-module callback caller lines diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `["fail:11", "Remote.trace:14", "Remote.selfMap:16", "<top level>:21"]
["fail:5", "Local.trace:7", "apply:20", "<top level>:22"]
["fail:11", "Remote.trace:14", "apply:20", "<top level>:23"]
["fail:11", "Remote.trace:14", "Remote.selfMap:16", "outer:25", "<top level>:28"]
["fail:5", "Local.trace:7", "apply:20", "outer:26", "<top level>:28"]
["fail:11", "Remote.boom:15", "Remote.selfMapBoom:17", "<top level>:29"]
["fail:5", "Local.boom:12", "apply:20", "viaApply:30", "<top level>:31"]
`
	if vm != want {
		t.Fatalf("output %q, want %q", vm, want)
	}
}

func TestParityUncaughtBoundMethodCallbackInFunction(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cldonor.gb"), []byte(callerLineDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := depthLimitOutputs(t, dir, callerLineLocal+"func run(): void {\n    [1].map(l.boom);\n}\nrun();\n", 10000)
	want := "uncaught RuntimeError: decimal division by zero\n  at fail (line 5)\n  at Local.boom (line 12)\n  at run (line 21)\n  at <top level> (line 23)"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
	ev, vm = depthLimitOutputs(t, dir, "import cldonor;\nfunc run(): void {\n    cldonor.Remote().selfMapBoom();\n}\nrun();\n", 10000)
	want = "uncaught RuntimeError: decimal division by zero\n  at fail (cldonor.gb:11)\n  at Remote.boom (cldonor.gb:15)\n  at Remote.selfMapBoom (cldonor.gb:17)\n  at run (line 3)\n  at <top level> (line 5)"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
