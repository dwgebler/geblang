package bytecode_test

import (
	"bytes"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const leanMethodProgram = `import io;

class Counter {
    int v;

    func Counter(int v) {
        this.v = v;
    }

    func step(int x): int {
        return this.v + x;
    }

    func loop(int n): int {
        int total = 0;
        for (int i = 0; i < n; i++) {
            total = total + this.step(i);
        }
        return total;
    }

    func scaled(decimal d): decimal {
        return d * 2;
    }

    func label(string s): string {
        return "${s}${this.v}";
    }

    func boom(int n): int {
        throw RuntimeError("boom ${n}");
    }

    func down(int n): int {
        if (n == 0) {
            return 0;
        }
        return 1 + this.down(n - 1);
    }
}

class Shape {
    func area(int k): int {
        return k;
    }
}

class Square extends Shape {
    func area(int k): int {
        return k * k;
    }
}

class Plain extends Counter {
    func Plain(int v) {
        parent(v);
    }
}

class Box<T> {
    T item;

    func Box(T item) {
        this.item = item;
    }

    func twice(int n): int {
        return n * 2;
    }
}

Counter c = Counter(10);
io.println(c.step(1));
io.println(c.loop(4));
let u = Counter(20);
int sum = 0;
for (int i = 0; i < 3; i++) {
    sum = sum + u.step(i);
}
io.println(sum);
let m = c.step;
io.println(m(5));
io.println(m(9223372036854775807));
io.println(c.scaled(3));
io.println(c.label("v="));
io.println(c.down(30));

Shape s = Square();
Shape plainShape = Shape();
int areas = 0;
for (int i = 1; i < 4; i++) {
    areas = areas + s.area(i) + plainShape.area(i);
}
io.println(areas);

let p = Plain(7);
io.println(p.step(1));
io.println(p.loop(3));

Box<string> b = Box("x");
io.println(b.twice(21));

try {
    c.boom(3);
} catch (Error e) {
    io.println(e.message);
    for (frame in e.stackTrace().toList()) {
        io.println((frame as dict<string, any>)["function"]);
    }
}
let bm = c.boom;
try {
    bm(4);
} catch (Error e) {
    for (frame in e.stackTrace().toList()) {
        io.println((frame as dict<string, any>)["function"]);
    }
}
`

const leanMethodWant = `11
46
63
15
9223372036854775817
6.0
v=10
30
20
8
24
42
boom 3
Counter.boom
<top level>
Counter.boom
<top level>
`

func compileLeanMethod(t *testing.T) bytecode.Chunk {
	t.Helper()
	p := parser.New(lexer.New(leanMethodProgram))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(leanMethodProgram), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	return chunk
}

func TestParityLeanMethodCall_MatchEvaluator(t *testing.T) {
	// Act
	ev, vm := parityOutputs(t, leanMethodProgram)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != leanMethodWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, leanMethodWant)
	}
}

func TestLeanMethodCall_ProgramCoversEveryMethodCallOpcode(t *testing.T) {
	// Arrange
	chunk := compileLeanMethod(t)

	// Act
	seen := map[bytecode.Op]bool{}
	for _, instruction := range chunk.Instructions {
		seen[instruction.Op] = true
	}

	// Assert
	for _, op := range []bytecode.Op{bytecode.OpCallResolvedMethod, bytecode.OpCallGuardedMethod, bytecode.OpMethodCall} {
		if !seen[op] {
			t.Errorf("opcode %d not emitted", op)
		}
	}
}

func TestLeanMethodCall_SurvivesChunkRoundTrip(t *testing.T) {
	// Arrange
	encoded, err := bytecode.Encode(compileLeanMethod(t))
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	// Act
	decoded, err := bytecode.Decode(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	var out bytes.Buffer
	runErr := bytecode.NewVM(decoded, &out).Run()

	// Assert
	if runErr != nil {
		t.Fatalf("vm error: %v", runErr)
	}
	if out.String() != leanMethodWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", out.String(), leanMethodWant)
	}
}

func TestParityLeanMethodCall_DepthLimitThroughMethods(t *testing.T) {
	// Arrange
	source := `import io;
class Walker {
    func down(int n): int { return 1 + this.down(n + 1); }
}
let w = Walker();
let bound = w.down;
io.println(bound(0));
`

	// Act
	ev, vm := depthLimitOutputs(t, t.TempDir(), source, 40)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if !strings.Contains(vm, "maximum call depth exceeded (40)") {
		t.Fatalf("missing depth error:\n%s", vm)
	}
}

func TestParityLeanMethodCall_CrossModuleClasses(t *testing.T) {
	// Arrange
	donor := `module lean_method_donor;

export class Base {
    int v;
    func Base(int v) { this.v = v; }
    func add(int x): int { return this.v + x; }
    func sumTo(int n): int {
        int total = 0;
        for (int i = 0; i < n; i++) { total = total + this.add(i); }
        return total;
    }
}
`
	main := `import io;
import lean_method_donor;

class Child extends lean_method_donor.Base {
    func Child(int v) { parent(v); }
    func triple(int x): int { return this.add(x) * 3; }
    func run(int n): int {
        int total = 0;
        for (int i = 0; i < n; i++) { total = total + this.triple(i); }
        return total;
    }
}

Child c = Child(2);
io.println(c.add(1));
io.println(c.sumTo(3));
io.println(c.run(3));
let bound = c.triple;
io.println(bound(4));
`

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"lean_method_donor.gb": donor}, main)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "3\n9\n27\n18\n"; vm != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, want)
	}
}
