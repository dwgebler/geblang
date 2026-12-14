package bytecode_test

import "testing"

func TestParityTestBaseInstance_DirectInstance_RunsAssertions(t *testing.T) {
	// Arrange
	source := `import io;
import test;
import async;

class Holder {
    test.Test t;
    func Holder() {
        this.t = test.Test();
    }
    func run(): bool {
        this.t.assertTrue(true);
        return true;
    }
}

class Sub extends test.Test {
}

func direct(): any {
    test.Test t = test.Test();
    t.assertEquals(3, 3);
    return t;
}

test.Test t = test.Test();
io.println("${direct()} ${Holder().run()}");
let bound = t.assertTrue;
bound(true);
t.assertThrows(func(): void { throw ValueError("x"); });
io.println(await async.run(func(): bool { t.assertNotNull(1); return true; }));
try {
    t.assertEquals(1, 2);
} catch (Error e) {
    io.println(typeof(e));
}
for (any target in [t, Sub()]) {
    try {
        target.assertEquals(expected: 1, actual: 1);
    } catch (Error e) {
        io.println("${e}");
    }
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	named := "RuntimeError: named arguments are only supported for Geblang functions and methods\n"
	want := "<Test> true\ntrue\nAssertionError\n" + named + named
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
