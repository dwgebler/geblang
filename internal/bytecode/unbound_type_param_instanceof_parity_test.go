package bytecode_test

import "testing"

const unboundInstanceofSource = `import io;
class P {}
class Box<T> {
    func is(any v): bool { return v instanceof T; }
    func isN(any v): bool { return v instanceof ?T; }
    func isL(any v): bool { return v instanceof list<T>; }
    func viaClosure(any v): bool { let f = func(any x): bool { return x instanceof T; }; return f(v); }
    func own<U>(any v): bool { return v instanceof U; }
    static func st(any v): bool { return v instanceof T; }
    func pick(any v): ?T {
        if (v instanceof T) {
            T t = v;
            return t;
        }
        return null;
    }
}
class Sub<X> extends Box<X> { func mine(any v): bool { return v instanceof X; } }
class IntBox extends Box<int> {}
func g<U>(any v): bool { return v instanceof U; }
io.println([Box().is(P()), Box().is(5), Box().is(null), Box().isN(null), Box().isN(P()), Box().isL([P()]), Box().isL(5)]);
io.println([Box().viaClosure(P()), Box.st(P()), Sub().is(P()), Sub().mine(P()), Sub<int>().mine(P()), Sub<int>().is(3)]);
io.println([Box().own(P()), Box().own<int>(P()), g(P()), g<int>(5), g<int>(P())]);
io.println([Box<int>().is(P()), Box<int>().isL([1]), IntBox().is(P()), IntBox().is(2)]);
io.println("${typeof(Box().pick(P()))} ${Box<int>().pick(P())}");
`

func TestParityInstanceofUnboundClassTypeParameter(t *testing.T) {
	ev, vm := parityOutputs(t, unboundInstanceofSource)
	want := "[true, true, false, true, true, true, false]\n[true, true, true, true, false, true]\n[false, false, false, true, false]\n[false, true, false, true]\nP null\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityInstanceofUnboundAcrossModules(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"uib.gb": `module uib;
export class Box<T> {
    func is(any v): bool { return v instanceof T; }
}
export class Sub<X> extends Box<X> {}
`})
	source := `import io;
import uib;
class P {}
class Local<W> extends uib.Box<W> {}
io.println([uib.Box().is(P()), uib.Sub().is(P()), Local().is(P()), uib.Box().is(null)]);
io.println([uib.Box<int>().is(P()), uib.Sub<int>().is(P()), Local<int>().is(P()), Local<int>().is(1)]);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "[true, true, true, false]\n[false, false, false, true]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
