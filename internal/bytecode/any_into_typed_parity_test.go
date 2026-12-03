package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const anyIntoTypedProgram = `import io;
type IntOrString = int|string;
func anyOf(any v): any { return v; }
func attempt(string label, func body): void {
    try {
        io.println("${label}: ${body()}");
    } catch (TypeError e) {
        io.println("${label}: ${e.message}");
    }
}
class Box {
    any item = 5;
    list<any> items = [6];
}
func declared(any v): string {
    string s = v;
    return s;
}
func assigned(any v, bool pick): string {
    string s = "s";
    s = pick ? v : "q";
    return s;
}
func coalesced(?any v): string {
    string s = v ?? "fallback";
    return s;
}
func fromField(Box b): string {
    string s = "s";
    s = b.item;
    return s;
}
func returned(any v): string {
    return v;
}
func unionTarget(any v): IntOrString {
    IntOrString u = "u";
    u = v;
    return u;
}
func letThenTyped(any v): int {
    let current = "s";
    current = v;
    int n = current;
    return n;
}
class Holder {
    func keep(string label, any v): string {
        label = v;
        return label;
    }
}
class SubHolder extends Holder {}
attempt("declared ok", func(): string { return declared("a"); });
attempt("declared bad", func(): string { return declared(1); });
attempt("ternary bad", func(): string { return assigned(2, true); });
attempt("ternary literal", func(): string { return assigned(2, false); });
attempt("coalesce bad", func(): string { return coalesced(3); });
attempt("coalesce null", func(): string { return coalesced(null); });
attempt("field bad", func(): string { return fromField(Box()); });
attempt("return bad", func(): string { return returned(4); });
attempt("union ok", func(): string { return "${unionTarget(7)}"; });
attempt("union bad", func(): string { return "${unionTarget(true)}"; });
attempt("let ok", func(): string { return "${letThenTyped(8)}"; });
attempt("let bad", func(): string { return "${letThenTyped("x")}"; });
attempt("param bad", func(): string { return SubHolder().keep("l", 9); });
attempt("param ok", func(): string { return SubHolder().keep("l", "m"); });
`

func TestAnyValuesIntoTypedTargetsCheckedAtRuntimeParity(t *testing.T) {
	ev, vm := parityOutputs(t, anyIntoTypedProgram)
	want := `declared ok: a
declared bad: type error: cannot assign int to string
ternary bad: type error: cannot assign int to string
ternary literal: q
coalesce bad: type error: cannot assign int to string
coalesce null: fallback
field bad: type error: cannot assign int to string
return bad: returned expects string return, got int
union ok: 7
union bad: type error: cannot assign bool to int | string
let ok: 8
let bad: type error: cannot assign string to int
param bad: type error: cannot assign int to string
param ok: m
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}

func TestAnyValueIntoCrossModuleLetParity(t *testing.T) {
	dir := t.TempDir()
	module := `module anylet;
let current = "start";
export func store(any v): void {
    current = v;
}
export func asInt(): int {
    int n = current;
    return n;
}
`
	if err := os.WriteFile(filepath.Join(dir, "anylet.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import anylet;
anylet.store(41);
io.println(anylet.asInt() + 1);
anylet.store("x");
try {
    anylet.asInt();
} catch (TypeError e) {
    io.println(e.message);
}
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "42\ntype error: cannot assign string to int\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
