package bytecode_test

import "testing"

func TestParityNativeObjectKindsAreTypes(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import log;
import streams;
func describe(io.IOStream s): string { return io.readAll(s); }
log.Logger logger = log.toStream(streams.memory());
any buffer = io.buffer();
io.println([describe(io.memory("x")), logger instanceof log.Logger, buffer instanceof io.IOStream]);
try { io.IOStream wrong = buffer as io.IOStream; } catch (TypeError e) { io.println(e.message); }
`)
	want := "[\"x\", true, false]\ncannot cast IOBuffer to io.IOStream\n"
	if ev != want || vm != want {
		t.Fatalf("native object types:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
