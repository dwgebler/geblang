package bytecode_test

import "testing"

func TestParityIoPrintAndCloseStreamsWrapper(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import streams;
class Tagged extends streams.IOStream {
    func Tagged(any handle) { parent(handle); }
}
let t = Tagged(io.memory("x"));
io.println(t);
io.print(t);
io.println("");
io.println([t]);
io.close(t);
io.println(t.isClosed());
t.close();
let m = streams.memory("q");
io.close(m);
m.close();
io.println(m.isClosed());
`)
	want := "<Tagged>\n<Tagged>\n[<Tagged>]\ntrue\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("io print/close streams wrapper:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
