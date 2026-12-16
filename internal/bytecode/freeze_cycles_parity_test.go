package bytecode_test

import "testing"

const freezeCyclesParitySource = `import freeze;
import io;

class Node {
    string name;
    any next = null;

    func Node(string name) {
        this.name = name;
    }
}

let a = Node("a");
let b = Node("b");
a.next = b;
b.next = a;
freeze.deep(a);
io.println("${freeze.isFrozen(b)} ${(b.next as Node) is a}");

list<any> items = [1];
items.push(items);
let frozenItems = freeze.deep(items) as list<any>;
io.println("${frozenItems[1] is frozenItems} ${freeze.isFrozen(items)}");

dict<string, any> config = {"name": "root"};
config["self"] = config;
let frozenConfig = freeze.deep(config) as dict<string, any>;
io.println("${frozenConfig["self"] is frozenConfig} ${frozenConfig["self"]["name"]}");

let item = Node("item");
let frozenBag = freeze.deep({item}) as set<any>;
dict<any, string> labels = {};
labels[item] = "first";
let frozenLabels = freeze.deep(labels) as dict<any, string>;
io.println("${frozenBag.contains(item)} ${frozenLabels[item]}");

let key = Node("key");
dict<any, string> keyed = {};
keyed[key] = "value";
let frozenKeyed = freeze.deep(keyed) as dict<any, string>;
io.println("${freeze.isFrozen(key)} ${frozenKeyed[key]}");

dict<any, string> owners = {};
owners[Node("a")] = "alice";
owners[Node("a")] = "bob";
try {
    freeze.deep(owners);
} catch (ValueError e) {
    io.println(e.message);
}
`

func TestFreezeDeepCycles_MatchOnBothBackends(t *testing.T) {
	// Arrange
	want := "true true\ntrue false\ntrue root\ntrue first\ntrue value\nfreeze.deep: two dict keys or set elements become equal once frozen\n"

	// Act
	evalOut, vmOut := parityOutputsStdlib(t, freezeCyclesParitySource)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q, want %q", evalOut, want)
	}
}
