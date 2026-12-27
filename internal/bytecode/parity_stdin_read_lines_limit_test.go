package bytecode_test

import "testing"

func TestParityReadLinesLimitsStandardInput(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
io.withStdin("aaaa\nbbbb\n", func(): void {
    try {
        io.println(io.readLines(io.stdin(), 6));
    } catch (IOError e) {
        io.println(e.message);
    }
});
io.withStdin("aa\nbb\n", func(): void {
    io.println(io.readLines(io.stdin(), 6));
});
`)
	want := "stream data exceeds 6 bytes\n[\"aa\", \"bb\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
