package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestShadowedTypesAndRuntimeOverloadsAcrossCachedAndBuiltExecution(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	project := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: shadowapp\nversion: 0.0.0\n",
		"runner.gb":    "import app;\napp.main();\n",
		"base.gb": `module base;
export class Range { func low(): int { return 1; } }
export class NumRange extends Range { func low(): int { return 2; } }
export class Rock {}
`,
		"app.gb": `module app;
import io;
import base;
from base import NumRange, Range;
interface Shape { func area(): int; }
class Item implements Shape { func area(): int { return 1; } }
func hold<Item>(Item u): any { Shape s = u; return s; }
func numbers(): NumRange { return NumRange(); }
func low(Range r): int { return r.low(); }
func pick(base.Rock v): NumRange { return numbers(); }
func pick(Item v): Range { return Range(); }
class Kennel { string made; func Kennel(base.Rock v) { this.made = "rock"; } func Kennel(Item v) { this.made = "item"; } }
class Sub extends Kennel { func Sub(any v) { parent(v: v); } }
export func main(): void {
    any rock = base.Rock();
    try { hold(rock); io.println("stored"); } catch (TypeError e) { io.println(e.message); }
    io.println(low(numbers()));
    Range r = pick(rock);
    io.println(r.low());
    r = pick(v: Item());
    io.println(r.low());
    io.println(Kennel(rock).made);
    io.println(Sub(rock).made);
}
`,
	} {
		if err := os.WriteFile(filepath.Join(project, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "type error: cannot assign Rock to Shape\n2\n2\n1\nrock\nrock\n"
	run := func(path string, args ...string) {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = project
		if output, err := cmd.CombinedOutput(); err != nil || string(output) != want {
			t.Fatalf("%v: %v\noutput %q, want %q", cmd.Args, err, output, want)
		}
	}

	run(bin, "run", "runner.gb")
	if cached, err := filepath.Glob(filepath.Join(cacheRoot, "*", "*.gbc")); err != nil || len(cached) == 0 {
		t.Fatalf("expected cached bytecode: %v, files %v", err, cached)
	}
	run(bin, "run", "runner.gb")
	run(bin, "--disable-vm", "runner.gb")
	executable := filepath.Join(project, "shadow-app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = project
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	run(executable)
}
