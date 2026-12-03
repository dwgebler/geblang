package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const provenArgsPrelude = `import io;
func anyOf(any v): any { return v; }
class P {
    int v;
    func P(int v) { this.v = v; }
}
class Q extends P {
    func Q(int v) { parent(v); }
}
func takes(string s, P p, bool b, decimal d, float f, int i): string {
    return "${s} ${p.v} ${b} ${d} ${f} ${i}";
}
func onlyQ(Q q): int { return q.v; }
func str(string s): string { return s; }
`

func provenCallMasks(t *testing.T, source string) []int64 {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	var masks []int64
	for _, instruction := range chunk.Instructions {
		if instruction.Op == bytecode.OpCall && len(instruction.Operands) == 3 {
			masks = append(masks, instruction.Operands[2])
		}
	}
	return masks
}

func TestProvenArgumentsSkipOnlyProvenChecks(t *testing.T) {
	source := provenArgsPrelude + `
P gp = Q(2);
string gs = "g";
func forward(string s, P p): string { return takes(s, p, false, 2.5, 1.5f, 7); }
io.println(takes("a", P(1), true, 1.5, 2.5f, 3));
io.println(takes("${gs}!", Q(4), true, 1.5, 2.5f, 3));
io.println(forward(gs, gp));
io.println(onlyQ(Q(5)));
`
	ev, vm := parityOutputs(t, source)
	want := "a 1 true 1.5 2.5 3\ng! 4 true 1.5 2.5 3\ng 2 false 2.5 1.5 7\n5\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
	masks := provenCallMasks(t, source)
	if len(masks) < 4 {
		t.Fatalf("expected proven call sites, got masks %v", masks)
	}
}

func TestProvenArgumentsStillRejectWrongValues(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"destructured global", `string d = "x";
try { [d] = anyOf([5]); io.println(str(d)); } catch (TypeError e) { io.println(e.message); }`, "type error: cannot assign int to string\n"},
		{"destructured later in a function", `string d = "x";
func clobber(): void { [d] = anyOf([6]); }
func use(): void { io.println(str(d)); }
try { clobber(); use(); } catch (TypeError e) { io.println(e.message); }`, "type error: cannot assign int to string\n"},
		{"destructuring statement on a local", `func run(): void {
    string d = "x";
    int other = 0;
    let pair = anyOf([7, 8]);
    try { [d, other] = pair; io.println(str(d)); } catch (TypeError e) { io.println(e.message); }
}
run();`, "type error: cannot assign int to string\n"},
		{"uninitialized typed global", `string u;
try { str(u); } catch (TypeError e) { io.println(e.message); }`, "str expects string for parameter 's', got null\n"},
		{"parent instance into subclass local", `try {
    Q q = anyOf(P(1));
    io.println(onlyQ(q));
} catch (TypeError e) { io.println(e.message); }`, "type error: cannot assign P to Q\n"},
		{"any value through typed local", `try {
    string s = anyOf(3);
    io.println(str(s));
} catch (TypeError e) { io.println(e.message); }`, "type error: cannot assign int to string\n"},
		{"null through nullable local", `?string n = null;
try { str(n); } catch (TypeError e) { io.println(e.message); }`, "str expects string for parameter 's', got null\n"},
		{"param defaulted to null", `func inner(string s = null): string { return str(s); }
try { inner(); } catch (TypeError e) { io.println(e.message); }`, "inner expects string for parameter 's', got null\n"},
	}
	for _, tc := range cases {
		ev, vm := parityOutputs(t, provenArgsPrelude+tc.body+"\n")
		if ev != tc.want || vm != tc.want {
			t.Fatalf("%s: evaluator %q, vm %q, want %q", tc.name, ev, vm, tc.want)
		}
	}
}

func TestProvenArgumentsThroughDecoratorStillChecked(t *testing.T) {
	source := `import io;
func swap(callable fn): callable { return func(any ...args): any { return fn(5); }; }
@swap
func named(string s): string { return s; }
try { io.println(named("a")); } catch (TypeError e) { io.println(e.message); }
`
	ev, vm := parityOutputs(t, source)
	want := "named expects string for parameter 's', got int\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestProvenArgumentsDropBindingsWrittenAnywhere(t *testing.T) {
	nonzero := func(masks []int64) bool {
		for _, m := range masks {
			if m != 0 {
				return true
			}
		}
		return false
	}
	base := provenArgsPrelude + "string d = \"x\";\nfunc use(): string { return str(d); }\n"
	if !nonzero(provenCallMasks(t, base)) {
		t.Fatalf("an unwritten typed global should be proven")
	}
	for _, write := range []string{"[d] = anyOf([5]);\n", "func later(): void { d = anyOf(5); }\n", "func bump(): void { d += \"y\"; }\n", "let f = func(): void { [d] = anyOf([1]); };\n"} {
		if masks := provenCallMasks(t, base+write); nonzero(masks) {
			t.Fatalf("%q: masks %v", write, masks)
		}
	}
}
