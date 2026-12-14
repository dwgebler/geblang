package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const globalBoundProgram = `import io;

int n = 4;
int top = 9223372036854775807;

func comparisons(): string {
    string out = "";
    for (int i = 0; i < n; i++) { out = out + "a${i}"; }
    int k = 0;
    while (k <= n) { k++; }
    out = out + " le${k}";
    while (k > n) { k--; }
    out = out + " gt${k}";
    while (k >= n) { k = k - 3; }
    out = out + " ge${k}";
    while (k != n) { k++; }
    out = out + " ne${k}";
    while (k == n) { k++; }
    return out + " eq${k}";
}

func bigInts(): string {
    int j = 9223372036854775806;
    while (j < top) { j++; }
    j++;
    string out = "";
    while (j > top) { out = out + "past"; j = top; }
    return "${out} ${j}";
}

func boundMoves(): int {
    int count = 0;
    for (int i = 0; i < n; i++) {
        count++;
        if (i == 1) { n = n + 2; }
    }
    n = 4;
    return count;
}

func captured(): int {
    int c = 0;
    let bump = func(): void { c++; };
    while (c < n) { bump(); }
    return c;
}

class Walker {
    func walk(): int {
        int s = 0;
        for (int i = 0; i < n; i++) { s = s + i; }
        return s;
    }
}

class FarWalker extends Walker {
    func far(): int { return this.walk() * 10; }
}

func upTo(): generator<int> {
    int i = 0;
    while (i < n) {
        yield i;
        i++;
    }
}

io.println(comparisons());
io.println(bigInts());
io.println(boundMoves());
io.println(captured());
io.println(FarWalker().far());
io.println([v for v in upTo()]);
n = 0;
io.println(comparisons());
`

const globalBoundWant = `a0a1a2a3 le5 gt4 ge1 ne4 eq5
past 9223372036854775807
6
4
60
[0, 1, 2, 3]
 le1 gt0 ge-3 ne0 eq1
`

func compileGlobalBound(t *testing.T) bytecode.Chunk {
	t.Helper()
	p := parser.New(lexer.New(globalBoundProgram))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(globalBoundProgram), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	return chunk
}

func TestParityGlobalBoundCompare_MatchEvaluator(t *testing.T) {
	// Act
	ev, vm := parityOutputs(t, globalBoundProgram)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != globalBoundWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, globalBoundWant)
	}
}

func TestGlobalBoundCompare_FusedForEveryComparison(t *testing.T) {
	// Arrange
	chunk := compileGlobalBound(t)

	// Act
	compares := map[bytecode.Op]bool{}
	for _, instruction := range chunk.Instructions {
		if instruction.Op == bytecode.OpJumpIfLocalCmpIntGlobal {
			compares[bytecode.Op(instruction.Operands[3])] = true
		}
	}

	// Assert
	for _, op := range []bytecode.Op{
		bytecode.OpJumpIfNotLessInt, bytecode.OpJumpIfNotLessEqualInt, bytecode.OpJumpIfNotGreaterInt,
		bytecode.OpJumpIfNotGreaterEqualInt, bytecode.OpJumpIfNotEqualInt, bytecode.OpJumpIfEqualInt,
	} {
		if !compares[op] {
			t.Errorf("comparison %d against a global bound was not fused", op)
		}
	}
}

func TestGlobalBoundCompare_SurvivesChunkRoundTrip(t *testing.T) {
	// Arrange
	encoded, err := bytecode.Encode(compileGlobalBound(t))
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
	if out.String() != globalBoundWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", out.String(), globalBoundWant)
	}
}

func TestParityGlobalBoundCompare_CrossModule(t *testing.T) {
	// Arrange
	donor := `module bound_donor;

int limit = 3;

export func count(): int {
    int c = 0;
    for (int i = 0; i < limit; i++) { c++; }
    return c;
}

export func setLimit(int v): void { limit = v; }

export class Counter {
    func run(): int {
        int c = 0;
        while (c <= limit) { c++; }
        return c;
    }
}
`
	main := `import io;
import bound_donor;

class SubCounter extends bound_donor.Counter {
    func twice(): int { return this.run() + this.run(); }
}

int local = 2;
int seen = 0;
for (int i = 0; i < local; i++) { seen = seen + bound_donor.count(); }
io.println(seen);
bound_donor.setLimit(5);
io.println(bound_donor.count());
io.println(SubCounter().twice());
`

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"bound_donor.gb": donor}, main)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "6\n5\n12\n"; vm != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, want)
	}
}
