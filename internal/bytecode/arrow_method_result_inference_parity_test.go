package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const methodResultClasses = `import io;

class Base<T> {
    list<T> items = [];
    func add(T item): Base<T> { this.items.push(item); return this; }
    func all(): list<T> { return this.items; }
}

class Names extends Base<string> {}

class Pair<K, V> extends Base<V> {
    K key;
    func Pair(K key) { this.key = key; }
}

class Picker {
    func get(): list<string> { return ["a"]; }
    func get(int n): list<int> { return [n]; }
}
`

func TestArrowParametersInferredFromLocalMethodResultsParity(t *testing.T) {
	// Arrange
	source := methodResultClasses + `
let b = Base<string>();
let added = b.add("x");
io.println(added.items.map((s) => s.upper()));
io.println(b.add("y").all().map((s) => s + s));
let listed = b.all();
io.println(listed.filter((s) => s.length() == 1).length());
io.println(Names().add("ann").all().map((s) => s.upper()));
let p = Pair<int, string>(1);
io.println(p.add("bo").all().reduce((acc, s) => acc + s.length(), 0));
io.println(Picker().get().map((s) => s.upper()));
let dynamic = b.add("z");
dynamic = 5;
io.println(dynamic);
`

	// Act
	evOut, vmOut := parityOutputs(t, source)

	// Assert
	want := "[\"X\"]\n[\"xx\", \"yy\"]\n2\n[\"ANN\"]\n2\n[\"A\"]\n5\n"
	if evOut != want {
		t.Fatalf("evaluator output = %q, want %q", evOut, want)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}

func TestArrowParametersLeftUntypedForUnresolvedMethodResultsParity(t *testing.T) {
	cases := map[string]string{
		"interface default": "import io;\ninterface Src { func all(): list<string> { return [\"d\"]; } }\nclass S implements Src {}\nio.println(S().all().map((x) => x.upper()));\n",
		"method type param": "import io;\nclass G { func wrap<A>(A v): list<A> { return [v]; } }\nio.println(G().wrap(\"e\").map((x) => x.upper()));\n",
		"imported class":    "import io;\nimport coll;\nio.println(coll.Box<string>().add(\"out\").all().map((x) => x.upper()));\n",
	}
	dir := t.TempDir()
	lib := "module coll;\nexport class Box<T> {\n    list<T> items = [];\n    func add(T item): Box<T> { this.items.push(item); return this; }\n    func all(): list<T> { return this.items; }\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "coll.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			// Act
			_, _, evErr, vmErr := parityModulesDirWithErrors(t, dir, source)

			// Assert
			if evErr == nil || vmErr == nil {
				t.Fatalf("accepted: evaluator err=%v vm err=%v", evErr, vmErr)
			}
			if !strings.Contains(evErr.Error(), "arrow parameter x needs a type here") || evErr.Error() != vmErr.Error() {
				t.Fatalf("evaluator err=%q vm err=%q", evErr, vmErr)
			}
		})
	}
}
