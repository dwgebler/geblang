package bytecode_test

import "testing"

func TestMagicCallRejectsNamedArgumentsParity(t *testing.T) {
	donor := `module dyns;

export class Dyn {
    func __call(string name, list<any> args): any { return "call:" + name; }
    static func __callStatic(string name, list<any> args): any { return "scall:" + name; }
}

export class DynKid extends Dyn {}

export func callNamed(any target): any { return target.viaDonor(x: 1); }
`
	source := `
import io;
import dyns;

class Local {
    func __call(string name, list<any> args): any { return "l:" + name; }
    static func __callStatic(string name, list<any> args): any { return "ls:" + name; }
}

class LocalKid extends Local {}

class ForeignKid extends dyns.Dyn {}

class Plain {}

func probe(string label, any f): void {
    try {
        io.println("${label} ok ${f()}");
    } catch (RuntimeError e) {
        io.println("${label} ${e.message}");
    }
}

any l = Local();
any lk = LocalKid();
any d = dyns.Dyn();
any fk = ForeignKid();
any p = Plain();
probe("named", func(): any { return l.nope(x: 1); });
probe("mixed", func(): any { return l.nope(1, x: 2); });
probe("spread", func(): any { return l.nope(...{"x": 1}); });
probe("kid", func(): any { return lk.nope(x: 1); });
probe("static", func(): any { return Local.snope(x: 1); });
probe("staticKid", func(): any { return LocalKid.snope(x: 1); });
probe("staticSpread", func(): any { return Local.snope(...{"x": 1}); });
probe("imported", func(): any { return d.nope(x: 1); });
probe("importedKid", func(): any { return dyns.DynKid().nope(x: 1); });
probe("foreignKid", func(): any { return fk.nope(x: 1); });
probe("importedStatic", func(): any { return dyns.Dyn.snope(x: 1); });
probe("foreignKidStatic", func(): any { return ForeignKid.snope(x: 1); });
probe("inDonor", func(): any { return dyns.callNamed(l); });
probe("plainStatic", func(): any { any c = Plain; return c.snope(x: 1); });
probe("plain", func(): any { return p.nope(x: 1); });
probe("positional", func(): any { return l.nope(1); });
probe("positionalStatic", func(): any { return Local.snope(1); });
probe("positionalImported", func(): any { return d.nope(1); });
`
	want := `named Local.nope is handled by __call, which does not accept named arguments; declare __call(string name, list<any> args, dict<string, any> named) to accept them
mixed Local.nope is handled by __call, which does not accept named arguments; declare __call(string name, list<any> args, dict<string, any> named) to accept them
spread Local.nope is handled by __call, which does not accept named arguments; declare __call(string name, list<any> args, dict<string, any> named) to accept them
kid LocalKid.nope is handled by __call, which does not accept named arguments; declare __call(string name, list<any> args, dict<string, any> named) to accept them
static Local.snope is handled by __callStatic, which does not accept named arguments; declare __callStatic(string name, list<any> args, dict<string, any> named) to accept them
staticKid LocalKid.snope is handled by __callStatic, which does not accept named arguments; declare __callStatic(string name, list<any> args, dict<string, any> named) to accept them
staticSpread Local.snope is handled by __callStatic, which does not accept named arguments; declare __callStatic(string name, list<any> args, dict<string, any> named) to accept them
imported Dyn.nope is handled by __call, which does not accept named arguments; declare __call(string name, list<any> args, dict<string, any> named) to accept them
importedKid DynKid.nope is handled by __call, which does not accept named arguments; declare __call(string name, list<any> args, dict<string, any> named) to accept them
foreignKid ForeignKid.nope is handled by __call, which does not accept named arguments; declare __call(string name, list<any> args, dict<string, any> named) to accept them
importedStatic Dyn.snope is handled by __callStatic, which does not accept named arguments; declare __callStatic(string name, list<any> args, dict<string, any> named) to accept them
foreignKidStatic ForeignKid.snope is handled by __callStatic, which does not accept named arguments; declare __callStatic(string name, list<any> args, dict<string, any> named) to accept them
inDonor Local.viaDonor is handled by __call, which does not accept named arguments; declare __call(string name, list<any> args, dict<string, any> named) to accept them
plainStatic unknown static method Plain.snope
plain unknown method Plain.nope
positional ok l:nope
positionalStatic ok ls:snope
positionalImported ok call:nope
`
	ev, vm := parityModuleOutputs(t, map[string]string{"dyns.gb": donor}, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
