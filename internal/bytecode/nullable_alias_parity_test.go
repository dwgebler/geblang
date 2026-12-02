package bytecode_test

import "testing"

const nullableUnionAliasSource = `import io;
import reflect;
interface A {}
interface B {}
class C implements A, B {}
type Num = int | float;
type MaybeNum = ?Num;
type Chain = MaybeNum;
type Twice = ?MaybeNum;
type MaybeNums = MaybeNum[];
type AB = A & B;
type MaybeAB = ?AB;
class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
}
class Holder {
    MaybeNum a = null;
    Chain b = null;
}
func take(MaybeNum x): string { return "${x}"; }
func takeAB(MaybeAB x): string { return "${x == null}"; }
func none(): Chain { return null; }
func bare(): MaybeNum { return; }
func label(any v): string {
    return match (v) {
        case MaybeNum n => "num";
        case any x => "other";
    };
}
func pair(any v): string {
    return match (v) {
        case [MaybeNum a, int b] => "pair";
        case any x => "other";
    };
}
func fail(any v): string {
    try {
        return take(v);
    } catch (TypeError e) {
        return e.message;
    }
}
io.println([take(null), take(2), none(), bare(), takeAB(null), takeAB(C())]);
io.println([null instanceof MaybeNum, null instanceof Chain, null instanceof Twice, 1 instanceof Chain, "s" instanceof MaybeNum, null instanceof Num]);
MaybeNum v = null;
Chain w = null;
list<MaybeNum> xs = [1, null];
MaybeNums ys = [null, 2];
Box<MaybeNum> box = Box<MaybeNum>(null);
Holder h = Holder();
h.a = 3;
h.a = null;
io.println([v, w, xs, ys, box.v, h.a, h.b, null as MaybeNum]);
io.println([label(null), label(1), label("s"), pair([null, 1]), pair(["s", 1])]);
io.println(fail("s"));
io.println(reflect.parameters(take)[0]["type"]);
io.println(reflect.returnType(none));
io.println(reflect.fields(Holder).map((dict f) => f["nullable"]));
`

func TestParityNullableUnionAliases(t *testing.T) {
	ev, vm := parityOutputs(t, nullableUnionAliasSource)
	want := "[\"null\", \"2\", null, null, \"true\", \"false\"]\n" +
		"[true, true, true, true, false, false]\n" +
		"[null, null, [1, null], [null, 2], null, null, null, null]\n" +
		"[\"num\", \"num\", \"other\", \"pair\", \"other\"]\n" +
		"take expects ?int | ?float for parameter 'x', got string\n" +
		"?int | ?float\n" +
		"?int | ?float\n" +
		"[true, true]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityNullableUnionAliasesImported(t *testing.T) {
	dir := writeParityModules(t, map[string]string{
		"nullable_leaf.gb": `module nullable_leaf;
export type Num = int | float;
`,
		"nullable_facade.gb": `module nullable_facade;
import nullable_leaf;
from nullable_leaf import Num;
export type MaybeNum = ?nullable_leaf.Num;
export type MaybeFrom = ?Num;
export type Chain = MaybeNum;
export func show(MaybeNum x): string { return "${x}"; }
`})
	source := `import io;
import nullable_facade as nf;
import nullable_leaf;
from nullable_facade import Chain, MaybeFrom;
type LocalMaybe = ?nullable_leaf.Num;
func take(nf.MaybeNum a, Chain b, MaybeFrom c, LocalMaybe d): string { return "${a} ${b} ${c} ${d}"; }
func label(any v): string {
    return match (v) {
        case nf.Chain n => "num";
        case any x => "other";
    };
}
io.println(take(null, null, null, null));
io.println(nf.show(null));
io.println([null instanceof nf.MaybeNum, null instanceof Chain, null instanceof MaybeFrom, null instanceof LocalMaybe, "s" instanceof Chain]);
list<nf.MaybeNum> xs = [null, 1];
io.println(xs);
io.println([label(null), label(2), label("s")]);
try {
    any s = "s";
    take(s, null, null, null);
} catch (TypeError e) {
    io.println(e.message);
}
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "null null null null\n" +
		"null\n" +
		"[true, true, true, true, false]\n" +
		"[null, 1]\n" +
		"[\"num\", \"num\", \"other\"]\n" +
		"take expects ?int | ?float for parameter 'a', got string\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
