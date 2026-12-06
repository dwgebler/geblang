package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ifaceDunderContractModule = `module contract;
export interface Hooked {
    func __serialize(): any { return {"via": "default"}; }
    func __string(): string { return "s"; }
    func __eq(any other): bool { return other == 5; }
    func __lt(any other): bool { return true; }
    func __lte(any other): bool { return true; }
    func __gt(any other): bool { return false; }
    func __gte(any other): bool { return false; }
    func __add(any other): any { return "add"; }
    func __sub(any other): any { return "sub"; }
    func __mul(any other): any { return "mul"; }
    func __div(any other): any { return "div"; }
    func __intdiv(any other): any { return "intdiv"; }
    func __mod(any other): any { return "mod"; }
    func __pow(any other): any { return "pow"; }
    func __bitand(any other): any { return "and"; }
    func __bitor(any other): any { return "or"; }
    func __bitxor(any other): any { return "xor"; }
    func __lshift(any other): any { return "shl"; }
    func __rshift(any other): any { return "shr"; }
    func __bitnot(): any { return "bitnot"; }
    func __neg(): any { return "neg"; }
    func __not(): bool { return true; }
    func __index(any k): any { return "idx"; }
    func __setIndex(any k, any v): void { this.log.push("setIndex"); }
    func __contains(any k): bool { return true; }
    func __invoke(any x): any { return "inv${x}"; }
    func __get(string name): any { return "get"; }
    func __set(string name, any value): void { this.log.push("set"); }
    func __call(string name, list<any> args): any { return "call"; }
    func __enter(): any { this.log.push("enter"); return this; }
    func __exit(): void { this.log.push("exit"); }
    func __bool(): bool { return false; }
    func __int(): int { return 42; }
    func __float(): float { return 1.5f; }
    func __decimal(): decimal { return 2.5; }
}
export interface Iter {
    func __iter(): any { return [1, 2]; }
}
export interface Stepper {
    func __next(): any { this.n = this.n + 1; return this.n; }
    func __done(): bool { return this.n >= 2; }
}
export interface Stamped {
    func __clone(): void { this.tag = "cloned"; }
}
`

const ifaceDunderImplModule = `module impl;
import json;
import contract;
export class Impl implements contract.Hooked {
    list<string> log = [];
    func Impl() {}
}
export class ImplSub extends Impl {
    func ImplSub() { parent(); }
}
export class ImplIter implements contract.Iter {
    func ImplIter() {}
}
export class ImplStep implements contract.Stepper {
    int n = 0;
    func ImplStep() {}
}
export class ImplStamped implements contract.Stamped {
    string tag = "orig";
    func ImplStamped() {}
}
export func encode(any value): string { return json.stringify(value); }
`

const ifaceDunderMain = `import io;
import json;
import clone;
import contract;
import impl;
class Local implements contract.Hooked {
    list<string> log = [];
    func Local() {}
}
class SubLocal extends Local {
    func SubLocal() { parent(); }
}
class SubImpl extends impl.Impl {
    func SubImpl() { parent(); }
}
class LocalIter implements contract.Iter {
    func LocalIter() {}
}
class SubImplIter extends impl.ImplIter {
    func SubImplIter() { parent(); }
}
class LocalStep implements contract.Stepper {
    int n = 0;
    func LocalStep() {}
}
class LocalStamped implements contract.Stamped {
    string tag = "orig";
    func LocalStamped() {}
}
class SubImplStamped extends impl.ImplStamped {
    func SubImplStamped() { parent(); }
}
func takesCallable(callable c): any { return c(7); }
func ops(any t): string {
    list<any> r = ["${t}", t as string, t == 5, t != 5, t < 1, t <= 1, t > 1, t >= 1];
    r.push(t + 1);
    r.push(t - 1);
    r.push(t * 1);
    r.push(t / 1);
    r.push(t // 1);
    r.push(t % 1);
    r.push(t ** 1);
    r.push(t & 1);
    r.push(t | 1);
    r.push(t ^ 1);
    r.push(t << 1);
    r.push(t >> 1);
    r.push(~t);
    r.push(-t);
    r.push(!t);
    r.push(t["k"]);
    r.push("k" in t);
    r.push(t(3));
    r.push(t instanceof callable);
    r.push(takesCallable(t));
    r.push([1].map(t)[0]);
    r.push(t.missing);
    r.push(t.nothing(1));
    r.push(t as bool);
    r.push(t as int);
    r.push(t as float);
    r.push(t as decimal);
    r.push(json.stringify(t));
    r.push(impl.encode(t));
    t["k"] = 1;
    t.missing = 1;
    with (t) {
        t.log.push("body");
    }
    r.push(t.log.join("/"));
    return r.map((any v) => "${v}").join(",");
}
for (t in [Local(), SubLocal(), impl.Impl(), impl.ImplSub(), SubImpl()]) {
    io.println(ops(t));
}
for (s in [LocalIter(), impl.ImplIter(), SubImplIter(), LocalStep(), impl.ImplStep()]) {
    list<any> seen = [];
    for (x in s) {
        seen.push(x);
    }
    io.println(seen);
}
for (s in [LocalStamped(), impl.ImplStamped(), SubImplStamped()]) {
    any c = clone.deep(s);
    io.println("${c.tag} ${s.tag}");
}
`

func TestParityCrossModuleInterfaceDefaultDunders(t *testing.T) {
	dir := t.TempDir()
	for name, source := range map[string]string{"contract.gb": ifaceDunderContractModule, "impl.gb": ifaceDunderImplModule} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ev, vm := parityOutputsModulesDir(t, dir, ifaceDunderMain)
	line := `s,s,true,false,true,true,false,false,add,sub,mul,div,intdiv,mod,pow,and,or,xor,shl,shr,bitnot,neg,true,idx,true,inv3,true,inv7,inv1,get,call,false,42,1.5,2.5,{"via":"default"},{"via":"default"},setIndex/set/enter/body/exit` + "\n"
	want := strings.Repeat(line, 5) + strings.Repeat("[1, 2]\n", 5) + strings.Repeat("cloned orig\n", 3)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
