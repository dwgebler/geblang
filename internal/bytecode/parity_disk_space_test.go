package bytecode_test

import (
	"strings"
	"testing"
)

func TestDiskSpaceAgreesOnBothRuntimes(t *testing.T) {
	source := `import io;
let s = io.diskSpace(".");
int total = s["total"];
int used = s["used"];
int available = s["available"];
io.println("${s.keys().sorted()} ${total > 0} ${used >= 0 && used <= total} ${available >= 0 && available <= total}");
try { io.diskSpace("no/such/dir"); } catch (IOError e) { io.println(e.message); }
try { let f = io.diskSpace as any; f(1); } catch (Error e) { io.println(e.message); }
`

	evaluator, vm := parityOutputsStdlib(t, source)

	if evaluator != vm {
		t.Fatalf("evaluator %q, vm %q", evaluator, vm)
	}
	want := "[\"available\", \"total\", \"used\"] true true true\ndiskSpace no/such/dir: no such file or directory\n"
	if !strings.HasPrefix(vm, want) || strings.Count(vm, "\n") != 3 {
		t.Fatalf("output %q, want it to start with %q and report the wrong argument type", vm, want)
	}
}
