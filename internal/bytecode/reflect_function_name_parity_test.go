package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const functionNameDonorModule = `module fnname.donor;

export func shared(string s): string { return s; }

export class Base {
    func inherited(): string { return "base"; }
    static func build(): Base { return Base(); }
}

export func anonymous(): callable {
    return func(int x): int { return x; };
}
`

const functionNameSource = `import io;
import reflect;
import fnname.donor as donor;
from fnname.donor import Base;

func local(int x): int { return x; }
func over(int x): int { return x; }
func over(string x): string { return x; }
func wrap(callable fn): callable {
    return func(any ... args): any { return fn(...args); };
}
@wrap
func wrapped(int x): int { return x; }
class Child extends Base {
    func own(): string { return "child"; }
}

let c = Child();
let lam = func(int x): int { return x; };
for (f in [local, over, wrapped, donor.shared, io.println, c.own, c.inherited, reflect.method(Child, "inherited"), reflect.staticMethod(Base, "build"), lam, donor.anonymous()]) {
    io.println(reflect.functionName(f));
}
for (v in [Base, "local", 3]) {
    try {
        reflect.functionName(v);
    } catch (Error e) {
        io.println(e.message);
    }
}
`

func TestParityReflectFunctionName(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "fnname"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fnname", "donor.gb"), []byte(functionNameDonorModule), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, functionNameSource)
	want := "local\nover\nwrapped\nshared\nprintln\nown\ninherited\ninherited\nbuild\nnull\nnull\n" +
		"reflect.functionName expects function or method, got class\n" +
		"reflect.functionName expects function or method, got string\n" +
		"reflect.functionName expects function or method, got int\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
