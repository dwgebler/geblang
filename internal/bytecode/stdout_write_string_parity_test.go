package bytecode_test

import "testing"

func TestParityStdoutWriteRequiresString(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import io as out;
func direct(): void { io.stdoutWrite(5); }
func aliased(): void { out.stdoutWrite([1]); }
func deferred(): void { defer io.stdoutWrite(3.5); io.println("body"); }
for (fn in [direct, aliased, deferred]) {
    try { fn(); } catch (Error e) { let top = e.stackTrace().first(); io.println("${typeof(e)}: ${e.message} @${top.function()}:${top.line()}"); }
}
io.stdoutWrite("ok\n");
io.print(42);
io.println("");
`)
	want := "RuntimeError: io.stdoutWrite expects a string argument @direct:3\nRuntimeError: out.stdoutWrite expects a string argument @aliased:4\nbody\nRuntimeError: io.stdoutWrite expects a string argument @deferred:5\nok\n42\n"
	if ev != want || vm != want {
		t.Fatalf("stdoutWrite strings:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
