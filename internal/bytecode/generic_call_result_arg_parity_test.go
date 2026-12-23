package bytecode_test

import "testing"

func TestParityGenericCall_AcceptsCallResultArgument(t *testing.T) {
	// Arrange
	source := `import io;
func ident<T>(T x): T { return x; }
func both<T>(T a, T b): list<T> { return [a, b]; }
func maybe<T>(?T x): ?T { return x; }
func pick<T>(T|string x): T|string { return x; }
func getOne(): int { return 1; }
func getName(): string { return "n"; }
class C {
    static func sid<T>(T v): T { return v; }
    func id<T>(T v): T { return v; }
}
class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
}
class IntBox extends Box<int> {
    func IntBox(int v) { parent(v); }
}
func outer<U>(U u): int {
    func inner(U x): U { return x; }
    inner(u);
    return ident(getOne());
}
int r = ident(getOne());
io.println(r);
io.println(ident(x: getOne()));
io.println(ident(ident(getOne())));
io.println(ident<int>(getOne()));
io.println(both(getOne(), getOne()));
io.println(maybe(getOne()));
io.println(pick(getName()));
io.println(C.sid(getOne()));
io.println(C().id(getOne()));
Box<int> b = Box(getOne());
io.println(b.v);
io.println(Box<int>(getOne()).v);
io.println(IntBox(getOne()).v);
io.println(outer(getName()));
let f = ident;
io.println(f(getOne()));
`
	want := "1\n1\n1\n1\n[1, 1]\n1\nn\n1\n1\n1\n1\n1\n1\n1\n"

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", eval, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
