package bytecode_test

import (
	"strings"
	"testing"
)

const importedNamedCallDonor = `module incdonor;
export class Box {
    int size;
    string tag;
    func Box(int size, string tag = "t") { this.size = size; this.tag = tag; }
    func Box(string label) { this.size = label.length(); this.tag = label; }
    func show(): string { return "Box(${this.size}, ${this.tag})"; }
}
export class Pair<T> {
    T left;
    T right;
    func Pair(T left, T right) { this.left = left; this.right = right; }
    func show(): string { return "Pair(${this.left}, ${this.right})"; }
}
export func make(int x, string label = "a"): string { return "${label}${x}"; }
export func make(bool flag): string { return "flag ${flag}"; }
export func total(string label, int... values): string {
    int sum = 0;
    for (int v in values) { sum += v; }
    return "${label}=${sum}";
}
export func first<T>(list<T> items, T fallback): T {
    if (items.length() == 0) { return fallback; }
    return items[0];
}
`

func TestNamedCallsToImportedFunctionsAndConstructorsRunOnBothBackends(t *testing.T) {
	source := `import io;
import incdonor;
import incdonor as d;
from incdonor import make, Box, Pair, total, first;
any iv = 9;
any bad = "nope";
io.println(incdonor.make(x: 1));
io.println(d.make(label: "b", x: 2));
io.println(make(3, label: "c"));
io.println(d.make(flag: true));
io.println(d.make(x: iv));
io.println(incdonor.Box(size: 2).show());
io.println(d.Box(tag: "k", size: 4).show());
io.println(Box(label: "abc").show());
io.println(Pair<int>(right: 2, left: 1).show());
io.println(total(label: "n"));
io.println(d.total("m", 1, 2, 3));
io.println(first(fallback: 7, items: []));
try { io.println(make(x: bad)); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
any join = incdonor.make;
try { io.println(join(z: 1)); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"incdonor.gb": importedNamedCallDonor}, source)
	want := strings.Join([]string{
		"a1", "b2", "c3", "flag true", "a9",
		"Box(2, t)", "Box(4, k)", "Box(3, abc)", "Pair(1, 2)",
		"n=0", "m=6", "7",
		"RuntimeError: no matching overload for make",
		"RuntimeError: no matching overload for make",
	}, "\n") + "\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
