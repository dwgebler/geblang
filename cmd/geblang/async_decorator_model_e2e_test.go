package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAsyncDecoratorModelAcrossCachedAndBuiltPaths(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/crossmodule/async_decorator_model_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	app := `module app;
import io;
import async_decorator_model_donor as donor;
from async_decorator_model_donor import plus, five, asyncPlain, kind;

class Account {
    int base = 10;
    @plus async func m(int x): int { return x + this.base; }
    @five async func f5(int x): int { return x; }
    @asyncPlain async func ap(int x): int { return x + this.base; }
    @plus static async func st(int x): int { return x + 1000; }
}
class Kid extends donor.Ledger { func Kid() { this.base = 80; } }
@plus async func top(int x): int { return x + 500; }
@kind async func seen(int x): int { return x; }
func nested(int x): any {
    @plus async func n(int y): int { return y * 2; }
    return n(x);
}
async func inTask(): int { return await Account().m(3); }

export func main(list<string> args): int {
    let mv = Account().m;
    let kmv = Kid().m;
    io.println([typeof(top(1)), typeof(Account().f5(1)), typeof(nested(1)), await seen(1)]);
    io.println([await Account().m(1), await Account().f5(1), await Account().ap(1), await Account.st(1), await top(1), await nested(3), await mv(2), await inTask()]);
    io.println([await Kid().m(1), await Kid().ap(1), await donor.Ledger.st(1), await donor.donorTop(1), await donor.donorFive(1), await donor.donorNested(3), await kmv(4)]);
    return 0;
}
`
	files := map[string]string{
		"geblang.yaml":                   "name: asyncmodel\nversion: 0.0.1\n",
		"async_decorator_model_donor.gb": string(donor),
		"app.gb":                         app,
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
	want := "[Task, Task, Task, int]\n[12, 5, 111, 1002, 502, 7, 13, 14]\n[82, 181, 2002, 702, 5, 10, 85]\n"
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
	out := filepath.Join(dir, "asyncmodel")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, dir)
	if built, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	if got := run(out); got != want {
		t.Fatalf("built binary: got %q, want %q", got, want)
	}
}
