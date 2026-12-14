package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestIoAccessPredicatesAcrossCachedAndBuiltPaths(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "data.txt")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geblang.yaml": "name: ioaccess\nversion: 0.0.1\n",
		"app.gb": `module app;
import io;
import pathlib;
export func main(list<string> args): int {
    let target = args[0];
    let p = pathlib.Path(target);
    io.println([io.isReadable(target), io.isWritable(target), p.isReadable(), p.isWritable(), p.isFile(), io.isReadable(target + ".missing")]);
    return 0;
}
`,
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
	want := "[true, true, true, true, true, false]\n"
	for _, args := range [][]string{{"-m", "app", target}, {"-m", "app", target}, {"--disable-vm", "-m", "app", target}} {
		if got := run(bin, args...); got != want {
			t.Fatalf("%v: got %q, want %q", args, got, want)
		}
	}
	out := filepath.Join(dir, "ioaccess")
	if output, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for name := range files {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(cacheRoot); err != nil {
		t.Fatal(err)
	}
	if got := run(out, target); got != want {
		t.Fatalf("built binary: got %q, want %q", got, want)
	}
}
