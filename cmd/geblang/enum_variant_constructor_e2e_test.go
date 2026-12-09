package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestEnumVariantConstructorValue_AcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	write := func(rel, content string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("geblang.yaml", "name: app\nversion: 0.0.0\n")
	write("evcdonor.gb", "module evcdonor;\nexport enum Res { Ok(string), Err(string) }\n")
	write("app.gb", `module app;
import io;
import evcdonor;
enum Local { Some(int), None }
export func main(): int {
    any local = Local.Some;
    io.println(local(1));
    any imported = evcdonor.Res.Ok;
    io.println(imported("x"));
    io.println(["y"].map(evcdonor.Res.Err));
    return 0;
}
`)
	want := "Local.Some(1)\nRes.Ok(x)\n[Res.Err(y)]\n"

	for i := 0; i < 2; i++ {
		run := exec.Command(bin, "run", "app.gb")
		run.Dir = dir
		out, err := run.CombinedOutput()
		if err != nil || string(out) != want {
			t.Fatalf("run %d: %v\n%q, want %q", i, err, out, want)
		}
	}
	built := filepath.Join(dir, "out", "app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", built, ".")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("geblang build: %v\n%s", err, out)
	}
	run := exec.Command(built)
	run.Dir = t.TempDir()
	out, err := run.CombinedOutput()

	if err != nil || string(out) != want {
		t.Fatalf("built binary: %v\n%q, want %q", err, out, want)
	}
}
