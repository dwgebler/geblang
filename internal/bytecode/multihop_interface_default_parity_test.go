package bytecode_test

import "testing"

var multihopDefaultModules = map[string]string{
	"mhiface.gb": `module mhiface;
export interface Doer {
    func typed(int v): string { return "typed ${v}"; }
    func named(int a, int b = 2): string { return "named ${a} ${b}"; }
}
`,
	"mhmid.gb": `module mhmid;
import mhiface;
export class MidDoer implements mhiface.Doer {}
`,
	"mhsub.gb": `module mhsub;
import mhiface;
export interface SubDoer extends mhiface.Doer {}
export class Remote implements SubDoer {}
export class RemoteChild extends Remote {}
`,
}

const multihopDefaultSource = `import io;
import reflect;
import mhiface;
import mhmid;
import mhsub;
interface Greets {
    func greet(): string { return "default"; }
}
class Here implements mhiface.Doer {}
class ViaSub implements mhsub.SubDoer {}
class Child extends mhmid.MidDoer {}
class GrandChild extends Child {}
class FromRemote extends mhsub.RemoteChild {}
func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}
io.println([Child().typed(1), GrandChild().typed(2), FromRemote().typed(3)]);
io.println([attempt(func(): any { return Child().typed("x"); }), attempt(func(): any { return FromRemote().typed("x"); })]);
io.println([Here().named(b: 5, a: 1), Child().named(a: 1), FromRemote().named(b: 9, a: 8)]);
io.println([reflect.method(Child(), "typed") != null, reflect.method(Here(), "named") != null, reflect.method(FromRemote(), "typed") != null]);
let r = reflect.method(Child(), "typed");
io.println(r(4));
io.println([1, 2].map(Child().typed));
`

func TestParityInterfaceDefaultsAcrossMultiHopModules(t *testing.T) {
	dir := writeParityModules(t, multihopDefaultModules)
	ev, vm := parityOutputsModulesDir(t, dir, multihopDefaultSource)
	want := "[\"typed 1\", \"typed 2\", \"typed 3\"]\n" +
		"[\"MidDoer.typed expects int for parameter 'v', got string\", \"Remote.typed expects int for parameter 'v', got string\"]\n" +
		"[\"named 1 5\", \"named 1 2\", \"named 8 9\"]\n" +
		"[true, true, true]\n" +
		"typed 4\n" +
		"[\"typed 1\", \"typed 2\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

const defaultMethodValueSource = `import io;
import mhiface;
import mhmid;
import mhsub;
interface Named {
    func hi(string who): string { return "hi " + who; }
}
interface Titled extends Named {}
class P implements Titled {}
class Q extends P {}
class Here implements mhiface.Doer {}
class ViaSub implements mhsub.SubDoer {}
class Child extends mhmid.MidDoer {}
class FromRemote extends mhsub.RemoteChild {}
func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}
for (any m in [P().hi, Q().hi]) {
    io.println([m("x"), attempt(func(): any { return m(3); })]);
}
for (any m in [Here().typed, ViaSub().typed, Child().typed, mhsub.Remote().typed, FromRemote().typed]) {
    io.println([m(1), attempt(func(): any { return m("bad"); })]);
}
let n = Child().named;
io.println(n(b: 7, a: 1));
`

func TestParityMethodValuesOfInheritedInterfaceDefaults(t *testing.T) {
	dir := writeParityModules(t, multihopDefaultModules)
	ev, vm := parityOutputsModulesDir(t, dir, defaultMethodValueSource)
	want := "[\"hi x\", \"P.hi expects string for parameter 'who', got int\"]\n" +
		"[\"hi x\", \"P.hi expects string for parameter 'who', got int\"]\n" +
		"[\"typed 1\", \"Here.typed expects int for parameter 'v', got string\"]\n" +
		"[\"typed 1\", \"ViaSub.typed expects int for parameter 'v', got string\"]\n" +
		"[\"typed 1\", \"MidDoer.typed expects int for parameter 'v', got string\"]\n" +
		"[\"typed 1\", \"Remote.typed expects int for parameter 'v', got string\"]\n" +
		"[\"typed 1\", \"Remote.typed expects int for parameter 'v', got string\"]\n" +
		"named 1 7\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityLocalInterfaceDefaultBeatsImportedParentMethod(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"mhbase.gb": `module mhbase;
export class Base {
    func greet(): string { return "base"; }
}
`})
	source := `import io;
import mhbase;
interface Greets {
    func greet(): string { return "default"; }
}
class C extends mhbase.Base implements Greets {}
let g = C().greet;
io.println([C().greet(), g()]);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "[\"default\", \"default\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
