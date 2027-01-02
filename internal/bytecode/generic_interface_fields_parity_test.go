package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const interfaceFieldHelpers = `import io;
import json;
import clone;
import reflect;

func put(any o, any v): string { o.key = v; return "ok"; }
func t(string label, callable f) {
    try { io.println("${label}: ${f()}"); } catch (Error e) { io.println("${label}: ${e.message}"); }
}
func each(string label, callable make, list<any> values) {
    for (v in values) { t("${label} ${typeof(v)}", () => put(make(), v)); }
}
func shape(any c): any {
    for (f in reflect.fields(c)) { io.println("${c} ${f["name"]}: ${f["type"]} ${f["nullable"]} ${f["class"]}"); }
    return "";
}
interface Keyed<T> { T key; }
`

func TestParityGenericInterfaceFields(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"the argument is the field's type", `
class X implements Keyed<string> { func X() { this.key = "a"; } }
class XS extends X {}
class Again extends X { ?int key = null; }
class V1<V> implements Keyed<V> {}
class VS extends V1<string> {}
class Same<T> implements Keyed<list<T>> {}
class Fixed<T> implements Keyed<string> {}
each("X", () => X(), ["b", 1, null]);
each("XS", () => XS(), ["b", 1]);
each("Again", () => Again(), [1]);
each("V1", () => V1<string>(), ["b", 1]);
each("VS", () => VS(), ["b", 1]);
each("Same", () => Same<int>(), [[1], ["a"]]);
each("Fixed", () => Fixed<int>(), ["b", 1]);
t("literal", () => { let v = V1<float>(); v.key = 1; return typeof(v.key); });
shape(X);
shape(V1);
`, `X string: ok
X int: cannot assign int to string field X.key
X null: cannot assign null to string field X.key
XS string: ok
XS int: cannot assign int to string field XS.key
Again int: cannot assign string to ?int field Again.key
V1 string: ok
V1 int: cannot assign int to V (string) field V1.key
VS string: ok
VS int: cannot assign int to V (string) field VS.key
Same list: ok
Same list: cannot assign list to list<T> (list<int>) field Same.key (element at index 0 is string)
Fixed string: ok
Fixed int: cannot assign int to string field Fixed.key
literal: float
<class X> key: string false null
<class V1> key: V false null
`},
		{"parameters in another order", `
interface Pair<K, V> { K first; V second; }
interface Swapped<P, Q> extends Pair<Q, P> {}
class Y<K, V> implements Pair<V, K> {}
class Z implements Swapped<int, string> {}
class Half<T> implements Pair<int, T> {}
func fill(any o, any a, any b): string { o.first = a; o.second = b; return "ok"; }
t("Y", () => fill(Y<int, string>(), "a", 1));
t("Y first", () => fill(Y<int, string>(), 1, 1));
t("Y second", () => fill(Y<int, string>(), "a", "b"));
t("Z", () => fill(Z(), "a", 1));
t("Z first", () => fill(Z(), 1, 1));
t("Half", () => fill(Half<string>(), 1, "b"));
t("Half second", () => fill(Half<string>(), 1, 1));
shape(Z);
`, `Y: ok
Y first: cannot assign int to V (string) field Y.first
Y second: cannot assign string to K (int) field Y.second
Z: ok
Z first: cannot assign int to string field Z.first
Half: ok
Half second: cannot assign int to T (string) field Half.second
<class Z> first: string false null
<class Z> second: int false null
`},
		{"collections, nullables and unions", `
interface Many<T> { list<T> items; dict<string, T> named; ?T maybe; T | int either; T[] array; }
class M implements Many<string> {}
class MV<W> implements Many<W> {}
interface Opt<A> extends Keyed<?A> {}
interface Arr<A> extends Keyed<A[]> {}
class O1 implements Opt<?int> {}
class O2 implements Opt<int | string> {}
class A1 implements Arr<?int> {}
for (make in [() => M(), () => MV<string>()]) {
    t("items", () => { let m = make(); m.items = ["a"]; return m.items; });
    t("items bad", () => { let m = make(); m.items = ([1] as any); return 0; });
    t("named", () => { let m = make(); m.named = ({"a": 1} as any); return 0; });
    t("maybe", () => { let m = make(); m.maybe = null; return m.maybe; });
    t("maybe bad", () => { let m = make(); m.maybe = (1 as any); return 0; });
    t("either", () => { let m = make(); m.either = 1; m.either = "a"; return m.either; });
    t("either bad", () => { let m = make(); m.either = (1.5 as any); return 0; });
    t("array bad", () => { let m = make(); m.array = ([1] as any); return 0; });
}
each("O1", () => O1(), [1, null, "a"]);
each("O2", () => O2(), [1, null, "a", 1.5]);
each("A1", () => A1(), [[1, null], ["a"], null]);
shape(M);
`, `items: ["a"]
items bad: cannot assign list to list<string> field M.items (element at index 0 is int)
named: cannot assign dict to dict<string, string> field M.named (value for key a is int)
maybe: null
maybe bad: cannot assign int to ?string field M.maybe
either: a
either bad: cannot assign decimal to string | int field M.either
array bad: cannot assign list to string[] field M.array (element at index 0 is int)
items: ["a"]
items bad: cannot assign list to list<W> (list<string>) field MV.items (element at index 0 is int)
named: cannot assign dict to dict<string, W> (dict<string, string>) field MV.named (value for key a is int)
maybe: null
maybe bad: cannot assign int to ?W (?string) field MV.maybe
either: a
either bad: cannot assign decimal to W | int (string | int) field MV.either
array bad: cannot assign list to W[] (list<string>) field MV.array (element at index 0 is int)
O1 int: ok
O1 null: ok
O1 string: cannot assign string to ?int field O1.key
O2 int: ok
O2 null: ok
O2 string: ok
O2 decimal: cannot assign decimal to ?int | ?string field O2.key
A1 list: ok
A1 list: cannot assign list to list<?int> field A1.key (element at index 0 is string)
A1 null: cannot assign null to list<?int> field A1.key
<class M> array: string[] false null
<class M> either: string | int false null
<class M> items: list<string> false null
<class M> maybe: ?string true null
<class M> named: dict<string, string> false null
`},
		{"callable signatures", `
interface Fn<T> { callable(T): T key; }
class F1 implements Fn<int> {}
class FV<V> implements Fn<V> {}
func text(string x): string { return x; }
for (make in [() => F1(), () => FV<int>()]) {
    t("fits", () => { let f = make(); f.key = func(int x): int { return x + 1; }; return (f.key)(2); });
}
t("refused", () => put(F1(), text));
shape(F1);
`, `fits: 3
fits: 3
refused: cannot assign func(string): string to func(int): int field F1.key
<class F1> key: func(int): int false null
`},
		{"a default sees the nested argument", `
interface Show<T> { func show(T x): string { return "${x}"; } }
interface ShowMaybe<A> extends Show<?A> {}
class S implements ShowMaybe<?int> {}
t("null", () => S().show(null));
t("int", () => S().show(1));
t("string", () => S().show("a" as any));
`, `null: null
int: 1
string: S.show expects ?int for parameter 'x', got string
`},
		{"through other interfaces and aliases", `
type Num = int;
type Text = Keyed<string>;
interface L1<A> extends Keyed<list<A>> {}
interface L2<B> extends L1<dict<string, B>> {}
interface LN extends L1<Num> {}
class C2 implements L2<int> {}
class CN implements LN {}
class CT implements Text {}
each("C2", () => C2(), [[{"a": 1}], [{"a": "b"}]]);
each("CN", () => CN(), [[1], ["a"]]);
each("CT", () => CT(), ["a", 1]);
each("clone", () => clone.deep(C2()), [[{"a": 1}], ["a"]]);
shape(CN);
`, `C2 list: ok
C2 list: cannot assign list to list<dict<string, int>> field C2.key (element at index 0 is dict)
CN list: ok
CN list: cannot assign list to list<int> field CN.key (element at index 0 is string)
CT string: ok
CT int: cannot assign int to string field CT.key
clone list: ok
clone list: cannot assign list to list<dict<string, int>> field C2.key (element at index 0 is string)
<class CN> key: list<int> false null
`},
		{"without type arguments nothing changes", `
class Raw implements Keyed {}
class RawT<T> implements Keyed {}
each("Raw", () => Raw(), ["a", null]);
each("RawT", () => RawT<int>(), ["a", 1]);
shape(Raw);
`, `Raw string: cannot assign string to T field Raw.key
Raw null: cannot assign null to T field Raw.key
RawT string: cannot assign string to T (int) field RawT.key
RawT int: ok
<class Raw> key: T false null
`},
		{"the parent class has the field", `
class P { string key = "k"; }
class Q extends P implements Keyed<string> {}
class Bad extends P implements Keyed<int> {}
t("Q", () => json.stringify(Q()));
each("Q", () => Q(), ["a", 1]);
t("Bad", () => Bad());
t("parseAs", () => json.stringify(json.parseAs("{\"key\":\"z\"}", Q)));
t("parseAs bad", () => json.parseAs("{\"key\":4}", Q));
`, `Q: {"key":"k"}
Q string: ok
Q int: cannot assign int to string field Q.key
Bad: cannot assign string to int field Bad.key
parseAs: {"key":"z"}
parseAs bad: cannot assign int to string field Q.key
`},
		{"interfaces that agree once bound", `
interface Text { string key; }
interface Ints extends Keyed<int> {}
class A implements Keyed<string>, Text {}
class B implements Ints, Keyed<int> {}
class Own implements Keyed<int>, Text { string key = "own"; }
each("A", () => A(), ["a", 1]);
each("B", () => B(), ["a", 1]);
t("Own", () => Own().key);
`, `A string: ok
A int: cannot assign int to string field A.key
B string: cannot assign string to int field B.key
B int: ok
Own: own
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			source := interfaceFieldHelpers + tc.source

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

func writeInterfaceFieldModules(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range map[string]string{"gif_base.gb": interfaceFieldBaseModule, "gif_mid.gb": interfaceFieldMiddleModule} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const interfaceFieldBaseModule = `module gif_base;

export class Zed { int n = 1; }
export interface Shown {}
export class Impl implements Shown { int n = 2; }
export type Names = list<string>;
export interface Keyed<T> { T key; }
export interface Deep<A> extends Keyed<list<A>> {}
export interface ZedKeyed extends Keyed<Zed> {}
export type TextKeyed = Keyed<string>;
export class Holder<V> implements Keyed<V> {}
export class ZedHolder implements ZedKeyed {}
`

const interfaceFieldMiddleModule = `module gif_mid;
import gif_base as b;
from gif_base import Zed as Z, Shown, Keyed as From;

export interface Listed extends From<list<Z>> {}
export interface Showing extends From<Shown> {}
export interface Opt<A> extends b.Keyed<?A> {}
`

func TestParityGenericInterfaceFieldsAcrossModules(t *testing.T) {
	// Arrange
	dir := writeInterfaceFieldModules(t)
	source := interfaceFieldHelpers + `
import gif_base as base;
import gif_mid as mid;
from gif_base import Names, Zed as Z2;
class Zed { int z = 1; }
interface Local<A> extends base.Keyed<A> {}
class Own implements base.Keyed<Zed> {}
class Theirs implements base.Keyed<base.Zed> {}
class Renamed implements base.Keyed<Z2> {}
class Through implements Local<Zed> {}
class ThroughV<V> implements Local<list<V>> {}
class Deep implements base.Deep<Zed> {}
class Given implements base.ZedKeyed {}
class Listed implements mid.Listed {}
class Showing implements mid.Showing {}
class Opt<V> implements mid.Opt<V> {}
class Aliased implements base.TextKeyed {}
class NamesKeyed implements base.Keyed<Names> {}
class Sub extends base.ZedHolder {}
class SubV extends base.Holder<Zed> {}
class Both implements Keyed<string>, base.TextKeyed {}
each("Own", () => Own(), [Zed(), base.Zed(), 1]);
each("Theirs", () => Theirs(), [base.Zed(), Zed(), 1]);
each("Renamed", () => Renamed(), [base.Zed(), Zed(), 1]);
each("Through", () => Through(), [Zed(), base.Zed()]);
each("ThroughV", () => ThroughV<int>(), [[1], ["a"]]);
each("Deep", () => Deep(), [[Zed()], [base.Zed()]]);
each("Given", () => Given(), [base.Zed(), Zed(), 1]);
each("Listed", () => Listed(), [[base.Zed()], [Zed()]]);
each("Showing", () => Showing(), [base.Impl(), Zed(), 1]);
each("Opt", () => Opt<Zed>(), [Zed(), null, base.Zed(), 1]);
each("Aliased", () => Aliased(), ["a", 1]);
each("NamesKeyed", () => NamesKeyed(), [["a"], [1]]);
each("Sub", () => Sub(), [base.Zed(), Zed()]);
each("SubV", () => SubV(), [Zed(), base.Zed()]);
each("Both", () => Both(), ["a", 1]);
t("parseAs", () => { let g = json.parseAs("{\"key\":{\"n\":4}}", Given); return "${typeof(g.key)} ${g.key.n}"; });
t("parseAs own", () => { let g = json.parseAs("{\"key\":{\"z\":4}}", Through); return "${typeof(g.key)} ${g.key.z}"; });
for (c in [Own, Theirs, Deep, Given, Listed, Opt, Aliased]) { shape(c); }
`
	want := `Own Zed: ok
Own Zed: cannot assign gif_base.Zed to Zed field Own.key
Own int: cannot assign int to Zed field Own.key
Theirs Zed: ok
Theirs Zed: cannot assign Zed to base.Zed field Theirs.key
Theirs int: cannot assign int to base.Zed field Theirs.key
Renamed Zed: ok
Renamed Zed: cannot assign Zed to Z2 field Renamed.key
Renamed int: cannot assign int to Z2 field Renamed.key
Through Zed: ok
Through Zed: cannot assign gif_base.Zed to Zed field Through.key
ThroughV list: ok
ThroughV list: cannot assign list to list<V> (list<int>) field ThroughV.key (element at index 0 is string)
Deep list: ok
Deep list: cannot assign list to list<Zed> field Deep.key (element at index 0 is gif_base.Zed)
Given Zed: ok
Given Zed: cannot assign Zed to gif_base.Zed field Given.key
Given int: cannot assign int to Zed field Given.key
Listed list: ok
Listed list: cannot assign list to list<Z> field Listed.key (element at index 0 is Zed)
Showing Impl: ok
Showing Zed: cannot assign Zed to Shown field Showing.key
Showing int: cannot assign int to Shown field Showing.key
Opt Zed: ok
Opt null: ok
Opt Zed: cannot assign gif_base.Zed to ?V (?Zed) field Opt.key
Opt int: cannot assign int to ?V (?Zed) field Opt.key
Aliased string: ok
Aliased int: cannot assign int to string field Aliased.key
NamesKeyed list: ok
NamesKeyed list: cannot assign list to list<string> field NamesKeyed.key (element at index 0 is int)
Sub Zed: ok
Sub Zed: cannot assign Zed to gif_base.Zed field Sub.key
SubV Zed: ok
SubV Zed: cannot assign gif_base.Zed to V (Zed) field SubV.key
Both string: ok
Both int: cannot assign int to string field Both.key
parseAs: Zed 4
parseAs own: Zed 4
<class Own> key: Zed false <class Zed>
<class Theirs> key: base.Zed false <class Zed>
<class Deep> key: list<Zed> false null
<class Given> key: Zed false <class Zed>
<class Listed> key: list<Z> false null
<class Opt> key: ?V true null
<class Aliased> key: string false null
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

func TestParityGenericInterfaceFieldConflicts(t *testing.T) {
	cases := []struct{ clause, want string }{
		{"Keyed<int>, Text", "class C inherits field key from Keyed (int) and Text (string) with conflicting types"},
		{"Keyed<int>, Keyed<string>", "class C inherits field key from Keyed (int) and Keyed (string) with conflicting types"},
		{"Text, base.Keyed<int>", "class C inherits field key from Text (string) and Keyed (int) with conflicting types"},
		{"Number, base.TextKeyed", "class C inherits field key from Number (int) and Keyed (string) with conflicting types"},
	}
	for _, tc := range cases {
		t.Run(tc.clause, func(t *testing.T) {
			// Arrange
			dir := writeInterfaceFieldModules(t)
			source := "import gif_base as base;\ninterface Keyed<T> { T key; }\ninterface Text { string key; }\ninterface Number { int key; }\nclass C implements " + tc.clause + " {}\n"

			// Act
			_, _, evalErr, vmErr := parityModulesDirWithErrors(t, dir, source)

			// Assert
			if evalErr == nil || !strings.Contains(evalErr.Error(), tc.want) {
				t.Fatalf("evaluator error = %v, want %q", evalErr, tc.want)
			}
			if vmErr == nil || !strings.Contains(vmErr.Error(), tc.want) {
				t.Fatalf("vm error = %v, want %q", vmErr, tc.want)
			}
		})
	}
}
