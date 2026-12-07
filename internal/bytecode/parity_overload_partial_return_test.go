package bytecode_test

import "testing"

const overloadPartialReturnPrelude = `import io;

func pick(int x): ?int { return x + 1; }
func pick(string s): ?int { return null; }
func uni(int x): int|string { return x; }
func uni(bool b): int|string { return "s"; }
func load(string id): int { return 1; }
func load(string id): string { return "one"; }

class K {
    func K(int x) { }
    func K(string s) { }
    func m(int x): ?int { return x * 2; }
    func m(string s): ?int { return null; }
    static func s(int x): ?int { return x * 3; }
    static func s(string s): ?int { return null; }
}

class Sub extends K {
    func Sub() { parent(1); }
}

func run(any a): void {
    int y = 0;
    try { y = pick(a); io.println("fn ${y}"); } catch (Error e) { io.println("fn: ${e.message}"); }
    try { int z = pick(a); io.println("decl ${z}"); } catch (Error e) { io.println("decl: ${e.message}"); }
    try { y = K(a).m(a); io.println("method ${y}"); } catch (Error e) { io.println("method: ${e.message}"); }
    try { y = Sub().m(a); io.println("inherited ${y}"); } catch (Error e) { io.println("inherited: ${e.message}"); }
    try { y = K.s(a); io.println("static ${y}"); } catch (Error e) { io.println("static: ${e.message}"); }
    try { y = uni(a); io.println("union ${y}"); } catch (Error e) { io.println("union: ${e.message}"); }
}
`

func TestParityOverloadPartialReturnSelectsByArguments(t *testing.T) {
	source := overloadPartialReturnPrelude + `
run(5);
run("x");
run(true);
int n = load("a");
string w = load("b");
io.println("${n} ${w}");
`
	want := `fn 6
decl 6
method 10
inherited 10
static 15
union 5
fn: type error: cannot assign null to int
decl: type error: cannot assign null to int
method: type error: cannot assign null to int
inherited: type error: cannot assign null to int
static: type error: cannot assign null to int
union: no matching overload for uni
fn: no matching overload for pick
decl: no matching overload for pick
method: no matching overload for K
inherited: no matching overload for Sub.m
static: no matching overload for K.s
union: type error: cannot assign string to int
1 one
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityOverloadPartialReturnAcrossModules(t *testing.T) {
	donor := `module overload_donor;

export func pick(int x): ?int { return x + 1; }
export func pick(string s): ?int { return null; }

export class K {
    func K(int x) { }
    func K(string s) { }
    func m(int x): ?int { return x * 2; }
    func m(string s): ?int { return null; }
    static func s(int x): ?int { return x * 3; }
    static func s(string s): ?int { return null; }
}
`
	main := `import io;
import overload_donor;
from overload_donor import pick;

class Local extends overload_donor.K {
    func Local() { parent(1); }
}

func run(any a): void {
    int y = 0;
    try { y = overload_donor.pick(a); io.println("module ${y}"); } catch (Error e) { io.println("module: ${e.message}"); }
    try { y = pick(a); io.println("from ${y}"); } catch (Error e) { io.println("from: ${e.message}"); }
    try { y = overload_donor.K(a).m(a); io.println("method ${y}"); } catch (Error e) { io.println("method: ${e.message}"); }
    try { y = Local().m(a); io.println("inherited ${y}"); } catch (Error e) { io.println("inherited: ${e.message}"); }
    try { y = overload_donor.K.s(a); io.println("static ${y}"); } catch (Error e) { io.println("static: ${e.message}"); }
}
run(5);
run("x");
`
	want := `module 6
from 6
method 10
inherited 10
static 15
module: type error: cannot assign null to int
from: type error: cannot assign null to int
method: type error: cannot assign null to int
inherited: type error: cannot assign null to int
static: type error: cannot assign null to int
`
	ev, vm := parityModuleOutputs(t, map[string]string{"overload_donor.gb": donor}, main)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
