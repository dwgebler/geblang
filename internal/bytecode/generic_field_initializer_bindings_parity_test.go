package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const genericFieldInitLib = `module gfinit;

export class Holder<T> {
    func ident = (T item) => item;
    func check = func(T item): bool { return item instanceof T; };
    bool seeded = 5 instanceof T;
}
`

const genericFieldInitProgram = `import io;
import gfinit;

class Base<T> {
    func ident = (T item) => item;
    bool seeded = 5 instanceof T;
}

class Wrap<V> extends Base<V> {}

class Names extends Base<string> {}

class Mine extends gfinit.Holder<string> {}

class Gen<U> extends gfinit.Holder<U> {}

class Inferred<T> {
    T v;
    func ident = (T x) => x;
    bool seeded = 5 instanceof T;
    func Inferred(T v) { this.v = v; }
}

func attempt(func f, any arg): string {
    try {
        return "${f(arg)}";
    } catch (TypeError e) {
        return e.message;
    }
}

io.println(attempt(Base<int>().ident, 1));
io.println(attempt(Base<int>().ident, "bad"));
io.println(Base<int>().seeded);
io.println(Base<string>().seeded);
io.println(attempt(Wrap<int>().ident, "bad"));
io.println(Wrap<int>().seeded);
io.println(attempt(Names().ident, "n"));
io.println(Names().seeded);
let h = gfinit.Holder<int>();
io.println(attempt(h.ident, 2));
io.println(attempt(h.check, 3));
io.println(h.seeded);
io.println(gfinit.Holder<string>().seeded);
io.println(Mine().seeded);
io.println(attempt(Mine().ident, "m"));
io.println(attempt(Gen<int>().ident, "bad"));
io.println(Gen<int>().seeded);
let inferred = Inferred("s");
io.println(inferred.seeded);
io.println(attempt(inferred.ident, "t"));
io.println(Inferred<int>(3).seeded);
`

const genericFieldInitOutput = `1
<closure> expects int for parameter 'item', got string
true
false
<closure> expects int for parameter 'item', got string
true
n
false
2
true
true
false
false
m
<closure> expects int for parameter 'item', got string
true
true
t
true
`

func TestGenericFieldInitializersSeeInstanceBindingsParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gfinit.gb"), []byte(genericFieldInitLib), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	evOut, vmOut := parityOutputsModulesDir(t, dir, genericFieldInitProgram)

	// Assert
	if evOut != genericFieldInitOutput {
		t.Fatalf("evaluator output = %q, want %q", evOut, genericFieldInitOutput)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}
