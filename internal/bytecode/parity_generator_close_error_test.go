package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const generatorCloseErrorDonor = `module gencloseerrdonor;
import io;
export func g(): generator<int> {
    try { yield 1; yield 2; } finally {
        io.println("donor finally");
        throw ValueError("donor finally");
    }
}
export class Src {
    func each(): generator<int> { try { yield 1; } finally { throw TypeError("method finally"); } }
}
`

func TestParityGeneratorCloseErrorPropagates(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gencloseerrdonor.gb"), []byte(generatorCloseErrorDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	prelude := `import io;
import sys;
import collections;
import gencloseerrdonor;
func g(string mode): generator<int> {
    defer io.println("defer ${mode}");
    try { yield 1; yield 2; } finally {
        io.println("finally ${mode}");
        if (mode == "throw") { throw ValueError("from finally"); }
        if (mode == "exit") { sys.exit(9); }
    }
}
func outerGen(): generator<int> {
    for (v in g("throw")) { yield v; }
}
func retLoop(string mode): int {
    for (v in g(mode)) { return v; }
    return 0;
}
func deep(): void { int z = 0; io.println(1 // z); }
func bad(): void { throw ValueError("defer err"); }
func deferred(): void {
    defer bad();
    throw IOError("body");
}
class Sub extends gencloseerrdonor.Src {}
async func inTask(): int { for (v in g("throw")) { break; } return 1; }
func run(string m): void {
    if (m == "close") { let x = g("throw"); x.next(); x.close(); }
    if (m == "break") { for (v in g("throw")) {
        break;
    } }
    if (m == "continue") { for (v in g("throw")) { continue; } }
    if (m == "ret") { io.println(retLoop("throw")); }
    if (m == "throwThrough") { for (v in g("throw")) { throw IOError("body"); } }
    if (m == "faultThrough") { for (v in g("throw")) {
        deep();
    } }
    if (m == "exitThrough") { for (v in g("throw")) { sys.exit(3); } }
    if (m == "nested") { for (v in outerGen()) { break; } }
    if (m == "nestedClose") { let o = outerGen(); o.next(); o.close(); }
    if (m == "cross") { for (v in gencloseerrdonor.g()) { break; } }
    if (m == "crossClose") { let x = gencloseerrdonor.g(); x.next(); x.close(); }
    if (m == "inherited") { for (v in Sub().each()) { break; } }
    if (m == "task") { io.println(await inTask()); }
    if (m == "take") { for (v in collections.take(g("throw"), 1)) { io.println(v); } }
    if (m == "deferDuringThrow") { deferred(); }
    io.println("no error");
}
`
	for _, m := range []string{"close", "break", "continue", "ret", "throwThrough", "faultThrough", "exitThrough", "nested", "nestedClose", "cross", "crossClose", "inherited", "task", "take", "deferDuringThrow"} {
		source := prelude + `try {
    run("` + m + `");
} catch (ValueError | TypeError e) {
    io.println("caught ${e.message}");
    io.println(e.stackTrace().toString());
}
run("` + m + `");
`
		ev, vm, evErr, vmErr := parityModulesDirWithErrors(t, dir, source)
		if evErr == nil || vmErr == nil || ev != vm || evErr.Error() != vmErr.Error() {
			t.Fatalf("%s: evaluator\n%s%v\nvm\n%s%v", m, ev, evErr, vm, vmErr)
		}
	}
	for _, m := range []string{"closeExit", "breakExit", "retExit"} {
		mode := map[string]string{"closeExit": `let x = g("exit"); x.next(); x.close();`, "breakExit": `for (v in g("exit")) { break; }`, "retExit": `io.println(retLoop("exit"));`}[m]
		evOut, evCode, vmOut, vmCode := exitParityOutputs(t, dir, prelude+"try { "+mode+" } catch (any e) { io.println(\"wrong\"); }\nio.println(\"after\");\n")
		want := "finally exit\ndefer exit\n"
		if evOut != want || vmOut != want || evCode != 9 || vmCode != 9 {
			t.Fatalf("%s: evaluator exit %d %q, vm exit %d %q", m, evCode, evOut, vmCode, vmOut)
		}
	}
}
