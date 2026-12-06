package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeResolveClassModules(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"rcapp/tasks.gb": `module rcapp.tasks;
export class Task {}
class Secret {}
export class Page<T> {
    list<T> items = [];
}
export interface Named {
    func name(): string;
}
export enum Color {
    Red,
    Green
}
`,
		"rcdonor.gb": `module rcdonor;
import rcapp.tasks as t;
from rcapp.tasks import Page, Task as Job;
export func handler(t.Task task): Page<t.Task> {
    return Page<t.Task>();
}
class Hidden {}
export class Base {
    func show(t.Task task): void {}
    static func make(): Job {
        return Job();
    }
}
`,
		"rcchild.gb": `module rcchild;
import rcdonor;
import rcapp.tasks as other;
export class Child extends rcdonor.Base {
    func own(): void {}
}
`,
	}
	for name, source := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReflectResolveClass_ScopesAndNameForms(t *testing.T) {
	dir := t.TempDir()
	writeResolveClassModules(t, dir)
	source := `import io;
import reflect;
import rcdonor;
import rcchild;
import rcapp.tasks;

class Local {}

func here(): void {}

let names = ["Task", "t.Task", "Job", "Page", "rcapp.tasks.Task", "rcapp.tasks.Secret", "tasks.Task", "rcdonor.Hidden", "Hidden", "Base", "Local", "other.Task", "Page<t.Task>", "?t.Task", "t.Task[]", "int", "string", "Nope", "t.Missing", "x.y.Z", "t.Named", "t.Color", ""];
let scopes = {
    "fn": rcdonor.handler,
    "class": rcdonor.Base,
    "static": rcdonor.Base.make,
    "inherited": reflect.method(rcchild.Child, "show"),
    "boundInherited": rcchild.Child().show,
    "childOwn": reflect.method(rcchild.Child, "own"),
    "instance": rcchild.Child(),
    "entryFn": here,
    "entryClass": Local
};
for (scope, target in scopes) {
    list<string> hits = [];
    for (string n in names) {
        let found = reflect.resolveClass(target, n);
        if (found != null) {
            hits.push(n + "=" + reflect.className(found));
        }
    }
    io.println(scope + ": " + hits.join(", "));
}
io.println(reflect.resolveClass(rcdonor.handler, "t.Task") == reflect.parameters(rcdonor.handler)[0]["class"]);
io.println(reflect.resolveClass(rcdonor.handler, "Page") == reflect.returnClass(rcdonor.handler)["class"]);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "fn: t.Task=Task, Job=Task, Page=Page, rcapp.tasks.Task=Task, rcapp.tasks.Secret=Secret, rcdonor.Hidden=Hidden, Hidden=Hidden, Base=Base\n" +
		"class: t.Task=Task, Job=Task, Page=Page, rcapp.tasks.Task=Task, rcapp.tasks.Secret=Secret, rcdonor.Hidden=Hidden, Hidden=Hidden, Base=Base\n" +
		"static: t.Task=Task, Job=Task, Page=Page, rcapp.tasks.Task=Task, rcapp.tasks.Secret=Secret, rcdonor.Hidden=Hidden, Hidden=Hidden, Base=Base\n" +
		"inherited: t.Task=Task, Job=Task, Page=Page, rcapp.tasks.Task=Task, rcapp.tasks.Secret=Secret, rcdonor.Hidden=Hidden, Hidden=Hidden, Base=Base\n" +
		"boundInherited: t.Task=Task, Job=Task, Page=Page, rcapp.tasks.Task=Task, rcapp.tasks.Secret=Secret, rcdonor.Hidden=Hidden, Hidden=Hidden, Base=Base\n" +
		"childOwn: rcapp.tasks.Task=Task, rcapp.tasks.Secret=Secret, rcdonor.Hidden=Hidden, other.Task=Task\n" +
		"instance: rcapp.tasks.Task=Task, rcapp.tasks.Secret=Secret, rcdonor.Hidden=Hidden, other.Task=Task\n" +
		"entryFn: rcapp.tasks.Task=Task, rcapp.tasks.Secret=Secret, tasks.Task=Task, rcdonor.Hidden=Hidden, Local=Local\n" +
		"entryClass: rcapp.tasks.Task=Task, rcapp.tasks.Secret=Secret, tasks.Task=Task, rcdonor.Hidden=Hidden, Local=Local\n" +
		"true\ntrue\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}

func TestReflectResolveClass_RejectsNonScopesAndNonStrings(t *testing.T) {
	source := `import io;
import reflect;
class Svc {}
class Boom extends Error {}
func show(any f): void {
    try {
        io.println(f());
    } catch (Error e) {
        io.println(e.message);
    }
}
show(() => reflect.resolveClass(Boom("x"), "Svc"));
show(() => reflect.resolveClass(Error, "Svc"));
show(() => reflect.resolveClass(io.println, "Svc"));
show(() => reflect.resolveClass(5, "Svc"));
show(() => reflect.resolveClass(Svc, 5));
`
	ev, vm := parityOutputsStdlib(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "<class Svc>\nnull\nnull\n" +
		"reflect.resolveClass expects function, method, class or instance, got int\n" +
		"reflect.resolveClass type name must be string, got int\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}

func TestReflectResolveClass_DottedImportTypesResolveOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	writeResolveClassModules(t, dir)
	source := `import io;
import reflect;
import rcapp.tasks;
func h(rcapp.tasks.Task x): rcapp.tasks.Task {
    return x;
}
io.println(reflect.returnClass(h)["class"]);
io.println(reflect.parameters(h)[0]["class"]);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "<class Task>\n<class Task>\n"; vm != want {
		t.Fatalf("got %q, want %q", vm, want)
	}
}
