package bytecode_test

import "testing"

func TestParityRedirectToStdoutHandleDoesNotRecurse(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
let mem = io.memory();
let restore = io.redirectStdout(mem);
let inner = io.redirectStdout(io.stdout());
io.println("direct");
inner();
io.println("captured");
restore();
io.println("after: " + io.toString(mem).trim());
`)
	want := "direct\nafter: captured\n"
	if ev != want || vm != want {
		t.Fatalf("redirect to stdout handle:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
