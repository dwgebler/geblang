package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestNestedFunctionOrder_CachedRunEvaluatorAndBuiltBinaryAgree(t *testing.T) {
	// Arrange
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: nested_order\nversion: 0.0.0\n",
		"helpers.gb": `module helpers;
export func parity(int n): string {
    func even(int k): bool { if (k == 0) { return true; } return odd(k - 1); }
    func odd(int k): bool { if (k == 0) { return false; } return even(k - 1); }
    return even(n) ? "even" : "odd";
}
export class Base {
    func walk(int n): string {
        func down(int k): string { if (k == 0) { return "0"; } return "${k}" + up(k - 1); }
        func up(int k): string { return "^" + down(k); }
        return down(n);
    }
}
`,
		"app.gb": `module app;
import helpers;
import io;
class Child extends helpers.Base {}
export func main(): void {
    func early(): string { return late(); }
    try { early(); } catch (RuntimeError e) { io.println(e.message); }
    func late(): string { return "late"; }
    io.println(helpers.parity(9));
    io.println(Child().walk(2));
    io.println(early());
}
`,
		"runner.gb": "import app; app.main();\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "\"late\" is not declared\nodd\n2^1^0\nlate\n"
	run := func(executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != want {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
	}

	// Act and Assert
	for _, args := range [][]string{{"run", "runner.gb"}, {"run", "runner.gb"}, {"--disable-vm", "runner.gb"}} {
		run(bin, args...)
	}
	cache, err := filepath.Glob(filepath.Join(cacheRoot, "*", "*.gbc"))
	if err != nil || len(cache) == 0 {
		t.Fatalf("cache files=%v, error=%v", cache, err)
	}
	executable := filepath.Join(dir, "nested-order")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, name := range []string{"helpers.gb", "app.gb", "runner.gb"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(executable)
}
