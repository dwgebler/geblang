package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const rawGenericCastSource = `import io;
class P { string n = "p"; }
class Q { string n = "q"; }
func trace(func f): func {
    return func(any ...args): any { return f(...args); };
}
class Box<T> {
    any kept;
    func Box(any v = null) { if (v != null) { this.kept = v as T; } }
    func get(any v): T { return v as T; }
    func nul(any v): ?T { return v as ?T; }
    func lst(any v): list<T> { return v as list<T>; }
    func dct(any v): dict<string, T> { return v as dict<string, T>; }
    func uni(any v): any { return v as T | int; }
    func viaClosure(any v): any {
        let f = func(any x): any { return x as T; };
        return f(v);
    }
    func nested(any v): any {
        func inner(any x): any { return x as T; }
        return inner(v);
    }
    func escape(): func { return func(any x): any { return x as T; }; }
    async func later(any v): T { return v as T; }
    func gen(any v): generator<any> { yield v as T; }
    @trace
    func deco(any v): any { return v as T; }
    static func st(any v): any { return v as T; }
    func own<U>(any v): any { return v as U; }
}
class Sub<T> extends Box<T> {
    func mine(any v): any { return v as T; }
}
class Plain extends Box {}
class IntCell extends Box<int> {}
func show(string label, func f): void {
    try {
        io.println(label + " ${typeof(f())}");
    } catch (TypeError e) {
        io.println(label + " rejected: " + e.message);
    }
}
let escaped = Box().escape();
show("get", func(): any { return Box().get(P()); });
show("get int", func(): any { return Box().get(5); });
show("nullable", func(): any { return Box().nul(P()); });
io.println(Box().nul(null));
show("list", func(): any { return Box().lst([P(), 1]); });
show("dict", func(): any { return Box().dct({"a": P()}); });
show("union", func(): any { return Box().uni(P()); });
show("ctor", func(): any { return Box(P()).kept; });
show("closure", func(): any { return Box().viaClosure(P()); });
show("nested", func(): any { return Box().nested(P()); });
show("escaped", func(): any { return escaped(P()); });
show("async", func(): any { return await Box().later(P()); });
show("generator", func(): any { for (any x in Box().gen(P())) { return x; } return null; });
show("decorated", func(): any { return Box().deco(P()); });
show("static", func(): any { return Box.st(P()); });
show("subclass inherited", func(): any { return Sub().get(P()); });
show("subclass own", func(): any { return Sub().mine(P()); });
show("raw parent", func(): any { return Plain().get(P()); });
show("method type parameter", func(): any { return Box().own(P()); });
show("bound get", func(): any { return Box<P>().get(Q()); });
show("bound list", func(): any { return Box<P>().lst([Q()]); });
show("bound closure", func(): any { return Box<int>().viaClosure(P()); });
show("bound subclass", func(): any { return Sub<int>().get(P()); });
show("bound parent", func(): any { return IntCell().get(P()); });
show("bound method type parameter", func(): any { return Box().own<P>(Q()); });
`

func TestParityRawGenericCastToClassTypeParameter(t *testing.T) {
	ev, vm := parityOutputs(t, rawGenericCastSource)
	want := "get P\nget int int\nnullable P\nnull\nlist list\ndict dict\nunion P\nctor P\nclosure P\nnested P\nescaped P\nasync P\ngenerator P\ndecorated P\nstatic P\n" +
		"subclass inherited P\nsubclass own P\nraw parent P\n" +
		"method type parameter rejected: cannot cast P to U\n" +
		"bound get rejected: cannot cast Q to P\n" +
		"bound list rejected: cannot cast list to list<P>: [0] is Q, not P\n" +
		"bound closure rejected: cannot cast P to int\n" +
		"bound subclass rejected: cannot cast P to int\n" +
		"bound parent rejected: cannot cast P to int\n" +
		"bound method type parameter rejected: cannot cast Q to P\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

const rawGenericCastModule = `module rawcast.box;

export class RBox<T> {
    func get(any v): T { return v as T; }
}

export class RSub<T> extends RBox<T> {}
`

func TestParityRawGenericCastAcrossModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "rawcast"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rawcast", "box.gb"), []byte(rawGenericCastModule), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import rawcast.box as rb;
class P {}
class LocalSub<T> extends rb.RBox<T> {}
io.println("${typeof(rb.RBox().get(P()))}");
io.println("${typeof(rb.RSub().get(P()))}");
io.println("${typeof(LocalSub().get(P()))}");
try {
    rb.RBox<int>().get(P());
} catch (TypeError e) {
    io.println(e.message);
}
try {
    LocalSub<int>().get(P());
} catch (TypeError e) {
    io.println(e.message);
}
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "P\nP\nP\ncannot cast P to int\ncannot cast P to int\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
