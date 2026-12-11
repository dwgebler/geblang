package bytecode

import (
	"io"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

const hofCallbackSource = `class Counter {
    int n = 0;
    func bump(int x): int { this.n += x; return this.n; }
    func withDefault(int x, int extra = 1): int { return x + extra; }
}

func triple(int x): int { return x * 3; }
func spread(int ...xs): int { return xs.length(); }

func capturing(int k): any {
    return func(int x): int { return x * k; };
}

let c = Counter();
let plain = triple;
let lambda = func(int x): int { return x; };
let closure = capturing(2);
let bound = c.bump;
let boundDefault = c.withDefault;
let variadic = spread;
let text = "not callable";
`

func runForGlobals(t *testing.T, source string) (*VM, map[string]runtime.Value) {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := Compile(program, []byte(source), "")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	vm := NewVM(chunk, io.Discard)
	if err := vm.Run(); err != nil {
		t.Fatalf("run error: %v", err)
	}
	globals := map[string]runtime.Value{}
	for slot, name := range vm.chunk.GlobalNames {
		if value, ok := vm.GlobalValue(int64(slot)); ok {
			globals[name] = value
		}
	}
	vm.inDispatchLoop = true
	return vm, globals
}

func TestPrepareHofCallback_ResolvesOnlyDirectCallables(t *testing.T) {
	vm, globals := runForGlobals(t, hofCallbackSource)
	want := map[string]bool{
		"plain": true, "lambda": true, "closure": true, "bound": true,
		"boundDefault": true, "variadic": false, "text": false,
	}

	got := map[string]bool{}
	for name := range want {
		value, ok := globals[name]
		if !ok {
			t.Fatalf("global %s not found", name)
		}
		got[name] = vm.prepareHofCallback(value).function != nil
	}

	for name, expected := range want {
		if got[name] != expected {
			t.Errorf("%s prepared=%v, want %v", name, got[name], expected)
		}
	}
}

func TestPrepareHofCallback_AsyncInModule_KeepsGenericPath(t *testing.T) {
	vm, globals := runForGlobals(t, `func triple(int x): int { return x * 3; }
async func later(int x): int { return x; }
let plain = triple;
`)

	prepared := vm.prepareHofCallback(globals["plain"]).function != nil

	if prepared {
		t.Fatalf("plain prepared with an async function in the module")
	}
}
