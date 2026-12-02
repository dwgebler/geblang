package bytecode_test

import "testing"

const intersectionInstanceofSource = `import io;
interface A { func a(): int; }
interface B { func b(): int; }
interface G<T> {}
class C implements A, B { func a(): int { return 1; } func b(): int { return 2; } }
class D implements A { func a(): int { return 1; } }
class E extends C implements G<int> {}
type AB = A & B;
type NAB = ?AB;
type ABG = A & G<int>;
func dyn(any v): any { return v; }
func t(AB x): int { return x.a() + x.b(); }
func kind(any v): string {
    return match (v) {
        case AB x => "ab";
        case A x => "a";
        default => "other";
    };
}
func nkind(any v): string {
    return match (v) {
        case ?AB x => "nab";
        default => "other";
    };
}
io.println(t(C()));
io.println([C() instanceof A & B, D() instanceof A & B, E() instanceof A & B, 3 instanceof A & B]);
io.println([C() instanceof AB, D() instanceof AB, E() instanceof AB, null instanceof AB]);
io.println([null instanceof ?AB, C() instanceof ?AB, D() instanceof ?AB, null instanceof NAB, C() instanceof NAB]);
io.println([E() instanceof ABG, C() instanceof ABG, E() instanceof A & G<string>, E() instanceof A & B | D]);
io.println([D() instanceof C | A & B, D() instanceof A & B | int, 5 instanceof A & B | int]);
io.println([kind(C()), kind(D()), kind(5), nkind(null), nkind(C()), nkind(D())]);
`

func TestParityInstanceofIntersectionTargets(t *testing.T) {
	ev, vm := parityOutputs(t, intersectionInstanceofSource)
	want := "3\n" +
		"[true, false, true, false]\n" +
		"[true, false, true, false]\n" +
		"[true, true, false, true, true]\n" +
		"[true, false, false, true]\n" +
		"[false, false, true]\n" +
		"[\"ab\", \"a\", \"other\", \"nab\", \"nab\", \"other\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
