package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestKnownPureNativeMemberGapStaysCompileError(t *testing.T) {
	src := "import json;\njson.JsonReader();\n"
	program := parser.New(lexer.New(src)).ParseProgram()
	_, err := bytecode.Compile(program, []byte(src), "gap")
	if err == nil || !bytecode.IsParityError(err) {
		t.Fatalf("want a VM capability-gap error for a known member, got %v", err)
	}
}

func TestUnknownPureNativeMemberCallParity(t *testing.T) {
	src := `import io;
import json;
import math as m;
import sys;
import crypt;
import http as h;
func side(): int {
    io.println("argument evaluated");
    return 1;
}
func attempt(string label, func body): void {
    try {
        body();
        io.println("${label}: ran");
    } catch (any e) {
        io.println("${label}: ${typeof(e)} ${e.message}");
    }
}
attempt("json", func(): void { json.noSuchThing(); });
attempt("args", func(): void { json.noSuchThing(side(), "a"); });
attempt("named", func(): void { json.noSuchThing(x: side()); });
attempt("spread", func(): void { json.noSuchThing(...[side()]); });
attempt("alias", func(): void { m.noSuchThing(1); });
attempt("sys", func(): void { sys.noSuchThing(); });
attempt("crypt", func(): void { crypt.NoSuchThing(); });
attempt("stateful alias", func(): void { h.noSuchThing(); });
attempt("nested", func(): void { io.println(json.stringify(json.noSuchThing())); });
attempt("deferred", func(): void { defer json.noSuchThing(side()); io.println("body"); });
attempt("known", func(): void { io.println(json.stringify([1])); });
`
	want := `json: RuntimeError unknown function json.noSuchThing
args: RuntimeError unknown function json.noSuchThing
named: RuntimeError unknown function json.noSuchThing
spread: RuntimeError unknown function json.noSuchThing
alias: RuntimeError unknown function math.noSuchThing
sys: RuntimeError unknown function sys.noSuchThing
crypt: RuntimeError unknown function crypt.NoSuchThing
stateful alias: RuntimeError unknown function http.noSuchThing
nested: RuntimeError unknown function json.noSuchThing
argument evaluated
body
deferred: RuntimeError unknown function json.noSuchThing
[1]
known: ran
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
