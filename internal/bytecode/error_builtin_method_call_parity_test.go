package bytecode_test

import (
	"strings"
	"testing"
)

const errorBuiltinMethodHarness = `
func show(string name, any f) {
    try { io.println("${name}: ${f()}"); } catch (Error e) { io.println("${name}: ERR ${e.getMessage()}"); }
}
func probe(string label, any e) {
    show("${label} plain", func(): any { return e.getMessage(); });
    show("${label} list spread", func(): any { return e.getClass(...[]); });
    show("${label} dict spread", func(): any { return e.getMessage(...{"value": 1}); });
    show("${label} empty dict spread", func(): any { return e.hasStackTrace(...{}); });
    show("${label} dict spread trace", func(): any { return e.stackTrace(...{"value": 1}); });
    show("${label} dict spread frames", func(): any { return e.frames(...{"value": 1}); });
    show("${label} named", func(): any { return e.getClass(value: 1); });
    show("${label} spread and named", func(): any { return e.getMessage(...[], value: 1); });
    show("${label} method value", func(): any { let f = e.getMessage; return f(); });
    show("${label} method value spread", func(): any { let f = e.getClass; return f(...[]); });
    show("${label} method value dict spread", func(): any { let f = e.getMessage; return f(...{"value": 1}); });
    show("${label} method value named", func(): any { let f = e.getMessage; return f(value: 1); });
    show("${label} defer", func(): any { func g(): void { defer io.println(e.getMessage()); defer e.getMessage(); } g(); return "ok"; });
    show("${label} defer dict spread", func(): any { func g(): void { defer e.getMessage(...{"value": 1}); } g(); return "ok"; });
    show("${label} defer named", func(): any { func g(): void { defer e.getMessage(value: 1); } g(); return "ok"; });
}
`

const errorBuiltinMethodModule = `module errsub;

export class RemoteErr extends ValueError {}

export class Loud extends Error {
    func getMessage(string suffix = "!"): string { return "loud" + suffix; }
}

export func remoteSpread(any e): string { return e.getMessage(...{"value": 1}); }
export func remoteNamed(any e): string { return e.getClass(value: 1); }
export func remoteValue(any e): string { let f = e.getMessage; return f(); }
`

func errorBuiltinMethodWant(labels []string, classes []string) string {
	var b strings.Builder
	for i, label := range labels {
		b.WriteString(label + " plain: x\n")
		b.WriteString(label + " list spread: " + classes[i] + "\n")
		b.WriteString(label + " dict spread: ERR spread argument must be a list\n")
		b.WriteString(label + " empty dict spread: ERR spread argument must be a list\n")
		b.WriteString(label + " dict spread trace: ERR spread argument must be a list\n")
		b.WriteString(label + " dict spread frames: ERR spread argument must be a list\n")
		b.WriteString(label + " named: ERR named arguments are only supported for Geblang functions and methods\n")
		b.WriteString(label + " spread and named: ERR named arguments are only supported for Geblang functions and methods\n")
		b.WriteString(label + " method value: x\n")
		b.WriteString(label + " method value spread: " + classes[i] + "\n")
		b.WriteString(label + " method value dict spread: ERR spread argument must be a list\n")
		b.WriteString(label + " method value named: ERR named arguments are only supported for Geblang functions and methods\n")
		b.WriteString("x\n" + label + " defer: ok\n")
		b.WriteString(label + " defer dict spread: ERR spread argument must be a list\n")
		b.WriteString(label + " defer named: ERR named arguments are only supported for Geblang functions and methods\n")
	}
	return b.String()
}

func TestErrorSubclassBuiltinMethodCallsParity(t *testing.T) {
	source := `import io;
class Err2 extends Error {}
class Val2 extends ValueError {}
class Deep extends Err2 {}
` + errorBuiltinMethodHarness + `
probe("Error", Error("x"));
probe("Err2", Err2("x"));
probe("Val2", Val2("x"));
probe("Deep", Deep("x"));
`
	ev, vm := parityOutputs(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := errorBuiltinMethodWant([]string{"Error", "Err2", "Val2", "Deep"}, []string{"Error", "Err2", "Val2", "Deep"})
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestCrossModuleErrorSubclassBuiltinMethodCallsParity(t *testing.T) {
	source := `import io;
import errsub;
class LocalFromRemote extends errsub.RemoteErr {}
class LoudChild extends errsub.Loud {}
` + errorBuiltinMethodHarness + `
probe("Remote", errsub.RemoteErr("x"));
probe("LocalFromRemote", LocalFromRemote("x"));
show("remote spread", func(): any { return errsub.remoteSpread(LocalFromRemote("x")); });
show("remote named", func(): any { return errsub.remoteNamed(LocalFromRemote("x")); });
show("remote value", func(): any { return errsub.remoteValue(LocalFromRemote("x")); });
show("override plain", func(): any { return LoudChild("x").getMessage(); });
show("override value", func(): any { let f = LoudChild("x").getMessage; return f(); });
show("override inherited class", func(): any { return LoudChild("x").getClass(...{"value": 1}); });
show("override remote value", func(): any { return errsub.remoteValue(LoudChild("x")); });
`
	ev, vm := parityModuleOutputs(t, map[string]string{"errsub.gb": errorBuiltinMethodModule}, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := errorBuiltinMethodWant([]string{"Remote", "LocalFromRemote"}, []string{"RemoteErr", "LocalFromRemote"}) +
		"remote spread: ERR spread argument must be a list\n" +
		"remote named: ERR named arguments are only supported for Geblang functions and methods\n" +
		"remote value: x\n" +
		"override plain: loud!\n" +
		"override value: loud!\n" +
		"override inherited class: ERR spread argument must be a list\n" +
		"override remote value: loud!\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
