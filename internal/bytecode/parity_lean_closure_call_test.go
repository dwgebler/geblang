package bytecode_test

import (
	"bytes"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const leanClosureProgram = `import io;

func add(int a, int b): int {
    return a + b;
}

func twice(any next): any {
    return func(int a, int b): int { return next(a, b) * 2; };
}

@twice
func doubled(int a, int b): int {
    return a + b;
}

func half(decimal d): decimal {
    return d / 2;
}

func shout(string s, any extra): string {
    return s.upper() + "${extra}";
}

func boom(int n): int {
    throw RuntimeError("boom ${n}");
}

func countdown(int n): int {
    let self = countdown;
    if (n == 0) {
        return 0;
    }
    return 1 + self(n - 1);
}

func generic<T>(T value): T {
    let echo = func(T v): T { return v; };
    return echo(value);
}

class Holder {
    func make(int base): any {
        return func(int x): int { return base + x; };
    }
}

class SubHolder extends Holder {
    func run(): int {
        let f = this.make(10);
        int total = 0;
        for (int i = 0; i < 3; i++) {
            total = total + f(i);
        }
        return total;
    }
}

let f = add;
int total = 0;
for (int i = 0; i < 5; i++) {
    total = f(total, i);
}
io.println(total);

int captured = 1;
let bump = func(int amount): int {
    captured = captured + amount;
    return captured;
};
bump(2);
bump(3);
io.println(captured);

let named = func(int x): int { return x * 3; };
io.println(named(4));

let big = f(9223372036854775807, 1);
io.println(big);
io.println(f(2, 3));

let d = doubled;
io.println(d(2, 3));

let h = half;
io.println(h(5));

let sh = shout;
io.println(sh("hi", 7));

io.println(countdown(20));
io.println(generic(5));
io.println(generic("s"));
io.println(SubHolder().run());

let thrower = boom;
try {
    thrower(4);
} catch (Error e) {
    io.println(e.message);
    for (frame in e.stackTrace().toList()) {
        io.println((frame as dict<string, any>)["function"]);
    }
}

let inner = func(int n): int { return thrower(n); };
try {
    inner(5);
} catch (Error e) {
    for (frame in e.stackTrace().toList()) {
        io.println((frame as dict<string, any>)["function"]);
    }
}
`

const leanClosureWant = `10
6
12
9223372036854775808
5
10
2.5
HI7
20
5
s
33
boom 4
boom
<top level>
boom
<closure>
<top level>
`

func compileLeanClosure(t *testing.T) bytecode.Chunk {
	t.Helper()
	p := parser.New(lexer.New(leanClosureProgram))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(leanClosureProgram), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	return chunk
}

func TestParityLeanClosureCall_MatchEvaluator(t *testing.T) {
	// Act
	ev, vm := parityOutputs(t, leanClosureProgram)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != leanClosureWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, leanClosureWant)
	}
}

func TestLeanClosureCall_SurvivesChunkRoundTrip(t *testing.T) {
	// Arrange
	encoded, err := bytecode.Encode(compileLeanClosure(t))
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
	if out.String() != leanClosureWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", out.String(), leanClosureWant)
	}
}

func TestParityLeanClosureCall_DepthLimitThroughFunctionValue(t *testing.T) {
	// Arrange
	source := `import io;
func down(int n): int {
    let self = down;
    return 1 + self(n + 1);
}
io.println(down(0));
`

	// Act
	ev, vm := depthLimitOutputs(t, t.TempDir(), source, 50)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if !strings.Contains(vm, "maximum call depth exceeded (50)") {
		t.Fatalf("missing depth error:\n%s", vm)
	}
}

func TestParityLeanClosureCall_CrossModuleValues(t *testing.T) {
	// Arrange
	donor := `module lean_donor;

int calls = 0;

export func add(int a, int b): int {
    calls++;
    return a + b;
}

export func counted(): int { return calls; }

export func adder(int base): any {
    return func(int x): int { return base + x; };
}

export func apply(any fn, int times): int {
    int total = 0;
    for (int i = 0; i < times; i++) { total = fn(total, i); }
    return total;
}
`
	main := `import io;
import lean_donor;

let f = lean_donor.add;
int total = 0;
for (int i = 0; i < 4; i++) { total = f(total, i); }
io.println(total);
io.println(lean_donor.counted());
let g = lean_donor.adder(100);
io.println(g(5));
func local(int a, int b): int { return a * 10 + b; }
io.println(lean_donor.apply(local, 3));
`

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"lean_donor.gb": donor}, main)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "6\n4\n105\n12\n"; vm != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, want)
	}
}
