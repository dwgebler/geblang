package bytecode_test

import "testing"

const instanceofNullableAnySource = `import io;
interface I {}
class P implements I {}
class Q extends P {}
type MaybeP = ?P;
type Num = int | float;
enum Color { Red, Green }
class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
    func isT(any x): bool { return x instanceof T; }
    func isNT(any x): bool { return x instanceof ?T; }
}
class Raw<T> {
    func isT(any x): bool { return x instanceof T; }
    func isNT(any x): bool { return x instanceof ?T; }
}
func gen<T>(any x): string { return "${x instanceof T},${x instanceof ?T}"; }
func label(any v): string {
    return match (v) {
        case ?int n => "nint";
        case any x => "any";
    };
}
io.println([5 instanceof ?int, null instanceof ?int, 5 instanceof any, null instanceof any, P() instanceof ?any, null instanceof ?P, P() instanceof ?P]);
io.println([null instanceof ?I, P() instanceof ?I, 5 instanceof ?I, Q() instanceof ?P, null instanceof P, null instanceof I]);
io.println([null instanceof ?list<int>, [1] instanceof ?list<int>, ["a"] instanceof ?list<int>, [null] instanceof list<?int>, [null] instanceof list<int>, [null] instanceof ?list<int>]);
io.println([null instanceof ?Num, 2 instanceof ?Num, "a" instanceof ?Num, null instanceof Num]);
io.println([null instanceof MaybeP, Q() instanceof MaybeP, 3 instanceof MaybeP, null instanceof ?MaybeP]);
io.println([null instanceof ?Color, Color.Red instanceof ?Color, Color.Red instanceof any, "x" instanceof ?Color]);
io.println([null instanceof int | ?string, "a" instanceof int | ?string, 2.5 instanceof int | ?string, null instanceof int | string]);
let b = Box<int>(1);
io.println([b.isT(null), b.isT(3), b.isNT(null), b.isNT(3), b.isNT("x")]);
let r = Raw();
io.println([r.isT(null), r.isT(3), r.isNT(null), r.isNT(3)]);
io.println(gen<string>(null) + " " + gen<string>("x") + " " + gen<string>(3) + " " + gen<any>(null));
io.println([label(null), label(1), label("s")]);
`

func TestParityInstanceofAnyAndNullableTargets(t *testing.T) {
	ev, vm := parityOutputs(t, instanceofNullableAnySource)
	want := "[true, true, true, true, true, true, true]\n" +
		"[true, true, false, true, false, false]\n" +
		"[true, true, false, true, false, false]\n" +
		"[true, true, false, false]\n" +
		"[true, true, false, true]\n" +
		"[true, true, true, false]\n" +
		"[true, true, false, false]\n" +
		"[false, true, true, true, false]\n" +
		"[false, true, true, true]\n" +
		"false,true true,true false,false true,true\n" +
		"[\"nint\", \"nint\", \"any\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityInstanceofNullableImportedTargets(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"nullable_donor.gb": `module nullable_donor;
export interface Shape {}
export class Square implements Shape {}
export type MaybeSquare = ?Square;
export type MaybeText = ?string;
`})
	source := `import io;
import nullable_donor as nd;
from nullable_donor import Square;
class Local extends nd.Square {}
io.println([null instanceof ?nd.Square, nd.Square() instanceof ?nd.Square, 3 instanceof ?nd.Square, null instanceof ?Square, Local() instanceof ?Square]);
io.println([null instanceof ?nd.Shape, Local() instanceof ?nd.Shape, null instanceof nd.MaybeSquare, Local() instanceof nd.MaybeSquare, "s" instanceof nd.MaybeSquare]);
io.println([null instanceof nd.MaybeText, "t" instanceof nd.MaybeText, 1 instanceof nd.MaybeText, null instanceof nd.Square]);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "[true, true, false, true, true]\n[true, true, true, true, false]\n[true, true, false, false]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
