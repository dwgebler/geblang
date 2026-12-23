package bytecode_test

import "testing"

const reachesDonorModule = `module reachdonor;
export class Holder {
    any held = null;
    list<any> _stash = [];
}
export func hold(any value): Holder {
    let h = Holder();
    h._stash.push(value);
    return h;
}
`

const reachesSource = `import io;
import reflect;
import reachdonor;
class Base {
    list<any> _hidden = [];
}
class Node extends Base {
    any next = null;
}
class Leaf extends Node {
}
let target = [1];
let byList = [[0], [[target]]];
let byDictValue = {"a": {"b": target}};
let byDictKey = {{target}: 1};
let bySet = {"x", {target}};
let inherited = Leaf();
inherited._hidden.push({"k": target});
let own = Node();
own.next = target;
let a = Node();
let b = Node();
a.next = b;
b.next = [a, b];
let foreign = reachdonor.hold(target);
let shared = {"self": null};
shared["self"] = shared;
io.println(reflect.reaches(target, target));
io.println(reflect.reaches(byList, target));
io.println(reflect.reaches(byDictValue, target));
io.println(reflect.reaches(byDictKey, target));
io.println(reflect.reaches(bySet, target));
io.println(reflect.reaches(inherited, target));
io.println(reflect.reaches(own, target));
io.println(reflect.reaches(a, target));
io.println(reflect.reaches(a, b));
io.println(reflect.reaches(b, a));
io.println(reflect.reaches(foreign, target));
io.println(reflect.reaches(shared, target));
io.println(reflect.reaches(byList, [1]));
io.println(reflect.reaches(byList, 0));
io.println(reflect.reaches(byList, 0.0f));
io.println(reflect.reaches(byList, null));
io.println(reflect.reaches(Node(), null));
io.println(reflect.reaches(byDictValue, "b"));
io.println(reflect.reaches("text", "text"));
`

func TestParityReflectReaches_WalksContainersAndFieldsByIdentity(t *testing.T) {
	// Arrange
	want := "true\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\nfalse\ntrue\ntrue\ntrue\nfalse\nfalse\ntrue\nfalse\nfalse\ntrue\ntrue\ntrue\n"

	// Act
	eval, vm := parityModuleOutputs(t, map[string]string{"reachdonor.gb": reachesDonorModule}, reachesSource)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm   %q\nwant %q", eval, vm, want)
	}
}
