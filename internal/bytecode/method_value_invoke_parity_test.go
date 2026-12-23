package bytecode_test

import "testing"

func TestParityMethodValue_InvokeCallsTheMethod(t *testing.T) {
	// Arrange
	source := `import io;
class C {
    int b = 10;
    func add(int x): int { return this.b + x; }
    static func s(int x): int { return x; }
}
class D extends C {}
let c = C();
let m = c.add;
let st = C.s;
io.println(m.__invoke(1));
io.println(c.add.__invoke(2));
io.println(c.add.__invoke(x: 3));
io.println(D().add.__invoke(4));
io.println(st.__invoke(5));
io.println(C.s.__invoke(6));
io.println(D.s.__invoke(7));
`
	want := "11\n12\n13\n14\n5\n6\n7\n"

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
