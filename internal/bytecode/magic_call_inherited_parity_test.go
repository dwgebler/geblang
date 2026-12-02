package bytecode_test

import "testing"

const magicCallInheritedDonor = `module mcdonor;
export class Base {
    func add(int n): int { return n + 1; }
    static func make(int n): int { return n * 100; }
}
export interface Greeter { func greet(int n): string { return "hi ${n}"; } }
export class MidMagic extends Base {
    func __call(string name, list args): string { return "mid " + name; }
}
export func callAdd(any o): any { return o.add(11); }
export func callMissing(any o): any { return o.qqq(11); }
`

func TestOwnMagicCallDoesNotShadowImportedMembersOnBothBackends(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"mcdonor.gb": magicCallInheritedDonor}, `import io;
import mcdonor;
class Magic extends mcdonor.Base {
    func __call(string name, list args): string { return "magic " + name; }
    static func __callStatic(string name, list args): string { return "static " + name; }
}
class MagicChild extends Magic {}
class Hello implements mcdonor.Greeter {
    func __call(string name, list args): string { return "hello " + name; }
}
class Own extends mcdonor.MidMagic {
    func __call(string name, list args): string { return "own " + name; }
}
class Plain extends mcdonor.MidMagic {}
io.println(Magic().add(1));
io.println(MagicChild().add(1));
io.println(Magic().add(...[6]));
io.println(Magic().missing(1));
io.println(Hello().greet(3));
io.println(Hello().other(3));
io.println(Own().add(1));
io.println(Own().qqq(1));
io.println(Plain().qqq(1));
io.println(Magic.make(2));
io.println(Magic.nothing(2));
io.println(mcdonor.callAdd(Magic()));
io.println(mcdonor.callMissing(Own()));
`)
	want := "2\n2\n7\nmagic missing\nhi 3\nhello other\n2\nown qqq\nmid qqq\n200\nstatic nothing\n12\nown qqq\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}
