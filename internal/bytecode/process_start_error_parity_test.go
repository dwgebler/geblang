package bytecode_test

import "testing"

func TestParityMissingExecutableIsIOError(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import sys;
try { sys.run("geblang-no-such-binary", []); } catch (IOError e) { io.println("IOError"); }
try { sys.start("geblang-no-such-binary", []); } catch (IOError e) { io.println("IOError"); }
io.println(sys.run("sh", ["-c", "exit 2"])["code"]);
`)
	want := "IOError\nIOError\n2\n"
	if ev != want || vm != want {
		t.Fatalf("missing executable:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
