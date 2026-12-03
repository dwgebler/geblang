package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const destructureTypecheckProgram = `import io;
func anyOf(any v): any { return v; }
func attempt(string label, func body): void {
    try {
        body();
        io.println("${label}: ok");
    } catch (TypeError e) {
        io.println("${label}: ${e.message}");
    }
}
string g = "x";
?string n = "n";
attempt("global list", func(): void { [g] = anyOf([5]); });
attempt("global bare", func(): void { g, g = anyOf(["a", 5]); });
attempt("global dict", func(): void { {g} = anyOf({"g": 5}); });
attempt("dict missing key", func(): void { {g} = anyOf({}); });
attempt("nullable missing key", func(): void { {n} = anyOf({}); });
io.println("${g} ${n}");
func locals(): void {
    int a = 0;
    float f = 1.0f;
    attempt("captured ok", func(): void { [a, f] = anyOf([3, 2.5f]); });
    attempt("captured bad", func(): void { [a] = anyOf(["s"]); });
    attempt("local bare", func(): void { a, f = anyOf([7, "z"]); });
    io.println("${a} ${f}");
}
locals();
func param(string s): string {
    attempt("param", func(): void { [s] = anyOf([1]); });
    return s;
}
io.println(param("p"));
class Box {
    func fill(int count): int {
        attempt("method param", func(): void { [count] = anyOf([true]); });
        list<int> items = [];
        attempt("method collection", func(): void { [items] = anyOf([["x"]]); });
        return count;
    }
}
class SubBox extends Box {}
io.println(SubBox().fill(4));
`

func TestDestructuringAssignmentChecksDeclaredTypeParity(t *testing.T) {
	ev, vm := parityOutputs(t, destructureTypecheckProgram)
	want := `global list: type error: cannot assign int to string
global bare: type error: cannot assign int to string
global dict: type error: cannot assign int to string
dict missing key: type error: cannot assign null to string
nullable missing key: ok
a null
captured ok: ok
captured bad: type error: cannot assign string to int
local bare: type error: cannot assign string to float
7 2.5
param: type error: cannot assign int to string
p
method param: type error: cannot assign bool to int
method collection: type error: cannot assign list to list<int> (element at index 0 is string)
4
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}

func TestDestructuringAssignmentChecksCrossModuleGlobalParity(t *testing.T) {
	dir := t.TempDir()
	module := `module dtcheck;
string label = "start";
export func relabel(any values): string {
    try {
        [label] = values;
    } catch (TypeError e) {
        return "rejected: ${e.message}";
    }
    return label;
}
`
	if err := os.WriteFile(filepath.Join(dir, "dtcheck.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import dtcheck;
io.println(dtcheck.relabel([9]));
io.println(dtcheck.relabel(["next"]));
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "rejected: type error: cannot assign int to string\nnext\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
