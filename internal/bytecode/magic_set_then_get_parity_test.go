package bytecode_test

import "testing"

func TestMagicSetThenGetCallsGetOnBothBackends(t *testing.T) {
	source := `import io;
class R { func __set(string n, any v): void {} func __get(string n): any { return 3; } }
class Bag {
    dict<string, any> store = {};
    func __set(string n, any v): void { this.store[n] = v; }
    func __get(string n): any { return this.store[n] ?? -1; }
}
class SubBag extends Bag {}
let r = R();
r.x = 5;
io.println(r.x);
for (any b in [Bag(), SubBag(), R()]) {
    b.x = 5;
    b.x += 1;
    b.x++;
    io.println(b.x);
}
`
	ev, vm := parityOutputs(t, source)
	want := "3\n7\n7\n3\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestMagicSetThenGetCallsGetCrossModuleOnBothBackends(t *testing.T) {
	modules := map[string]string{"msgdonor.gb": `module msgdonor;
export class Fixed { func __set(string n, any v): void {} func __get(string n): any { return 3; } }
export func roundTrip(any t): any { t.x = 5; return t.x; }
`}
	source := `import io;
import msgdonor;
class Local extends msgdonor.Fixed {}
let a = msgdonor.Fixed();
a.x = 5;
io.println(a.x);
let b = Local();
b.x = 5;
io.println(b.x);
io.println(msgdonor.roundTrip(Local()));
`
	ev, vm := parityModuleOutputs(t, modules, source)
	want := "3\n3\n3\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
