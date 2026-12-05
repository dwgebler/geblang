package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const uncaughtFaultDonor = `module uncaughtfaultdonor;
import io;
export func fault(): int {
    defer io.println("donor defer");
    int z = 0;
    return 1 // z;
}
export func items(): generator<int> {
    defer io.println("donor gen defer");
    yield 1;
    int z = 0;
    yield 1 // z;
}
export class Thing {
    func Thing() {
        defer io.println("donor ctor defer");
        int z = 0;
        io.println(1 // z);
    }
}
`

func TestParityUncaughtFaultRunsCleanup(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "uncaughtfaultdonor.gb"), []byte(uncaughtFaultDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	prelude := `import io;
import json;
import uncaughtfaultdonor;
func gen(): generator<int> {
    defer io.println("gen defer");
    try { yield 1; yield 2; } finally { io.println("gen finally"); }
}
func faulty(): generator<int> {
    defer io.println("faulty defer");
    yield 1;
    int z = 0;
    yield 1 // z;
}
func deep(int n): int {
    defer io.println("deep defer ${n}");
    if (n == 0) { int z = 0; return 1 // z; }
    return 1 + deep(n - 1);
}
class C {
    func C() { defer io.println("ctor defer"); int z = 0; io.println(1 // z); }
    func m(): int { defer io.println("method defer"); list<int> xs = []; return xs[3]; }
}
class D extends C { func D() { } }
async func task(): int {
    defer io.println("task defer");
    for (x in gen()) { int z = 0; return 1 // z; }
    return 0;
}
func run(string c): void {
    defer io.println("run defer");
    for (x in gen()) {
        if (c == "native") { json.parse("{bad"); }
        if (c == "nested") { deep(2); }
        if (c == "ctor") { C(); }
        if (c == "inherited") { D().m(); }
        if (c == "cross") { uncaughtfaultdonor.fault(); }
        if (c == "crossgen") { for (y in uncaughtfaultdonor.items()) { io.println("y ${y}"); } }
        if (c == "crossctor") { uncaughtfaultdonor.Thing(); }
        if (c == "gen") { for (y in faulty()) { io.println("y ${y}"); } }
        if (c == "async") { await task(); }
        if (c == "throw") { throw ValueError("user"); }
        if (c == "callback") { [1].map(func(int v): int { defer io.println("cb defer"); int z = 0; return v // z; }); }
    }
}
`
	for _, c := range []string{"native", "nested", "ctor", "inherited", "cross", "crossgen", "crossctor", "gen", "async", "throw", "callback", "top"} {
		call := "run(\"" + c + "\");\n"
		if c == "top" {
			call = "for (x in gen()) { int z = 0; io.println(x // z); }\n"
		}
		ev, vm, evErr, vmErr := parityModulesDirWithErrors(t, dir, prelude+call)
		if evErr == nil || vmErr == nil {
			t.Fatalf("%s: want an uncaught error on both backends, got evaluator %v, vm %v", c, evErr, vmErr)
		}
		if ev != vm || evErr.Error() != vmErr.Error() {
			t.Fatalf("%s: evaluator\n%s%v\nvm\n%s%v", c, ev, evErr, vm, vmErr)
		}
		if c != "top" && !strings.Contains(vm, "run defer\n") || !strings.Contains(vm, "gen finally\n") {
			t.Fatalf("%s: cleanup did not run:\n%s", c, vm)
		}
	}
}
