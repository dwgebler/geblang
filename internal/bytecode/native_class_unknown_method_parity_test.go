package bytecode_test

import "testing"

func TestTypedNativeReceiverUnknownMethod_ReportsTheMethodOnBothBackends(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, t.TempDir(), `import io;
import process;
process.Result typed = process.run("true", []);
let inferred = process.run("true", []);
for (any receiver in [typed, inferred]) {
    try { receiver.ok(); } catch (RuntimeError e) { io.println(e.message); }
}
try { typed.ok(); } catch (RuntimeError e) { io.println(e.message); }
io.println(typed.isOk());
`)

	want := "unknown method Result.ok\nunknown method Result.ok\nunknown method Result.ok\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
