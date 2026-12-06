package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

var reflectGenericFixture = map[string]string{
	"geblang.yaml": "name: reflectgeneric\nversion: 0.0.1\n",
	"rgapp/types.gb": `module rgapp.types;
export class Pair<V, K> {}
export class Item {}
export class CursorPage<T> {}
export interface Store<T, ID> {
    func get(ID id): ?T;
}
export enum Level: int {
    Low = 1,
    High = 2
}
export enum Shape {
    Circle(float),
    Rect(float, list<Item>),
    Dot
}
`,
	"rgbase.gb": `module rgbase;
import rgapp.types as g;
from rgapp.types import Pair as Duo, Shape as Form;
export class Page<T> extends g.CursorPage<T> {}
export class Nested extends Duo<list<g.Item>, dict<string, ?g.Item>> {}
export func handler(): Form {
    return Form.Dot;
}
`,
	"rgchild.gb": `module rgchild;
import rgbase;
export class Final extends rgbase.Page<string> {}
`,
	"rgforward.gb": `module rgforward;
import reflect;
export func probe(): void {}
let early = "${reflect.resolveClass(probe, "Later")} ${reflect.resolveClass(probe, "rgforward.Later")} ${reflect.resolveEnum(probe, "LateEnum")}";
export func earlyResults(): string {
    return early;
}
export class Later {}
export enum LateEnum { A }
`,
}

// runReflectGenericApp runs app.gb cold, cached, on the evaluator and as a built binary.
func runReflectGenericApp(t *testing.T, app string) map[string]string {
	t.Helper()
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "rgapp"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"app.gb": app}
	for name, source := range reflectGenericFixture {
		files[name] = source
	}
	writeFixtureFiles(t, dir, files)
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %s %v: %v\n%s", path, args, err, out)
		}
		return string(out)
	}
	out := filepath.Join(dir, "reflectgeneric")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	return map[string]string{
		"cold VM":      run(bin, "-m", "app"),
		"cached VM":    run(bin, "-m", "app"),
		"evaluator":    run(bin, "--disable-vm", "-m", "app"),
		"built binary": run(out),
	}
}

func TestReflectTypeParameters_AcrossCachedAndBuiltPaths(t *testing.T) {
	results := runReflectGenericApp(t, `module app;
import io;
import reflect;
import rgapp.types as g;
import rgchild;
export func main(list<string> args): int {
    io.println(reflect.typeParameters(g.Pair));
    io.println(reflect.typeParameters(g.Store));
    io.println(reflect.typeParameters(g.Pair<int, string>()));
    io.println(reflect.typeParameters(rgchild.Final));
    return 0;
}
`)
	want := "[\"V\", \"K\"]\n[\"T\", \"ID\"]\n[\"V\", \"K\"]\n[]\n"
	for lane, got := range results {
		if got != want {
			t.Fatalf("%s: got %q, want %q", lane, got, want)
		}
	}
}

func TestReflectParentType_AcrossCachedAndBuiltPaths(t *testing.T) {
	results := runReflectGenericApp(t, `module app;
import io;
import reflect;
import rgapp.types as g;
import rgbase;
import rgchild;
export func main(list<string> args): int {
    io.println(reflect.parentType(rgbase.Page));
    io.println(reflect.parentType(rgbase.Nested));
    io.println(reflect.parentType(rgchild.Final()));
    io.println(reflect.parentType(g.Item));
    io.println(reflect.resolveClass(rgbase.Nested, "Duo") == g.Pair);
    return 0;
}
`)
	want := "g.CursorPage<T>\nDuo<list<g.Item>, dict<string, ?g.Item>>\nrgbase.Page<string>\nnull\ntrue\n"
	for lane, got := range results {
		if got != want {
			t.Fatalf("%s: got %q, want %q", lane, got, want)
		}
	}
}

func TestReflectEnums_AcrossCachedAndBuiltPaths(t *testing.T) {
	results := runReflectGenericApp(t, `module app;
import io;
import reflect;
import rgapp.types as g;
import rgbase;
export func main(list<string> args): int {
    let form = reflect.resolveEnum(rgbase.handler, "Form");
    io.println(form == g.Shape);
    io.println(reflect.resolveEnum(rgbase.handler, "g.Level") == g.Level);
    io.println(reflect.resolveEnum(rgbase.handler, "rgapp.types.Level") == g.Level);
    io.println(reflect.resolveEnum(rgbase.handler, "g.Pair"));
    io.println(reflect.enumCases(form));
    io.println(reflect.enumCases(g.Level));
    io.println(reflect.enumBacking(g.Level));
    io.println(reflect.enumBacking(form));
    return 0;
}
`)
	want := "true\ntrue\ntrue\nnull\n" +
		`[{"fields": ["float"], "name": "Circle", "value": null}, {"fields": ["float", "list<Item>"], "name": "Rect", "value": null}, {"fields": [], "name": "Dot", "value": null}]` + "\n" +
		`[{"fields": [], "name": "Low", "value": 1}, {"fields": [], "name": "High", "value": 2}]` + "\n" +
		"int\nnull\n"
	for lane, got := range results {
		if got != want {
			t.Fatalf("%s: got %q, want %q", lane, got, want)
		}
	}
}

func TestReflectResolveForward_AcrossCachedAndBuiltPaths(t *testing.T) {
	results := runReflectGenericApp(t, `module app;
import io;
import reflect;
import rgforward;
func here(): void {}
let before = "${reflect.resolveClass(here, "Local")} ${reflect.resolveEnum(here, "LocalEnum")}";
class Local {}
enum LocalEnum { A }
export func main(list<string> args): int {
    io.println(before);
    io.println("${reflect.resolveClass(here, "Local")} ${reflect.resolveEnum(here, "LocalEnum")}");
    io.println(rgforward.earlyResults());
    io.println(reflect.resolveClass(rgforward.probe, "Later") == rgforward.Later);
    return 0;
}
`)
	want := "null null\n<class Local> <enum LocalEnum>\nnull null null\ntrue\n"
	for lane, got := range results {
		if got != want {
			t.Fatalf("%s: got %q, want %q", lane, got, want)
		}
	}
}
