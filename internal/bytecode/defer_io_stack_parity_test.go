package bytecode_test

import "testing"

func TestParityDeferIoNative_CalledMidExpression_KeepsCallerOperands(t *testing.T) {
	// Arrange
	source := `import io;

func closes(): int {
    let m = io.memory();
    defer io.close(m);
    return 1;
}

func flushes(): int {
    let m = io.memory();
    defer io.flush(m);
    defer io.println("deferred");
    return 2;
}

func probes(): int {
    defer io.exists("/no/such/path");
    return 3;
}

class Worker {
    func run(): int {
        let m = io.memory();
        defer io.close(m);
        return 4;
    }
}

io.println(10 + closes());
io.println(20 + flushes());
io.println([probes(), 100 + probes()]);
io.println(Worker().run() * 10);
int total = 0;
for (int i = 0; i < 3; i++) {
    total = total + closes() + probes();
}
io.println(total);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "11\ndeferred\n22\n[3, 103]\n40\n12\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
