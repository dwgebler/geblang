package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const importedStaticDonor = `module ils_donor;

int calls = 0;

func twice(any target): any {
    return func(any ...args): any { target(...args); return target(...args); };
}

export class Ops {
    static int hits = 0;
    int v;
    func Ops(int v = 0) { this.v = v; }
    func get(): int { return this.v; }
    static func next(int x): int {
        Ops.hits += 1;
        return x + 1;
    }
    static func pick(int a): string { return "int"; }
    static func pick(string a): string { return "string"; }
    static func label(float x): string { return "${x}"; }
    static func boom(int x): int { throw ValueError("boom ${x}"); }
    static func make(int v): Ops { return Ops(v); }
    @twice
    static func dec(int n): int {
        calls = calls + n;
        return calls;
    }
    static func ident<T>(T v): T { return v; }
    static func __callStatic(string name, list args): string { return "static ${name}"; }
}

export class Base {
    static func next(int x): int { return x * 100; }
    static func base(int x): int { return x * 10; }
}

export class Child extends Base {
    static func own(int x): int { return x + 5; }
}

export enum Color { Red, Green; }
export dict<string, int> cfg = {"a": 1};
export any klass = Ops;
export func swapKlass(): void { klass = Base; }
export type OpsAlias = Ops;
`

const importedStaticRelay = `module ils_relay;
import ils_donor as d;

export class Grand extends d.Child {
    static func grand(int x): int { return x - 1; }
}

export func viaRelay(int n): int { return d.Ops.next(n); }
`

func TestParityImportedStaticCallSites(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"ils_donor.gb": importedStaticDonor, "ils_relay.gb": importedStaticRelay})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import ils_donor as d;
import ils_relay as r;

func trace(string s): int {
    io.println("trace " + s);
    return 1;
}

class Local {
    func run(int n): int { return d.Ops.next(n); }
}

int total = 0;
for (int i = 0; i < 5; i++) {
    total = total + d.Ops.next(i);
}
io.println(total);
io.println(Local().run(4));
let f = func(int n): int { return d.Ops.next(n) * 2; };
io.println(f(1));
io.println("${d.Ops.pick(1)} ${d.Ops.pick("x")}");
io.println(d.Ops.label(3));
io.println(d.Ops.make(7).get());
io.println(d.Ops.dec(2));
io.println(d.Ops.ident<int>(3));
io.println(d.Ops.whatever(1));
io.println(d.Child.base(2));
io.println(d.Child.own(2));
io.println(d.Child.next(2));
io.println(r.Grand.base(3));
io.println(r.Grand.grand(3));
io.println(r.viaRelay(8));
io.println(d.OpsAlias.next(40));
io.println(d.Color.values().length());
io.println(d.cfg.length());
for (int i = 0; i < 2; i++) {
    io.println(d.klass.next(i));
    d.swapKlass();
}
io.println(d.Ops.hits);
any s = "s";
for (int i = 0; i < 2; i++) {
    try {
        d.Missing.next(trace("missing"));
    } catch (Error e) {
        io.println(e.message);
    }
    try {
        d.Ops.boom(i);
    } catch (ValueError e) {
        io.println(e.message);
    }
    try {
        d.Ops.next(1, 2);
    } catch (Error e) {
        io.println(e.message);
    }
    try {
        d.Ops.next(s);
    } catch (Error e) {
        io.println(e.message);
    }
}
`)
	if ev != vm {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
	errs := func(i string) string {
		return "module d has no export Missing\nboom " + i + "\nno matching overload for Ops.next\nOps.next expects int for parameter 'x', got string\n"
	}
	want := "15\n5\n4\nint string\n3\n7\n4\n3\nstatic whatever\n20\n7\n200\n30\n2\n9\n41\n2\n1\n1\n100\n10\n" + errs("0") + errs("1")
	if vm != want {
		t.Fatalf("vm %q, want %q", vm, want)
	}
}

func TestImportedMemberCallsCompileToImportedStatic(t *testing.T) {
	source := `import ils_donor as d;
func shadowed(): int {
    let d = {"Ops": 1};
    return d.Ops.length();
}
d.Ops.next(1);
d.Ops.ident<int>(1);
d.Ops?.next(1);
d.Ops.next(x: 1);
`
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "ils")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	members, calls := 0, 0
	for _, instruction := range chunk.Instructions {
		switch instruction.Op {
		case bytecode.OpGetImportedMember:
			members++
		case bytecode.OpCallImportedStatic:
			calls++
		}
	}
	if members != 1 || calls != 1 {
		t.Fatalf("%d OpGetImportedMember and %d OpCallImportedStatic sites, want one each for the plain unshadowed call", members, calls)
	}
}
