package bytecode_test

import (
	"strings"
	"testing"
)

const importedStaticCallDonor = `module iscdonor;
export class Counter {
    static func label(string name): string { return "label ${name}"; }
    static func add(int a, int b): int { return a + b; }
    static func add(string a): string { return "add ${a}"; }
}
export class SubCounter extends Counter {}
`

func TestImportedStaticCallsRunOnBothBackends(t *testing.T) {
	source := `import io;
import iscdonor;
import iscdonor as d;
from iscdonor import Counter, SubCounter;
class LocalCounter extends Counter {}
any bad = 1;
io.println(Counter.label("a"));
io.println(iscdonor.Counter.label(name: "b"));
io.println(d.Counter.add(1, 2));
io.println(d.SubCounter.add(a: "x"));
io.println(SubCounter.add(b: 3, a: 4));
io.println(LocalCounter.label("l"));
try { Counter.label(bad); } catch (TypeError e) { io.println(e.message); }
try { d.SubCounter.label(name: bad); } catch (TypeError e) { io.println(e.message); }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"iscdonor.gb": importedStaticCallDonor}, source)
	want := strings.Join([]string{
		"label a", "label b", "3", "add x", "7", "label l",
		"Counter.label expects string for parameter 'name', got int",
		"Counter.label expects string for parameter 'name', got int",
	}, "\n") + "\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
