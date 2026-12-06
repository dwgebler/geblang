package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReflectResolve_ForwardReferenceInSameFile(t *testing.T) {
	source := `import io;
import reflect;

func here(): void {}

func lookup(): string {
    return "${reflect.resolveClass(here, "LateC")} ${reflect.resolveEnum(here, "Late")}";
}

func tag(any cls): any {
    io.println("decorating: ${reflect.resolveClass(cls, "Svc")} ${reflect.resolveClass(cls, "Other")}");
    return cls;
}

io.println("top before: ${reflect.resolveClass(here, "LateC")} ${reflect.resolveEnum(here, "Late")}");
io.println("fn before: " + lookup());
try {
    io.println(LateC);
} catch (Error e) {
    io.println("plain before: " + e.message);
}

class LateC {}
enum Late { A }
class Other {}

@tag
class Svc {}

io.println("top after: ${reflect.resolveClass(here, "LateC")} ${reflect.resolveEnum(here, "Late")}");
io.println("fn after: " + lookup());
io.println(reflect.resolveClass(here, "Svc"));
`
	ev, vm := parityOutputs(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "top before: null null\n" +
		"fn before: null null\n" +
		"plain before: \"LateC\" is not declared\n" +
		"decorating: null <class Other>\n" +
		"top after: <class LateC> <enum Late>\n" +
		"fn after: <class LateC> <enum Late>\n" +
		"<class Svc>\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}

func TestReflectResolve_ForwardReferenceDuringModuleLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fwd", "mod.gb")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	module := `module fwd.mod;
import reflect;

export func probe(): void {}

let earlyClass = reflect.resolveClass(probe, "Later");
let earlyQualified = reflect.resolveClass(probe, "fwd.mod.Later");
let earlyEnum = reflect.resolveEnum(probe, "LateEnum");

export func early(): string {
    return "${earlyClass} ${earlyQualified} ${earlyEnum}";
}

export class Later {}
export enum LateEnum { A }
`
	if err := os.WriteFile(path, []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import reflect;
import fwd.mod as m;
io.println(m.early());
io.println(reflect.resolveClass(m.probe, "Later") == m.Later);
io.println(reflect.resolveClass(m.probe, "fwd.mod.Later") == m.Later);
io.println(reflect.resolveEnum(m.probe, "LateEnum") == m.LateEnum);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "null null null\ntrue\ntrue\ntrue\n"; vm != want {
		t.Fatalf("got %q, want %q", vm, want)
	}
}
