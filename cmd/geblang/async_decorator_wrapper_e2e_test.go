package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAsyncDecoratorWrapperAcrossCachedAndBuiltPaths(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/crossmodule/async_decorator_wrapper_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	app := `module app;
import io;
import async_decorator_wrapper_donor as donor;
from async_decorator_wrapper_donor import boundAsync, closureAsync, nestedAsync;

class Account {
    int base = 10;
    @boundAsync async func am(int x): int { return x + this.base; }
    @closureAsync async func ca(int x): int { return x + this.base; }
    @nestedAsync async func na(int x): int { return x + this.base; }
    @boundAsync static async func st(int x): int { return x + 1000; }
}
class Kid extends donor.Ledger { func Kid() { this.base = 80; } }
@boundAsync async func top(int x): int { return x + 500; }
async func inTask(): int { return await Account().am(3); }

export func main(list<string> args): int {
    let mv = Account().am;
    let kmv = Kid().am;
    io.println([await Account().am(1), await Account().ca(1), await Account().na(1), await Account.st(1), await top(1), await mv(2), await inTask()]);
    io.println([await Kid().am(1), await Kid().ca(1), await donor.Ledger.st(1), await donor.donorTop(1), await kmv(4)]);
    return 0;
}
`
	files := map[string]string{
		"geblang.yaml":                     "name: asyncwrappers\nversion: 0.0.1\n",
		"async_decorator_wrapper_donor.gb": string(donor),
		"app.gb":                           app,
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	want := "[12, 14, 15, 1002, 502, 13, 14]\n[82, 84, 2002, 702, 85]\n"
	for _, check := range []struct {
		name string
		args []string
	}{
		{name: "cold VM", args: []string{"app.gb"}},
		{name: "cached VM", args: []string{"app.gb"}},
		{name: "evaluator", args: []string{"--disable-vm", "app.gb"}},
	} {
		if got := run(bin, check.args...); got != want {
			t.Fatalf("%s: got %q, want %q", check.name, got, want)
		}
	}
	if _, err := os.Stat(cacheRoot); err != nil {
		t.Fatalf("bytecode cache: %v", err)
	}
	out := filepath.Join(dir, "asyncwrappers")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, dir)
	if built, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	if got := run(out); got != want {
		t.Fatalf("built binary: got %q, want %q", got, want)
	}
}
