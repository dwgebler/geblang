package bytecode_test

import "testing"

const dunderReentryDepthParitySource = `import io;

class Chain {
    int depth = 0;
    int limit = 0;

    func Chain(int limit) {
        this.limit = limit;
    }

    func __string(): string {
        this.depth = this.depth + 1;
        if (this.depth >= this.limit) {
            return "end";
        }
        return "(${this})";
    }
}

let text = "${Chain(2000)}";
io.println("${text.length()} ${text.substring(1995, 2011)}");
`

func TestDunderReentryDepth_MatchOnBothBackends(t *testing.T) {
	// Arrange
	want := "4001 ((((end)))))))))\n"

	// Act
	evalOut, vmOut := parityOutputsStdlib(t, dunderReentryDepthParitySource)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q, want %q", evalOut, want)
	}
}
