package bytecode_test

import (
	"bytes"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const leanConstructorProgram = `import io;

class Point {
    int x;
    int y;

    func Point(int x, int y) {
        this.x = x;
        this.y = y;
    }
}

class Named {
    string name;
    any tag;

    func Named(string name, any tag) {
        this.name = name;
        this.tag = tag;
    }
}

class Shape {
    string name;
    int sides = 0;

    func Shape(string name) {
        this.name = name;
    }
}

class Square extends Shape {
    int size;

    func Square(int size) {
        parent("square");
        this.sides = 4;
        this.size = size;
    }
}

@immutable
class Frozen {
    int v;

    func Frozen(int v) {
        this.v = v;
    }
}

class Ticket {
    @immutable string id;
    string note;

    func Ticket(string id, string note) {
        this.id = id;
        this.note = note;
    }
}

class Tracked {
    static int destroyed = 0;
    int n;

    func Tracked(int n) {
        this.n = n;
    }

    func ~Tracked() {
        Tracked.destroyed = Tracked.destroyed + 1;
    }
}

class Box<T> {
    T item;

    func Box(T item) {
        this.item = item;
    }
}

class Defaults {
    int a;
    int b;

    func Defaults(int a, int b = 7) {
        this.a = a;
        this.b = b;
    }
}

class Holder {
    list<int> items;

    func Holder(list<int> items) {
        this.items = items;
    }
}

class Fails {
    func Fails(int n) {
        throw RuntimeError("fails ${n}");
    }
}

class Chain {
    ?Chain next = null;

    func Chain(int depth) {
        if (depth > 0) {
            this.next = Chain(depth - 1);
        }
    }

    func length(): int {
        if (this.next == null) {
            return 1;
        }
        return 1 + (this.next as Chain).length();
    }
}

int total = 0;
for (int i = 0; i < 5; i++) {
    Point p = Point(i, i * 2);
    total = total + p.x + p.y;
}
io.println(total);
io.println(Point(9223372036854775807, 1).x + 1);
Named nm = Named("n", [1]);
io.println("${nm.name} ${nm.tag}");
Square sq = Square(3);
io.println("${sq.name} ${sq.sides} ${sq.size}");
Frozen f = Frozen(4);
try {
    f.v = 5;
} catch (Error e) {
    io.println(e.getClass());
}
Ticket t = Ticket("t1", "a");
t.note = "b";
try {
    t.id = "t2";
} catch (Error e) {
    io.println(e.getClass());
}
io.println("${t.id} ${t.note}");
let tr = Tracked(1);
del tr;
io.println(Tracked.destroyed);
Box<string> b = Box("s");
io.println(b.item);
io.println(Defaults(1).b);
io.println(Holder([1, 2]).items);
io.println(Chain(20).length());
try {
    Fails(3);
} catch (Error e) {
    io.println(e.message);
    for (frame in e.stackTrace().toList()) {
        io.println((frame as dict<string, any>)["function"]);
    }
}
`

const leanConstructorWant = `30
9223372036854775808
n [1]
square 4 3
ImmutableError
ImmutableError
t1 b
1
s
7
[1, 2]
21
fails 3
Fails.Fails
<top level>
`

func TestParityLeanConstructor_MatchEvaluator(t *testing.T) {
	// Act
	ev, vm := parityOutputs(t, leanConstructorProgram)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != leanConstructorWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, leanConstructorWant)
	}
}

func TestLeanConstructor_SurvivesChunkRoundTrip(t *testing.T) {
	// Arrange
	p := parser.New(lexer.New(leanConstructorProgram))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(leanConstructorProgram), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	encoded, err := bytecode.Encode(chunk)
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
	if out.String() != leanConstructorWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", out.String(), leanConstructorWant)
	}
}

func TestParityLeanConstructor_DepthLimitThroughConstructors(t *testing.T) {
	// Arrange
	source := `import io;
class Nest {
    any inner;
    func Nest(int n) { this.inner = Nest(n + 1); }
}
io.println(Nest(0));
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

func TestParityLeanConstructor_CrossModuleParentsAndClasses(t *testing.T) {
	// Arrange
	donor := `module lean_ctor_donor;

export class Base {
    string name;
    int size;
    func Base(string name, int size) {
        this.name = name;
        this.size = size;
    }
}

export class Local extends Base {
    func Local(int size) { parent("local", size); }
}

export func make(int n): int {
    int total = 0;
    for (int i = 0; i < n; i++) { total = total + Local(i).size; }
    return total;
}
`
	main := `import io;
import lean_ctor_donor;

class Child extends lean_ctor_donor.Base {
    int extra;
    func Child(int size) {
        parent("child", size);
        this.extra = size * 10;
    }
}

int total = 0;
for (int i = 0; i < 3; i++) {
    Child c = Child(i);
    total = total + c.size + c.extra;
}
io.println(total);
io.println(lean_ctor_donor.Base("b", 2).name);
io.println(lean_ctor_donor.make(4));
io.println(lean_ctor_donor.Local(5).name);
`

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"lean_ctor_donor.gb": donor}, main)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "33\nb\n6\nlocal\n"; vm != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, want)
	}
}
