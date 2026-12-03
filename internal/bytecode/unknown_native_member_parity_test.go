package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestUnknownStatefulNativeMemberCallParity(t *testing.T) {
	src := `import io;
import http;
import db;
import process;
func attempt(string label, func body): void {
    try {
        body();
        io.println("${label}: ran");
    } catch (any e) {
        io.println("${label}: ${typeof(e)} ${e.message}");
    }
}
attempt("http", func(): void { http.NoSuchThing(); });
attempt("http args", func(): void { http.noSuchThing(1, "a"); });
attempt("db", func(): void { db.noSuchThing(); });
attempt("process", func(): void { process.noSuchThing(); });
attempt("value", func(): void { let f = http.noSuchThing; io.println("${f}"); });
attempt("deferred", func(): void { defer http.noSuchThing(); });
`
	program := parser.New(lexer.New(src)).ParseProgram()
	var evOut bytes.Buffer
	if _, err := evaluator.New(&evOut).Eval(program); err != nil {
		t.Fatalf("evaluator error: %v", err)
	}
	chunk, err := bytecode.Compile(program, []byte(src), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	var vmOut bytes.Buffer
	vm := bytecode.NewVM(chunk, &vmOut)
	vm.SetStatefulNativeCaller(evaluator.New(&vmOut))
	if err := vm.Run(); err != nil {
		t.Fatalf("vm error: %v", err)
	}
	want := `http: RuntimeError unknown function http.NoSuchThing
http args: RuntimeError unknown function http.noSuchThing
db: RuntimeError unknown function db.noSuchThing
process: RuntimeError unknown function process.noSuchThing
value: RuntimeError module http has no export noSuchThing
deferred: RuntimeError unknown function http.noSuchThing
`
	if evOut.String() != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", evOut.String(), want)
	}
	if vmOut.String() != evOut.String() {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vmOut.String(), evOut.String())
	}
}
