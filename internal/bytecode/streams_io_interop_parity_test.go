package bytecode_test

import "testing"

func TestParityIoAcceptsStreamsWrapper(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import streams;
class Tagged extends streams.IOStream {
    func Tagged(any handle) { parent(handle); }
}
let w = streams.memory("ab");
io.write(w, "c");
io.writeln(w, "d");
io.println([io.toString(w), io.read(streams.memory("xyz"), 2), io.readAll(Tagged(io.memory("sub")))]);
`)
	want := "[\"abcd\\n\", \"xy\", \"sub\"]\n"
	if ev != want || vm != want {
		t.Fatalf("io with streams wrapper:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityStreamsHelpersAcceptNativeHandles(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import streams;
let out = streams.memory();
let native = io.memory();
let sink = io.memory();
let counts = [streams.copy(io.memory("hello"), out), streams.copyN(io.memory("abcdef"), native, 4)];
let teed = streams.tee(io.memory("tee"), sink).read(10);
io.println([counts, out.toString(), io.toString(native), streams.readAll(io.memory("all")), streams.limit(io.memory("abcdef"), 3).read(10), streams.buffer(io.memory("buf")).read(10), teed, io.toString(sink)]);
try {
    streams.copy({"a": 1}, out);
} catch (TypeError e) {
    io.println(e.message);
}
`)
	want := "[[5, 4], \"hello\", \"abcd\", \"all\", \"abc\", \"buf\", \"tee\", \"tee\"]\nstreams: expected an io handle or an object with __read/__write methods, got dict\n"
	if ev != want || vm != want {
		t.Fatalf("streams with native handles:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
