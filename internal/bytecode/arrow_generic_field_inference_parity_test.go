package bytecode_test

import (
	"strings"
	"testing"
)

const genericFieldClasses = `import io;

class Base<T> {
    list<T> items = [];
    func add(T item): Base<T> { this.items.push(item); return this; }
    func upper(): list<T> { return this.items.filter((x) => x != null); }
}

class Names extends Base<string> {}

class Wrap<V> extends Base<V> {}
`

func TestArrowParametersBindGenericFieldTypesParity(t *testing.T) {
	// Arrange
	source := genericFieldClasses + `
Base<string> b = Base<string>();
b.items.push("x");
io.println(b.items.map((s) => s.upper()));
let n = Names();
n.add("ann");
io.println(n.items.map((s) => s.upper()));
Wrap<string> w = Wrap<string>();
w.add("bo");
io.println(w.items.map((s) => s.upper()));
io.println(Base<int>().add(4).items.map((k) => k * 2));
io.println(b.upper());
`

	// Act
	evOut, vmOut := parityOutputs(t, source)

	// Assert
	want := "[\"X\"]\n[\"ANN\"]\n[\"BO\"]\n[8]\n[\"x\"]\n"
	if evOut != want {
		t.Fatalf("evaluator output = %q, want %q", evOut, want)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}

func TestArrowOverRawGenericFieldNeedsWrittenTypeParity(t *testing.T) {
	// Arrange
	source := genericFieldClasses + `
Base b = Base<string>();
b.items.push("x");
io.println(b.items.map((s) => s.upper()));
`

	// Act
	_, _, evErr, vmErr := parityModulesDirWithErrors(t, t.TempDir(), source)

	// Assert
	if evErr == nil || vmErr == nil {
		t.Fatalf("accepted: evaluator err=%v vm err=%v", evErr, vmErr)
	}
	if !strings.Contains(evErr.Error(), "arrow parameter s needs a type here") || evErr.Error() != vmErr.Error() {
		t.Fatalf("evaluator err=%q vm err=%q", evErr, vmErr)
	}
}
