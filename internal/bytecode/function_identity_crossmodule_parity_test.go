package bytecode_test

import "testing"

func TestParityFunctionIdentityAcrossModules(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"fid_donor.gb": `module fid_donor;

list<any> stored = [];
any slot = null;

export func echo(any f): any { return f; }
export func keep(any f): void {
    stored.push(f);
    slot = f;
}
export func first(): any { return stored[0]; }
export func current(): any { return slot; }
export func inList(any f): list<any> { return [f]; }
export func inDict(any f): dict<string, any> { return {"f": f}; }
export func same(any a, any b): bool { return a is b; }
export func call(any f): any { return f(); }
func helper(): string { return "helper"; }
export func ownRoundTrip(any cb): bool { return cb(helper) is helper; }
export func ownCall(any cb): string { return cb(helper)(); }
`})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import reflect;
import fid_donor;

int calls = 0;

func hello(): string {
    calls = calls + 1;
    return "hi";
}

func ident(any f): any { return f; }

class K {
    func m(): string { return "m"; }
    static func s(): string { return "s"; }
}

any lambda = func(): string { return "lam"; };
let k = K();
fid_donor.keep(hello);
io.println(fid_donor.echo(hello) is hello);
io.println(fid_donor.echo(lambda) is lambda);
io.println(fid_donor.echo(K.s) is K.s);
io.println(fid_donor.echo(k.m) is k.m);
io.println(fid_donor.first() is hello);
io.println(fid_donor.current() is hello);
io.println(fid_donor.inList(hello)[0] is hello);
io.println(fid_donor.inDict(hello)["f"] is hello);
io.println(fid_donor.same(hello, hello));
io.println(fid_donor.same(hello, ident));
io.println(fid_donor.ownRoundTrip(ident));
io.println(fid_donor.ownCall(ident));
io.println(reflect.location(fid_donor.echo(hello)) == reflect.location(hello));
io.println(fid_donor.echo(hello)());
io.println(fid_donor.call(hello));
io.println(fid_donor.echo(lambda)());
io.println(calls);
`)
	want := "true\ntrue\ntrue\nfalse\ntrue\ntrue\ntrue\ntrue\ntrue\nfalse\ntrue\nhelper\ntrue\nhi\nhi\nlam\n2\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
