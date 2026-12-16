package bytecode_test

import "testing"

const valueDepthLimitParitySource = `import freeze;
import io;

func nest(int depth): list<any> {
    list<any> l = [];
    for (int i = 0; i < depth; i = i + 1) {
        l = [l];
    }
    return l;
}

func attempt(callable run): string {
    try {
        run();
    } catch (Error e) {
        return "${typeof(e)}: ${e.message}";
    }
    return "ok";
}

let a = nest(100001);
let b = nest(100001);
io.println(attempt(func(): void { bool same = a == b; }));
io.println(attempt(func(): void { freeze.deep(a); }));
io.println(nest(3000) == nest(3000));
`

func TestValueDepthLimit_MatchOnBothBackends(t *testing.T) {
	// Arrange
	want := "RuntimeError: maximum nesting depth exceeded\nRuntimeError: maximum nesting depth exceeded\ntrue\n"

	// Act
	evalOut, vmOut := parityOutputsStdlib(t, valueDepthLimitParitySource)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q, want %q", evalOut, want)
	}
}
