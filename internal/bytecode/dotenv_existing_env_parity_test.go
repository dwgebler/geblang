package bytecode_test

import "testing"

func TestParityDotenvKeepsExistingVariables(t *testing.T) {
	t.Setenv("GEB_PARITY_DOTENV", "shell")
	ev, vm := parityOutputsStdlib(t, `import io;
import dotenv;
import sys;
dotenv.apply({"GEB_PARITY_DOTENV": "file", "GEB_PARITY_DOTENV_NEW": "file"});
io.println([sys.getenv("GEB_PARITY_DOTENV"), sys.getenv("GEB_PARITY_DOTENV_NEW")]);
`)
	want := "[\"shell\", \"file\"]\n"
	if ev != want || vm != want {
		t.Fatalf("dotenv precedence:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
