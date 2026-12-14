package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const discardedStoreProgram = `import io;

int g = 0;
int other = 3;
decimal dg = 1.5;
list<int> gl = [];
string gs = "";

func locals(int n): string {
    int i = 0;
    int t = 0;
    int o = 2;
    decimal d = 0.5;
    list<int> xs = [];
    for (int k = 0; k < n; k++) {
        t = t + k;
        t = t - 1;
        t = t + o;
        t = t - o;
        t = t + g;
        t = t - g;
        t += 2;
        i++;
        ++i;
        i--;
        --i;
        d++;
        ++d;
        xs = xs.push(k);
    }
    for (int v in [10, 20]) {
        t = t + v;
    }
    int a = 0;
    int b = 0;
    [a, b] = [7, 8];
    return "${t} ${i} ${d} ${xs} ${a} ${b}";
}

func globals(): string {
    g = 0;
    g = g + 4;
    g = g - 1;
    g = g + other;
    g = g - other;
    other = other + g;
    g++;
    ++g;
    g--;
    --g;
    dg++;
    gl = gl.push(g);
    gs = gs + "x";
    return "${g} ${other} ${dg} ${gl} ${gs}";
}

func overflow(): string {
    int big = 9223372036854775807;
    big++;
    int low = 0 - 9223372036854775807;
    low = low - 5;
    int step = 9223372036854775807;
    step += 1;
    return "${big} ${low} ${step}";
}

func captured(): int {
    int c = 0;
    let bump = func(): void { c++; c = c + 2; };
    bump();
    c++;
    ++c;
    c = c + 10;
    bump();
    return c;
}

func used(): string {
    int a = 0;
    int b = (a = 5) + 1;
    int c = a++;
    int d = ++a;
    int e = (a += 3);
    return "${a} ${b} ${c} ${d} ${e}";
}

class Tally {
    int n = 0;
    func add(int k): int {
        int local = 0;
        local = local + k;
        local++;
        this.n = this.n + local;
        return this.n;
    }
}

class SubTally extends Tally {
    func twice(int k): int {
        int r = 0;
        r = r + this.add(k);
        r = r + this.add(k);
        return r;
    }
}

func counting(int n): generator<int> {
    int i = 0;
    while (i < n) {
        i++;
        yield i;
    }
}

io.println(locals(4));
io.println(globals());
io.println(overflow());
io.println(captured());
io.println(used());
io.println(Tally().add(3));
io.println(SubTally().twice(2));
io.println([v for v in counting(3)]);
int top = 1;
top = top + 1;
top++;
io.println(top);
`

const discardedStoreWant = `40 0 8.5 [0, 1, 2, 3] 7 8
3 6 2.5 [3] x
9223372036854775808 -9223372036854775812 9223372036854775808
18
10 6 5 7 10
4
9
[1, 2, 3]
3
`

func TestParityDiscardedStores_MatchEvaluator(t *testing.T) {
	// Act
	ev, vm := parityOutputs(t, discardedStoreProgram)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != discardedStoreWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, discardedStoreWant)
	}
}

func compileDiscardedStore(t *testing.T) bytecode.Chunk {
	t.Helper()
	p := parser.New(lexer.New(discardedStoreProgram))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(discardedStoreProgram), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	return chunk
}

func TestDiscardedStores_StatementStoresSkipThePop(t *testing.T) {
	// Arrange
	chunk := compileDiscardedStore(t)
	wantDiscarded := []bytecode.Op{
		bytecode.OpSetLocal, bytecode.OpSetGlobal, bytecode.OpIncLocalInt, bytecode.OpDecLocalInt,
		bytecode.OpIncGlobalInt, bytecode.OpDecGlobalInt, bytecode.OpAddLocalIntConst, bytecode.OpSubLocalIntConst,
		bytecode.OpAddLocalIntLocal, bytecode.OpSubLocalIntLocal, bytecode.OpAddLocalIntGlobal, bytecode.OpSubLocalIntGlobal,
		bytecode.OpAddGlobalIntConst, bytecode.OpSubGlobalIntConst, bytecode.OpAddGlobalIntGlobal, bytecode.OpSubGlobalIntGlobal,
		bytecode.OpAppendLocalList, bytecode.OpAppendGlobalList,
	}

	// Act
	discarded := map[bytecode.Op]int{}
	pushing := map[bytecode.Op]int{}
	for i, instruction := range chunk.Instructions {
		if instruction.Discard {
			discarded[instruction.Op]++
			if i+1 < len(chunk.Instructions) && chunk.Instructions[i+1].Op == bytecode.OpPop {
				t.Errorf("instruction %d (op %d) is discarded but still followed by OpPop", i, instruction.Op)
			}
		} else {
			pushing[instruction.Op]++
		}
	}

	// Assert
	for _, op := range wantDiscarded {
		if discarded[op] == 0 {
			t.Errorf("op %d never emitted in statement form", op)
		}
	}
	for _, op := range []bytecode.Op{bytecode.OpSetLocal, bytecode.OpIncLocalInt} {
		if pushing[op] == 0 {
			t.Errorf("op %d never emitted in value form; used() needs its value", op)
		}
	}
}

func TestDiscardedStores_SurviveChunkRoundTrip(t *testing.T) {
	// Arrange
	encoded, err := bytecode.Encode(compileDiscardedStore(t))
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
	if out.String() != discardedStoreWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", out.String(), discardedStoreWant)
	}
}

func TestParityDiscardedStores_CrossModuleGlobalsAndInheritance(t *testing.T) {
	// Arrange
	donor := `module tally_donor;

int count = 0;

export func bump(int amount): int {
    count = count + amount;
    count++;
    ++count;
    return count;
}

export class Base {
    int total = 0;
    func add(int k): int {
        int step = 0;
        step = step + k;
        step++;
        this.total = this.total + step;
        return this.total;
    }
}
`
	main := `import io;
import tally_donor;

class Child extends tally_donor.Base {
    func addTwice(int k): int {
        int r = 0;
        r = r + this.add(k);
        r++;
        return r;
    }
}

int seen = 0;
seen = seen + tally_donor.bump(2);
seen = seen + tally_donor.bump(1);
io.println(seen);
Child c = Child();
io.println(c.addTwice(4));
io.println(c.add(1));
`

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"tally_donor.gb": donor}, main)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "11\n6\n7\n"; vm != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, want)
	}
}
