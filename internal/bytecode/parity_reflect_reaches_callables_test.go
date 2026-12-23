package bytecode_test

import "testing"

func TestParityReflectReaches_WalksEnumPayloadsReceiversAndClosureCaptures(t *testing.T) {
	// Arrange
	donor := `module rcdonor;
export enum Wrap {
    Some(any),
    None
}
export class Holder {
    list<int> data = [];
    func count(): int { return this.data.length(); }
    func watcher(): func(): int {
        let extra = [99];
        return func(): int { return this.data.length() + extra.length(); };
    }
}
export class Child extends Holder {
}
export func capturing(list<int> seed): func(): int {
    let kept = seed;
    return func(): int { return kept.length(); };
}
export func roundTrip(any f): any {
    return f;
}
`
	source := `import io;
import reflect;
import rcdonor;
enum Res {
    Ok(any),
    Empty
}
class Box {
    list<int> items = [];
    func size(): int { return this.items.length(); }
    func adder(): func(int): void { return func(int x): void { this.items.push(x); }; }
}
class SubBox extends Box {
}
let moduleLevel = [0];
func captured(): list<any> {
    let inner = [1];
    let other = [2];
    let shadow = [3];
    let f = func(): int { let shadow = [4]; return inner.length() + shadow.length(); };
    func named(): int { return other.length(); }
    list<any> loop = [];
    let g = func(): int { return loop.length(); };
    loop.push(g);
    return [f, inner, other, shadow, named, g, rcdonor.roundTrip(f)];
}
let c = captured();
let payload = [5];
list<any> enumLoop = [];
let cyclic = Res.Ok(enumLoop);
enumLoop.push(cyclic);
let box = Box();
let sub = SubBox();
let child = rcdonor.Child();
let seed = [6];
let checks = [
    reflect.reaches(Res.Ok(payload), payload), reflect.reaches(Res.Empty, payload), reflect.reaches(rcdonor.Wrap.Some(payload), payload),
    reflect.reaches(enumLoop, cyclic), reflect.reaches(cyclic, [0]),
    reflect.reaches(box.size, box.items), reflect.reaches(sub.size, sub), reflect.reaches(child.count, child.data), reflect.reaches(payload.push, payload),
    reflect.reaches(c[0], c[1]), reflect.reaches(c[0], c[2]), reflect.reaches(c[0], c[3]), reflect.reaches(c[4], c[2]),
    reflect.reaches(c[5], [0]), reflect.reaches(c[6], c[1]),
    reflect.reaches(func(): int { return moduleLevel.length(); }, moduleLevel),
    reflect.reaches(box.adder(), box), reflect.reaches(sub.adder(), sub.items), reflect.reaches(child.watcher(), child),
    reflect.reaches(rcdonor.capturing(seed), seed)
];
io.println(checks);
`
	want := "[true, false, true, true, false, true, true, true, true, true, false, false, true, false, true, false, true, true, true, true]\n"

	// Act
	eval, vm := parityModuleOutputs(t, map[string]string{"rcdonor.gb": donor}, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
