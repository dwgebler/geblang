package bytecode_test

import "testing"

func TestMagicCallNamedHookFormsParity(t *testing.T) {
	donor := `module dyns;

export class Dyn {
    func __call(string name, list<any> args): any { return "d1:${name}:${args}"; }
    func __call(string name, dict<string, any> named): any { return "d2:${name}:${named}"; }
    func __call(string name, list<any> args, dict<string, any> named): any { return "d3:${name}:${args}:${named}"; }
    static func __callStatic(string name, list<any> args): any { return "s1:${name}:${args}"; }
    static func __callStatic(string name, dict<string, any> named): any { return "s2:${name}:${named}"; }
    static func __callStatic(string name, list<any> args, dict<string, any> named): any { return "s3:${name}:${args}:${named}"; }
}

export class Only3 {
    func __call(string name, list<any> args, dict<string, any> named): any { return "o3:${name}:${args}:${named}"; }
    static func __callStatic(string name, list<any> args, dict<string, any> named): any { return "os3:${name}:${args}:${named}"; }
}

export class DynKid extends Dyn {}

export func callNamed(any target): any { return target.viaDonor(1, x: 2); }
`
	source := `
import io;
import dyns;

class Local {
    func __call(string name, list<any> args): any { return "l1:${name}:${args}"; }
    func __call(string name, dict<string, any> named): any { return "l2:${name}:${named}"; }
    func __call(string name, list<any> args, dict<string, any> named): any { return "l3:${name}:${args}:${named}"; }
    static func __callStatic(string name, list<any> args): any { return "ls1:${name}:${args}"; }
    static func __callStatic(string name, dict<string, any> named): any { return "ls2:${name}:${named}"; }
    static func __callStatic(string name, list<any> args, dict<string, any> named): any { return "ls3:${name}:${args}:${named}"; }
    func run(): any { return this.inner(1, k: 2); }
}

class Only2 {
    func __call(string name, dict<string, any> named): any { return "o2:${name}:${named}"; }
}

class Loose {
    func __call(string name, any args): any { return "loose:${name}:${args}"; }
}

class LocalKid extends Local {}
class ForeignKid extends dyns.Dyn {}
class ForeignOnly3Kid extends dyns.Only3 {}

class Mixed extends dyns.Only3 {
    func __call(string name, list<any> args): any { return "m1:${name}:${args}"; }
    static func __callStatic(string name, list<any> args): any { return "ms1:${name}:${args}"; }
}

func probe(string label, any f): void {
    try {
        io.println("${label} ok ${f()}");
    } catch (Error e) {
        io.println("${label} ${typeof(e)} ${e.message}");
    }
}

any l = Local();
any d = dyns.Dyn();
probe("pos", func(): any { return l.m(1, 2); });
probe("named", func(): any { return l.m(b: 1, a: 2); });
probe("mixed", func(): any { return l.m(1, a: 2); });
probe("spreadList", func(): any { return l.m(...[1, 2]); });
probe("spreadDict", func(): any { return l.m(...{"b": 1, "a": 2}); });
probe("spreadBoth", func(): any { return l.m(...[1], ...{"z": 3}); });
probe("dup", func(): any { return l.m(a: 1, ...{"a": 2}); });
probe("optional", func(): any { return l?.m(1, a: 2); });
probe("this", func(): any { return l.run(); });
probe("kid", func(): any { return LocalKid().m(1, a: 2); });
probe("only2Named", func(): any { return Only2().m(a: 1); });
probe("only2Mixed", func(): any { return Only2().m(1, a: 1); });
probe("only2Pos", func(): any { return Only2().m(1); });
probe("loose", func(): any { return Loose().m(a: 1); });
probe("loosePos", func(): any { return Loose().m(1); });
probe("static", func(): any { return Local.m(1, a: 2); });
probe("staticNamed", func(): any { return Local.m(a: 2); });
probe("staticPos", func(): any { return Local.m(2); });
probe("staticSpread", func(): any { return Local.m(...{"a": 2}); });
probe("staticKid", func(): any { return LocalKid.m(1, a: 2); });
probe("imported", func(): any { return d.m(1, a: 2); });
probe("importedNamed", func(): any { return d.m(a: 2); });
probe("importedPos", func(): any { return d.m(2); });
probe("importedKid", func(): any { return dyns.DynKid().m(1, a: 2); });
probe("foreignKid", func(): any { return ForeignKid().m(1, a: 2); });
probe("foreignKidNamed", func(): any { return ForeignKid().m(a: 2); });
probe("foreignKidPos", func(): any { return ForeignKid().m(2); });
probe("only3Pos", func(): any { return dyns.Only3().m(2); });
probe("only3Named", func(): any { return dyns.Only3().m(a: 2); });
probe("only3KidPos", func(): any { return ForeignOnly3Kid().m(2); });
probe("only3KidNamed", func(): any { return ForeignOnly3Kid().m(a: 2); });
probe("only3StaticPos", func(): any { return dyns.Only3.m(2); });
probe("only3KidStatic", func(): any { return ForeignOnly3Kid.m(2, a: 1); });
probe("importedStatic", func(): any { return dyns.Dyn.m(1, a: 2); });
probe("foreignKidStatic", func(): any { return ForeignKid.m(1, a: 2); });
probe("foreignKidStaticPos", func(): any { return ForeignKid.m(1); });
probe("foreignKidStaticSpread", func(): any { return ForeignKid.m(...{"a": 1}); });
probe("inDonor", func(): any { return dyns.callNamed(l); });
probe("mixedPos", func(): any { return Mixed().m(1); });
probe("mixedNamed", func(): any { return Mixed().m(1, a: 2); });
probe("mixedStaticPos", func(): any { return Mixed.m(1); });
probe("mixedStaticNamed", func(): any { return Mixed.m(1, a: 2); });
probe("mixedStaticSpread", func(): any { return Mixed.m(...{"a": 2}); });
`
	declare := "; declare __call(string name, list<any> args, dict<string, any> named) to accept them"
	want := `pos ok l1:m:[1, 2]
named ok l2:m:{"b": 1, "a": 2}
mixed ok l3:m:[1]:{"a": 2}
spreadList ok l1:m:[1, 2]
spreadDict ok l2:m:{"a": 2, "b": 1}
spreadBoth ok l3:m:[1]:{"z": 3}
dup RuntimeError Local.m parameter a passed more than once
optional ok l3:m:[1]:{"a": 2}
this ok l3:inner:[1]:{"k": 2}
kid ok l3:m:[1]:{"a": 2}
only2Named ok o2:m:{"a": 1}
only2Mixed RuntimeError Only2.m is handled by __call, which does not accept named arguments` + declare + `
only2Pos TypeError Only2.__call expects dict<string, any> for parameter 'named', got list (element at index 0 is int)
loose RuntimeError Loose.m is handled by __call, which does not accept named arguments` + declare + `
loosePos ok loose:m:[1]
static ok ls3:m:[1]:{"a": 2}
staticNamed ok ls2:m:{"a": 2}
staticPos ok ls1:m:[2]
staticSpread ok ls2:m:{"a": 2}
staticKid ok ls3:m:[1]:{"a": 2}
imported ok d3:m:[1]:{"a": 2}
importedNamed ok d2:m:{"a": 2}
importedPos ok d1:m:[2]
importedKid ok d3:m:[1]:{"a": 2}
foreignKid ok d3:m:[1]:{"a": 2}
foreignKidNamed ok d2:m:{"a": 2}
foreignKidPos ok d1:m:[2]
only3Pos ok o3:m:[2]:{}
only3Named ok o3:m:[]:{"a": 2}
only3KidPos ok o3:m:[2]:{}
only3KidNamed ok o3:m:[]:{"a": 2}
only3StaticPos ok os3:m:[2]:{}
only3KidStatic ok os3:m:[2]:{"a": 1}
importedStatic ok s3:m:[1]:{"a": 2}
foreignKidStatic ok s3:m:[1]:{"a": 2}
foreignKidStaticPos ok s1:m:[1]
foreignKidStaticSpread ok s2:m:{"a": 1}
inDonor ok l3:viaDonor:[1]:{"x": 2}
mixedPos ok m1:m:[1]
mixedNamed ok o3:m:[1]:{"a": 2}
mixedStaticPos ok ms1:m:[1]
mixedStaticNamed ok os3:m:[1]:{"a": 2}
mixedStaticSpread ok os3:m:[]:{"a": 2}
`
	ev, vm := parityModuleOutputs(t, map[string]string{"dyns.gb": donor}, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
