package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityForeignStaticOverloadNoMatch(t *testing.T) {
	dir := t.TempDir()
	donor := `module staticdonor;
export class Maker {
    static func make(string s): string { return "s:" + s; }
    static func make(int n): string { return "i:${n}"; }
}
`
	if err := os.WriteFile(filepath.Join(dir, "staticdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import staticdonor;
class Loud extends staticdonor.Maker {
    static func make(bool b): string { return "b"; }
}
class Louder extends Loud {}
func probe(callable f): void {
    try { io.println(f()); } catch (Error e) { io.println("${e.class}: ${e.message}"); }
}
any a = [1];
probe(func(): any { return [Loud.make("x"), Loud.make(1), Loud.make(true), Louder.make(2)]; });
probe(func(): any { return Loud.make(a); });
probe(func(): any { let m = Loud.make; return m(a); });
probe(func(): any { return Louder.make(a); });
`
	want := "[\"s:x\", \"i:1\", \"b\", \"i:2\"]\n" +
		"RuntimeError: no matching overload for Loud.make\n" +
		"RuntimeError: no matching overload for Loud.make\n" +
		"RuntimeError: no matching overload for Louder.make\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
