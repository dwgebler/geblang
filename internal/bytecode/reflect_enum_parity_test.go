package bytecode_test

import "testing"

func TestReflectResolveEnum_ScopesAndNameForms(t *testing.T) {
	dir := t.TempDir()
	writeReflectGenericModules(t, dir)
	source := `import io;
import reflect;
import rgapp.types as g;
import rgbase;
import rgchild;
import rgapp.types;

enum Local {
    One
}

class Here {}

func here(): void {}

let names = ["Level", "Form", "Shape", "g.Level", "Duo", "rgapp.types.Tag", "rgapp.types.Secret", "types.Level", "rgbase.Level", "Local", "Here", "g.Pair", "g.Named", "?g.Level", "list<g.Level>", "g.Missing", "int", ""];
let scopes = {
    "fn": rgbase.handler,
    "class": rgbase.Page,
    "instance": rgbase.Root(),
    "childClass": rgchild.Final,
    "entryFn": here,
    "entryClass": Here
};
for (scope, target in scopes) {
    list<string> hits = [];
    for (string n in names) {
        let found = reflect.resolveEnum(target, n);
        if (found != null) {
            hits.push(n + "=" + "${found}");
        }
    }
    io.println(scope + ": " + hits.join(", "));
}
io.println(reflect.resolveEnum(rgbase.handler, "Form") == g.Shape);
io.println(reflect.resolveEnum(rgbase.handler, "g.Level") == g.Level);
io.println(reflect.resolveEnum(here, "Local") == Local);
io.println(reflect.resolveEnum(rgbase.handler, "Form").Dot == g.Shape.Dot);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "fn: Level=<enum Level>, Form=<enum Shape>, g.Level=<enum Level>, rgapp.types.Tag=<enum Tag>, rgapp.types.Secret=<enum Secret>\n" +
		"class: Level=<enum Level>, Form=<enum Shape>, g.Level=<enum Level>, rgapp.types.Tag=<enum Tag>, rgapp.types.Secret=<enum Secret>\n" +
		"instance: Level=<enum Level>, Form=<enum Shape>, g.Level=<enum Level>, rgapp.types.Tag=<enum Tag>, rgapp.types.Secret=<enum Secret>\n" +
		"childClass: rgapp.types.Tag=<enum Tag>, rgapp.types.Secret=<enum Secret>\n" +
		"entryFn: g.Level=<enum Level>, rgapp.types.Tag=<enum Tag>, rgapp.types.Secret=<enum Secret>, types.Level=<enum Level>, Local=<enum Local>\n" +
		"entryClass: g.Level=<enum Level>, rgapp.types.Tag=<enum Tag>, rgapp.types.Secret=<enum Secret>, types.Level=<enum Level>, Local=<enum Local>\n" +
		"true\ntrue\ntrue\ntrue\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}

func TestReflectResolveEnum_RejectsNonScopesAndNonStrings(t *testing.T) {
	source := `import io;
import reflect;
enum Color { Red }
class Svc {}
func show(any f): void {
    try {
        io.println(f());
    } catch (Error e) {
        io.println(e.message);
    }
}
show(() => reflect.resolveEnum(Svc, "Color"));
show(() => reflect.resolveEnum(Svc(), "Color"));
show(() => reflect.resolveEnum(Error, "Color"));
show(() => reflect.resolveEnum(io.println, "Color"));
show(() => reflect.resolveEnum(Svc, "Svc"));
show(() => reflect.resolveEnum(Color, "Color"));
show(() => reflect.resolveEnum(5, "Color"));
show(() => reflect.resolveEnum(Svc, 5));
`
	ev, vm := parityOutputsStdlib(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "<enum Color>\n<enum Color>\nnull\nnull\nnull\n" +
		"reflect.resolveEnum expects function, method, class or instance, got Color\n" +
		"reflect.resolveEnum expects function, method, class or instance, got int\n" +
		"reflect.resolveEnum type name must be string, got int\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}

func TestReflectEnumCasesAndBacking_AcrossModules(t *testing.T) {
	dir := t.TempDir()
	writeReflectGenericModules(t, dir)
	source := `import io;
import reflect;
import rgapp.types as g;
import rgbase;

enum Local {
    One,
    Two(int, ?string)
}

io.println(reflect.enumCases(g.Level));
io.println(reflect.enumCases(g.Tag));
io.println(reflect.enumCases(g.Shape));
io.println(reflect.enumCases(g.Shape.Dot));
io.println(reflect.enumCases(Local));
io.println(reflect.enumCases(reflect.resolveEnum(rgbase.handler, "Form")));
io.println(reflect.enumBacking(g.Level));
io.println(reflect.enumBacking(g.Tag.Hot));
io.println(reflect.enumBacking(g.Shape));
io.println(reflect.enumBacking(Local));
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	shape := `[{"fields": ["float"], "name": "Circle", "value": null}, {"fields": ["float", "list<Item>"], "name": "Rect", "value": null}, {"fields": [], "name": "Dot", "value": null}]`
	want := `[{"fields": [], "name": "Low", "value": 1}, {"fields": [], "name": "High", "value": 2}]
[{"fields": [], "name": "Hot", "value": "hot"}, {"fields": [], "name": "Cold", "value": "cold"}]
` + shape + "\n" + shape + "\n" +
		`[{"fields": [], "name": "One", "value": null}, {"fields": ["int", "?string"], "name": "Two", "value": null}]
` + shape + `
int
string
null
null
`
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}

func TestReflectEnumCasesAndBacking_RejectNonEnums(t *testing.T) {
	source := `import io;
import reflect;
class Svc {}
func show(any f): void {
    try {
        io.println(f());
    } catch (Error e) {
        io.println(e.message);
    }
}
show(() => reflect.enumCases(Svc));
show(() => reflect.enumCases(5));
show(() => reflect.enumBacking(Svc()));
show(() => reflect.enumBacking("Color"));
`
	ev, vm := parityOutputsStdlib(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "reflect.enumCases expects enum, got class\n" +
		"reflect.enumCases expects enum, got int\n" +
		"reflect.enumBacking expects enum, got Svc\n" +
		"reflect.enumBacking expects enum, got string\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}
