package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityNullableArgumentsToMethods(t *testing.T) {
	source := `import io;
class Local {
    func Local() {}
    func put(int v): string { return "put ${v}"; }
    func anyOf(any v): string { return "any ${v}"; }
    static func make(int v): string { return "make ${v}"; }
}
class Child extends Local {}
class Box<T> {
    func Box() {}
    func put(T v): string { return "box ${v}"; }
}
class Held<T> {
    T v;
    func Held(T v) { this.v = v; }
}
func f(int v): int { return v; }
?int n = 3;
?int none = null;
int r = f(n);
io.println(r);
io.println(Local().put(n));
io.println(Local().anyOf(n));
io.println(Local().anyOf(none));
io.println(Local.make(n));
io.println(Local().put(v: n));
io.println(Child().put(n));
io.println(Box<int>().put(n));
io.println(Box<any>().put(n));
io.println(Box<?int>().put(none));
io.println(Held<int>(n).v);
try {
    Local().put(none);
} catch (TypeError e) {
    io.println("TypeError");
}
try {
    Box<int>().put(none);
} catch (TypeError e) {
    io.println("TypeError");
}
`
	ev, vm := parityOutputs(t, source)
	want := "3\nput 3\nany 3\nany null\nmake 3\nput 3\nput 3\nbox 3\nbox 3\nbox null\n3\nTypeError\nTypeError\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator %q vm %q want %q", ev, vm, want)
	}
}

func TestParityNullableArgumentsToImportedMethods(t *testing.T) {
	dir := t.TempDir()
	donor := `module nadonor;
export class Shelf {
    func Shelf() {}
    func put(int v): string { return "put ${v}"; }
    static func make(int v): string { return "make ${v}"; }
}
export class Crate<T> {
    func Crate() {}
    func put(T v): string { return "crate ${v}"; }
}
`
	if err := os.WriteFile(filepath.Join(dir, "nadonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import nadonor;
from nadonor import Shelf, Crate;
class RemoteChild extends nadonor.Shelf {}
?int n = 4;
?int none = null;
io.println(nadonor.Shelf().put(n));
io.println(Shelf.make(n));
io.println(RemoteChild().put(n));
io.println(Crate<int>().put(n));
try {
    RemoteChild().put(none);
} catch (TypeError e) {
    io.println("TypeError");
}
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "put 4\nmake 4\nput 4\ncrate 4\nTypeError\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator %q vm %q want %q", ev, vm, want)
	}
}
