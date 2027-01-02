package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const inheritedFieldHelpers = `import io;
import json;
import clone;

func show(any v): string { return v instanceof string ? "${v}" : json.stringify(v); }
func t(string label, callable f) {
    try { io.println("${label}: ${show(f())}"); } catch (Error e) { io.println("${label}: ${e.message}"); }
}
func kind(any o, any v): any { o.kind = v; return o; }
func id(any o, any v): any { o.id = v; return o; }
func note(any v): any { io.println("note ${v}"); return v; }
`

func TestParityInheritedFieldRules(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"interface keeps the inherited value", `
interface Kinded { string kind; }
interface More extends Kinded { string more; }
class P { string kind = "P"; }
class Q extends P implements Kinded {}
class R extends Q implements More {}
class Own extends Q { string kind = "own"; }
class Bare { string kind; }
class BareQ extends Bare implements Kinded {}
class None {}
class NoneQ extends None implements Kinded {}
class NoneR extends NoneQ implements Kinded {}
class Made { @note any kind = note("made"); }
class MadeQ extends Made implements Kinded {}
t("Q", () => Q());
t("Q write", () => kind(Q(), "w"));
t("Q bad", () => kind(Q(), 5));
t("R", () => R());
t("Own", () => Own());
t("BareQ", () => BareQ());
t("NoneR", () => NoneR());
t("MadeQ", () => kind(MadeQ(), "w"));
t("parseAs", () => [json.parseAs("{}", Q), json.parseAs("{\"kind\":\"z\"}", Q)]);
t("required", () => json.parseAs("{}", BareQ));
`, `Q: {"kind":"P"}
Q write: {"kind":"w"}
Q bad: cannot assign int to string field Q.kind
R: {"kind":"P","more":null}
Own: {"kind":"own"}
BareQ: {"kind":null}
NoneR: {"kind":null}
note made
note made
note w
MadeQ: {"kind":"w"}
parseAs: [{"kind":"P"},{"kind":"z"}]
required: BareQ.kind is required
`},
		{"interface type differs from the inherited type", `
func none(): any { return null; }
interface Text { string kind; }
interface Loose { any kind; }
interface Keyed<T> { T key; }
class AnyInt { any kind = 5; }
class AnyIntQ extends AnyInt implements Text {}
class AnyText { any kind = "ok"; }
class AnyTextQ extends AnyText implements Text {}
class P { string kind = "P"; }
class LooseQ extends P implements Loose {}
class Maybe { ?string kind = null; }
class MaybeQ extends Maybe implements Text {}
class Computed { ?string kind = none(); }
class ComputedQ extends Computed implements Text {}
class Box<T> { ?T key = null; }
class BoxQ<T> extends Box<T> implements Keyed<T> {}
class Key { string key = "k"; }
class KeyQ<T> extends Key implements Keyed<T> {}
t("AnyIntQ", () => AnyIntQ());
t("AnyTextQ", () => AnyTextQ());
t("AnyTextQ bad", () => kind(AnyTextQ(), 5));
t("LooseQ", () => LooseQ());
t("LooseQ int", () => kind(LooseQ(), 5));
t("MaybeQ", () => MaybeQ());
t("MaybeQ null", () => kind(MaybeQ(), null));
t("ComputedQ", () => ComputedQ());
t("BoxQ", () => BoxQ<int>());
t("KeyQ", () => KeyQ<string>());
`, `AnyIntQ: cannot assign int to string field AnyIntQ.kind
AnyTextQ: {"kind":"ok"}
AnyTextQ bad: cannot assign int to string field AnyTextQ.kind
LooseQ: {"kind":"P"}
LooseQ int: {"kind":5}
MaybeQ: {"kind":null}
MaybeQ null: cannot assign null to string field MaybeQ.kind
ComputedQ: cannot assign null to string field ComputedQ.kind
BoxQ: {"key":null}
KeyQ: {"key":"k"}
`},
		{"set-once fields lock without a constructor", `
class S { @immutable any id; any x = 1; }
class S1 extends S {}
class S2 extends S1 {}
class Sets extends S { func Sets(any v) { this.id = v; } }
class SetsAgain extends Sets { func SetsAgain() { parent("first"); this.id = "second"; } }
class Explicit extends S { func Explicit() { parent(); this.id = "set"; } }
class Arg { @immutable any id; func Arg(any id) { this.id = id; } }
class ArgSub extends Arg {}
class Gen<T> { @immutable any id; ?T v = null; }
class GenSub<T> extends Gen<T> {}
class Fault extends Error { @immutable any id; }
class FaultSub extends Fault {}
@immutable class Fixed { any id; }
class FixedSub extends Fixed {}
t("S", () => id(S(), 1));
t("S1", () => id(S1(), 1));
t("S2", () => id(S2(), 1));
t("S1 other", () => { let s = S1(); s.x = 2; return s; });
t("Sets", () => Sets(2));
t("Sets write", () => id(Sets(2), 1));
t("SetsAgain", () => SetsAgain());
t("SetsAgain write", () => id(SetsAgain(), 1));
t("Explicit", () => Explicit());
t("Explicit write", () => id(Explicit(), 1));
t("ArgSub", () => id(ArgSub(), 1));
t("GenSub", () => id(GenSub<int>(), 1));
t("FaultSub", () => id(FaultSub("m"), 1));
t("FixedSub", () => id(FixedSub(), 1));
`, `S: cannot modify immutable field id of S
S1: cannot modify immutable field id of S1
S2: cannot modify immutable field id of S2
S1 other: {"id":null,"x":2}
Sets: {"id":2,"x":1}
Sets write: cannot modify immutable field id of Sets
SetsAgain: {"id":"second","x":1}
SetsAgain write: cannot modify immutable field id of SetsAgain
Explicit: {"id":"set","x":1}
Explicit write: cannot modify immutable field id of Explicit
ArgSub: cannot modify immutable field id of ArgSub
GenSub: cannot modify immutable field id of GenSub
FaultSub: cannot modify immutable field id of FaultSub
FixedSub: cannot modify frozen instance of FixedSub
`},
		{"the nearest declaration decides set-once", `
class S { @immutable any id; }
class Free extends S { any id = "free"; }
class FreeSub extends Free {}
class Ctor { @immutable any id; func Ctor() { this.id = "ctor"; } }
class CtorFree extends Ctor { any id = 0; func CtorFree() { this.id = 15; } }
class CtorFreeSub extends CtorFree { func CtorFreeSub() { this.id = 16; } }
class CtorPlain extends Ctor { any id = 0; }
class CtorAgain extends Ctor { @immutable any id; func CtorAgain() { this.id = "again"; } }
class CtorKept extends Ctor { func CtorKept() { this.id = 1; } }
class Locked extends Free { @immutable any id; func Locked() { this.id = 13; } }
interface HasId { any id; }
class ViaInterface extends S implements HasId {}
t("Free", () => id(Free(), 1));
t("FreeSub", () => id(FreeSub(), 1));
t("CtorFree", () => id(CtorFree(), 1));
t("CtorFreeSub", () => CtorFreeSub());
t("CtorPlain", () => [CtorPlain(), id(CtorPlain(), 1)]);
t("CtorAgain", () => CtorAgain());
t("CtorAgain write", () => id(CtorAgain(), 1));
t("CtorKept", () => CtorKept());
t("Locked", () => Locked());
t("Locked write", () => id(Locked(), 1));
t("ViaInterface", () => id(ViaInterface(), 1));
`, `Free: {"id":1}
FreeSub: {"id":1}
CtorFree: {"id":1}
CtorFreeSub: {"id":16}
CtorPlain: [{"id":"ctor"},{"id":1}]
CtorAgain: {"id":"again"}
CtorAgain write: cannot modify immutable field id of CtorAgain
CtorKept: cannot modify immutable field id of CtorKept
Locked: {"id":13}
Locked write: cannot modify immutable field id of Locked
ViaInterface: cannot modify immutable field id of ViaInterface
`},
		{"copies and parsed instances stay locked", `
class S { @immutable any id; any x = 1; }
class S1 extends S {}
class Hook extends S { func __clone(): void { this.id = "hooked"; } }
t("parseAs", () => json.parseAs("{\"id\": 7}", S1));
t("parseAs write", () => id(json.parseAs("{\"id\": 7}", S1), 1));
t("clone", () => id(clone.deep(S1()), 1));
t("hook", () => clone.deep(Hook()));
t("hook write", () => id(clone.deep(Hook()), 1));
`, `parseAs: {"id":7,"x":1}
parseAs write: cannot modify immutable field id of S1
clone: cannot modify immutable field id of S1
hook: {"id":"hooked","x":1}
hook write: cannot modify immutable field id of Hook
`},
		{"automatic parent constructors build the same object", `
list<any> built = [];
class A { any id = 0; func A() { this.id = 1; built.push(this); } }
class B extends A { func B() {} }
class C extends B { any extra = 1; func C() {} }
class D extends B { string id = "d"; func D() {} }
t("C", () => { C(); return "${typeof(built[0])} ${built[0].extra}"; });
t("D", () => D());
`, `C: C 1
D: cannot assign int to string field D.id
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			source := inheritedFieldHelpers + tc.source

			// Act
			evaluated, compiled := parityOutputsStdlib(t, source)

			// Assert
			if evaluated != tc.want {
				t.Fatalf("evaluator output:\n%s\nwant:\n%s", evaluated, tc.want)
			}
			if compiled != tc.want {
				t.Fatalf("vm output:\n%s\nwant:\n%s", compiled, tc.want)
			}
		})
	}
}

const inheritedFieldBaseModule = `module inhfield_base;
import io;

func note(any v): any { io.println("note ${v}"); return v; }

export interface Kinded { string kind; }
export interface Wider extends Kinded { int other; }
export class Base { string kind = "base"; }
export class Near extends Base implements Kinded {}
export class Noted { @note any kind = note("made"); }
export class Once { @immutable any id; any x = 1; }
export class OnceSub extends Once {}
export class Ctor { @immutable any id; func Ctor() { this.id = "ctor"; } }
export class Wrapped { @immutable any id; @pass func Wrapped() { this.id = "wrapped"; } }
func pass(callable f): callable { return f; }
`

func TestParityInheritedFieldRulesAcrossModules(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "inhfield_base.gb"), []byte(inheritedFieldBaseModule), 0o644); err != nil {
		t.Fatal(err)
	}
	source := inheritedFieldHelpers + `
import inhfield_base as base;
interface Local { string kind; }
class P { string kind = "P"; }
class LocalForeign extends P implements base.Kinded {}
class ForeignLocal extends base.Base implements Local {}
class ForeignForeign extends base.Base implements base.Wider {}
class NearSub extends base.Near implements Local {}
class NotedQ extends base.Noted implements base.Kinded {}
class Maybe { ?string kind = null; }
class MaybeQ extends Maybe implements base.Kinded {}
class Sub extends base.OnceSub {}
class SubSets extends base.OnceSub { func SubSets() { this.id = "set"; } }
class SubExplicit extends base.Once { func SubExplicit() { parent(); this.id = "set"; } }
class Free extends base.Ctor { any id = 0; func Free() { this.id = 15; } }
class FreeSub extends Free {}
class Plain extends base.Ctor {}
class Kept extends base.Ctor { func Kept() { this.id = 1; } }
class WrappedFree extends base.Wrapped { any id = 0; func WrappedFree() { this.id = 3; } }
class WrappedSub extends base.Wrapped {}
t("LocalForeign", () => LocalForeign());
t("LocalForeign bad", () => kind(LocalForeign(), 5));
t("ForeignLocal", () => ForeignLocal());
t("ForeignForeign", () => ForeignForeign());
t("Near", () => base.Near());
t("NearSub", () => NearSub());
t("NotedQ", () => kind(NotedQ(), "w"));
t("MaybeQ", () => MaybeQ());
t("parseAs", () => json.parseAs("{}", LocalForeign));
t("OnceSub", () => id(base.OnceSub(), 1));
t("Sub", () => id(Sub(), 1));
t("SubSets", () => SubSets());
t("SubSets write", () => id(SubSets(), 1));
t("SubExplicit", () => SubExplicit());
t("SubExplicit write", () => id(SubExplicit(), 1));
t("Free", () => id(Free(), 1));
t("FreeSub", () => id(FreeSub(), 1));
t("Plain", () => id(Plain(), 1));
t("Kept", () => Kept());
t("WrappedFree", () => id(WrappedFree(), 4));
t("WrappedSub", () => id(WrappedSub(), 4));
`
	want := `LocalForeign: {"kind":"P"}
LocalForeign bad: cannot assign int to string field LocalForeign.kind
ForeignLocal: {"kind":"base"}
ForeignForeign: {"kind":"base","other":null}
Near: {"kind":"base"}
NearSub: {"kind":"base"}
note made
note made
note w
NotedQ: {"kind":"w"}
MaybeQ: {"kind":null}
parseAs: {"kind":"P"}
OnceSub: cannot modify immutable field id of OnceSub
Sub: cannot modify immutable field id of Sub
SubSets: {"id":"set","x":1}
SubSets write: cannot modify immutable field id of SubSets
SubExplicit: {"id":"set","x":1}
SubExplicit write: cannot modify immutable field id of SubExplicit
Free: {"id":1}
FreeSub: {"id":1}
Plain: cannot modify immutable field id of Plain
Kept: cannot modify immutable field id of Kept
WrappedFree: {"id":4}
WrappedSub: cannot modify immutable field id of WrappedSub
`

	// Act
	evaluated, compiled := parityOutputsModulesDir(t, dir, source)

	// Assert
	if evaluated != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", evaluated, want)
	}
	if compiled != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", compiled, want)
	}
}
