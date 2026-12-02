package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const importedCallDonor = `module icall_donor;

int counter = 0;

export func get(int a): int { return a + 1; }
export func length(): int { return 7; }
export func ident<T>(T v): T { return v; }
export func pick(int a): string { return "int"; }
export func pick(string a): string { return "string"; }
export func bump(): int {
    counter = counter + 1;
    return counter;
}
export int limit = 3;
func first(int v): int { return v + 100; }
func second(int v): int { return v + 200; }
export any handler = first;
export func swapHandler(): void { handler = second; }

export class Box {
    int v;
    func Box(int v) { this.v = v; }
    func get(int x): int { return this.v + x; }
}
`

const importedCallRelay = `module icall_relay;
import icall_donor as donor;

export class Holder {
    int total;
    func Holder(int n) {
        this.total = donor.get(n);
    }
    func add(int n): int {
        this.total += donor.get(n);
        return this.total;
    }
}

export func viaRelay(int n): int {
    let h = Holder(n);
    return h.add(n);
}
`

func TestParityImportedCallSites(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"icall_donor.gb": importedCallDonor, "icall_relay.gb": importedCallRelay})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import icall_donor as donor;
import icall_relay as relay;

class Local {
    func get(int a): int { return a * 10; }
}

func shadowed(): int {
    let donor = Local();
    return donor.get(2);
}

class User {
    int seen;
    func User(int n) { this.seen = donor.get(n); }
    func more(int n): int {
        this.seen += donor.get(n);
        return this.seen;
    }
}

int total = 0;
for (int i = 0; i < 10; i++) {
    total += donor.get(i);
}
io.println(total);
io.println(donor.length());
io.println(shadowed());
io.println("${donor.ident<int>(3)} ${donor.ident("s")}");
io.println("${donor.pick(1)} ${donor.pick("x")}");
let u = User(1);
io.println(u.more(2));
let add = func(int n): int { return donor.get(n) * 2; };
io.println(add(4));
io.println(relay.viaRelay(5));
io.println(relay.Holder(1).add(1));
io.println(donor.Box(3).get(4));
io.println(donor.limit);
for (int i = 0; i < 2; i++) {
    io.println(donor.handler(i));
    donor.swapHandler();
}
for (int i = 0; i < 3; i++) {
    donor.bump();
}
io.println(donor.bump());
for (int i = 0; i < 2; i++) {
    try {
        donor.missing(1);
    } catch (Error e) {
        io.println(e.message);
    }
    try {
        donor.limit(1);
    } catch (Error e) {
        io.println(e.message);
    }
    try {
        donor.get(1, 2);
    } catch (Error e) {
        io.println(e.message);
    }
}
`)
	if ev != vm {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
	errs := "module donor has no export missing\ndonor.limit is not callable\nget expects at most 1 arguments, got 2\n"
	want := "55\n7\n20\n3 s\nint string\n5\n10\n12\n4\n7\n3\n100\n201\n4\n" + errs + errs
	if vm != want {
		t.Fatalf("vm %q, want %q", vm, want)
	}
}

func TestImportAliasCallsCompileToImportedCall(t *testing.T) {
	source := `import icall_donor as donor;
func shadowed(): int {
    let donor = [1];
    return donor.length();
}
donor.get(1);
donor.ident<int>(1);
`
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "icall")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	imported := 0
	for _, instruction := range chunk.Instructions {
		if instruction.Op == bytecode.OpCallImported {
			imported++
		}
	}
	if imported != 1 {
		t.Fatalf("%d OpCallImported sites, want only the unshadowed call without type arguments", imported)
	}
}
