package main

import (
	"os"
	"path/filepath"
	"testing"
)

const commentOnlyBodies = `import io;

class Silent { /* nothing yet */ }

func ack(any id): void { /* no-op */ }

func call(callable cb, dict<string, any> opts): string {
    cb(1);
    return opts["kind"];
}

func main(): void {
    ack(1);
    io.println(call(func(any h): void { /* never used */ }, {"kind": "stream"}));
    try {
        io.println("body");
    } finally {
        # nothing to clean up
    }
    let empty = [ /* none */ ];
    io.println(empty.length());
}

main();
`

func TestFmt_CommentOnlyBodies_StayInsideAndProgramRuns(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	path := filepath.Join(dir, "app.gb")
	if err := os.WriteFile(path, []byte(commentOnlyBodies), 0o644); err != nil {
		t.Fatal(err)
	}

	out, code := runIn(dir, bin, "fmt", "--check", "app.gb")
	vm, _ := runIn(dir, bin, "app.gb")
	eval, _ := runIn(dir, bin, "--disable-vm", "app.gb")

	if code != 0 || out != "" {
		t.Fatalf("fmt --check: exit %d %q, want the comment-only bodies already canonical", code, out)
	}
	if want := "stream\nbody\n0\n"; vm != want || eval != want {
		t.Fatalf("run: vm %q, evaluator %q, want %q", vm, eval, want)
	}
}
