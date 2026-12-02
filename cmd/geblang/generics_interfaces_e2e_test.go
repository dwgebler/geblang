package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const genericsInterfacesDonor = `module gidonor;
export interface Named {
    func name(): string { return "named"; }
    func hi(): string { return "hi " + this.name(); }
}
export interface Titled extends Named {
    func name(): string { return "titled"; }
}
export interface Holder<T> {
    func hold(any v): any { return v as T; }
    func accepts(any v): bool { return v instanceof T; }
}
export class Box<T> {
    func get(any v): T { return v as T; }
    func accepts(any v): bool { return v instanceof T; }
}
export class SubX<X> extends Box<X> {}
export class Late extends Early implements Titled {}
export class Early {
    func early(): string { return "early"; }
}
export class Base {
    func pair(float x, int y): string { return "base pair"; }
    func only(int x): string { return "base only"; }
}
export class SomeClass {}
`

const genericsInterfacesApp = `module app;
import io;
import gidonor;
class Item {}
class Deep<Y> extends gidonor.SubX<Y> {}
class Person implements gidonor.Titled {}
class Raw<T> implements gidonor.Holder<T> {}
class IntHolder implements gidonor.Holder<int> {}
class Child extends gidonor.Base {
    func pair(float x, float y): string { return "child pair"; }
    func only(int x): string { return "child only"; }
}
func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}
export func main(): void {
    any child = Child();
    io.println([attempt(func(): any { return typeof(Deep().get(Item())); }), attempt(func(): any { return Deep<int>().get(Item()); })]);
    io.println([Person().hi(), gidonor.Late().hi(), gidonor.Late().early()]);
    io.println([attempt(func(): any { return typeof(Raw().hold(Item())); }), attempt(func(): any { return IntHolder().hold(Item()); })]);
    io.println([Raw().accepts(Item()), IntHolder().accepts(Item()), gidonor.Box().accepts(Item()), Deep<int>().accepts(Item())]);
    io.println([child.pair(1, 2), attempt(func(): any { return child.only("x"); })]);
}
`

func TestGenericsAndInterfacesAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: generics_interfaces\nversion: 0.0.0\n",
		"gidonor.gb":   genericsInterfacesDonor,
		"app.gb":       genericsInterfacesApp,
		"runner.gb":    "import app;\napp.main();\n",
		"badkind.gb":   "import io;\nimport gidonor as gd;\nclass X implements gd.SomeClass {}\nio.println(\"accepted\");\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "[\"Item\", \"cannot cast Item to int\"]\n" +
		"[\"hi titled\", \"hi titled\", \"early\"]\n" +
		"[\"Item\", \"cannot cast Item to int\"]\n" +
		"[true, false, true, false]\n" +
		"[\"base pair\", \"Child.only expects int for parameter 'x', got string\"]\n"
	run := func(want string, executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != want {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
	}
	for _, args := range [][]string{{"run", "runner.gb"}, {"run", "runner.gb"}, {"--disable-vm", "runner.gb"}} {
		run(want, bin, args...)
	}
	for _, args := range [][]string{{"run", "badkind.gb"}, {"run", "badkind.gb"}, {"--disable-vm", "badkind.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(output), `"gd.SomeClass" is not an interface`) {
			t.Fatalf("%v: want a kind error, got %v\n%s", cmd.Args, err, output)
		}
	}
	executable := filepath.Join(dir, "generics-interfaces")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, name := range []string{"gidonor.gb", "app.gb", "runner.gb", "badkind.gb"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(want, executable)
}
