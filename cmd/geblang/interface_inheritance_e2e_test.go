package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const interfaceInheritanceDonor = `module iidonor;
export interface Holder<T> {
    func take(T v): string { return "took"; }
    func hold(any v): any { return v as T; }
}
export interface Titled<A> extends Holder<A> {}
export type IntTitled = Titled<int>;
export interface Named {
    string tag;
}
export interface Tagged extends Named {
    int rank;
}
export interface Doer {
    func typed(int v): string { return "typed ${v}"; }
}
type FBase = FRoot;
export class FMid extends FBase {}
export class FRoot {
    func root(): string { return "root"; }
}
`

const interfaceInheritanceMid = `module iimid;
import iidonor;
export class MidDoer implements iidonor.Doer {}
`

const interfaceInheritanceApp = `module app;
import io;
import reflect;
import iidonor;
import iimid;
class Item {}
class Child extends iimid.MidDoer {}
interface Deep<D> extends iidonor.Titled<D> {}
interface Fixed extends iidonor.IntTitled {}
class Bound implements Deep<int> {}
class ViaAlias implements Fixed {}
class Raw implements Deep {}
class Tag implements iidonor.Tagged {
    func Tag(any rank) {
        this.tag = "t";
        this.rank = rank;
    }
}
func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}
export func main(): void {
    any s = "s";
    io.println([attempt(func(): any { return Bound().take(s); }), attempt(func(): any { return Bound().hold(Item()); })]);
    io.println([attempt(func(): any { return ViaAlias().take(s); }), Raw().take("s")]);
    io.println([Tag(1).tag, attempt(func(): any { return Tag("x"); }), reflect.fields(Tag).map(func(any f): string { return f["name"]; })]);
    let typed = Child().typed;
    io.println([Child().typed(1), typed(2), attempt(func(): any { return typed(s); })]);
    io.println(iidonor.FMid().root());
}
`

func TestInterfaceInheritanceAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: interface_inheritance\nversion: 0.0.0\n",
		"iidonor.gb":   interfaceInheritanceDonor,
		"iimid.gb":     interfaceInheritanceMid,
		"app.gb":       interfaceInheritanceApp,
		"runner.gb":    "import app;\napp.main();\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "[\"Bound.take expects int for parameter 'v', got string\", \"cannot cast Item to int\"]\n" +
		"[\"ViaAlias.take expects int for parameter 'v', got string\", \"took\"]\n" +
		"[\"t\", \"cannot assign string to int field Tag.rank\", [\"rank\", \"tag\"]]\n" +
		"[\"typed 1\", \"typed 2\", \"MidDoer.typed expects int for parameter 'v', got string\"]\n" +
		"root\n"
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
	executable := filepath.Join(dir, "interface-inheritance")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, name := range []string{"iidonor.gb", "iimid.gb", "app.gb", "runner.gb"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(executable)
}
