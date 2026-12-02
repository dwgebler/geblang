package bytecode_test

import (
	"strings"
	"testing"
)

func TestModuleImportedTwiceLabelsErrorsByCallNameOnBothBackends(t *testing.T) {
	donor := `module maldonor;
export func make(int x, string label = "a"): string { return "${label}${x}"; }
export func make(bool flag): string { return "flag ${flag}"; }
`
	relay := `module malrelay;
import maldonor as q;
export func relay(any v): string { return q.make(v); }
`
	source := `import io;
import malrelay;
import maldonor;
import maldonor as d;
any bad = 1.5;
func show(func f) {
    try { f(); } catch (Error e) { io.println(e.message); }
}
show(func() { d.make(bad); });
show(func() { d.make(flag: bad); });
show(func() { maldonor.make(bad); });
show(func() { malrelay.relay(bad); });
io.println(d.make(2));
`
	ev, vm := parityModuleOutputs(t, map[string]string{"maldonor.gb": donor, "malrelay.gb": relay}, source)
	want := strings.Join([]string{
		"no matching overload for d.make",
		"no matching overload for d.make",
		"no matching overload for maldonor.make",
		"no matching overload for q.make",
		"a2",
	}, "\n") + "\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
