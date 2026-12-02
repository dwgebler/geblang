package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReflectLocation_OverloadSetIsNullAndNameLookupsAreExact(t *testing.T) {
	dir := t.TempDir()
	donor := `module ovdonor;
export func dov(int x): int { return x; }
export func dov(string x): string { return x; }
export func dsingle(int x): int { return x; }
export class Animal {}
`
	if err := os.WriteFile(filepath.Join(dir, "ovdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import reflect;
import ovdonor;
from ovdonor import dov;
func ov(int x): int { return x; }
func ov(string x): string { return x; }
func tag(any fn): any { return fn; }
@tag
func dec(int x): int { return x; }
@tag
func dec(string x): string { return x; }
func single(int x): int { return x; }
func top(): int { return 1; }
class Shape {}
any f = ov;
io.println(reflect.location(ov));
io.println(reflect.location(f));
io.println(reflect.location(dec));
io.println(reflect.location(reflect.function("ov")));
io.println(reflect.location(ovdonor.dov));
io.println(reflect.location(dov));
io.println(reflect.location(reflect.function("ovdonor.dov")));
io.println(reflect.location(single));
io.println(reflect.location(ovdonor.dsingle));
io.println(reflect.function("Top"));
io.println(reflect.function("top") != null);
io.println(reflect.function("OV"));
io.println(reflect.class("shape"));
io.println(reflect.class("Shape") != null);
io.println(reflect.class("ovdonor.animal"));
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	want := `null
null
null
null
null
null
null
{"column": 1, "line": 12, "module": ""}
{"column": 8, "line": 4, "module": "ovdonor"}
null
true
null
null
true
null
`
	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}
