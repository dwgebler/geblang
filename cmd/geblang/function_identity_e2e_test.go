package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFunctionIdentityAcrossModulesCachedAndBuilt(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: fn_identity\nversion: 0.0.0\n",
		"holder.gb": `module holder;
any slot = null;
export func echo(any f): any { return f; }
export func keep(any f): void { slot = f; }
export func current(): any { return slot; }
export func same(any a, any b): bool { return a is b; }
`,
		"app.gb": `module app;
import io;
import holder;
func hello(): string { return "hi"; }
export func main(): void {
    holder.keep(hello);
    io.println("${holder.echo(hello) is hello} ${holder.current() is hello} ${holder.same(hello, hello)} ${holder.echo(hello)()}");
}
`,
		"runner.gb": "import app; app.main();\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const want = "true true true hi\n"
	run := func(executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != want {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
	}
	for _, args := range [][]string{{"run", "runner.gb"}, {"run", "runner.gb"}, {"--disable-vm", "runner.gb"}} {
		run(bin, args...)
	}
	executable := filepath.Join(dir, "fn-identity")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, name := range []string{"holder.gb", "app.gb", "runner.gb"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(executable)
}
