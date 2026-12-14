package bytecode_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const leanLeasedDonor = `module lease_donor;

int calls = 0;

export func add(int a, int b): int {
    calls = calls + 1;
    return a + b;
}

export func label(string s, any tag): string {
    return "${s}:${tag}";
}

export func count(): int {
    return calls;
}

export func fact(int n): int {
    if (n <= 1) {
        return 1;
    }
    return n * fact(n - 1);
}

export func fail(int n): int {
    if (n > 2) {
        throw RuntimeError("too big ${n}");
    }
    return n;
}

export class Meter {
    int total = 0;

    func add(int n): int {
        this.total = this.total + n;
        return this.total;
    }
}
`

const leanLeasedMain = `import io;
import lease_donor;

class Fine extends lease_donor.Meter {
    func bump(): int {
        return this.add(10);
    }
}

func run(): void {
    int total = 0;
    for (int i = 0; i < 1000; i++) {
        total = lease_donor.add(total, 1);
    }
    io.println(total);
    io.println(lease_donor.count());
    io.println(lease_donor.label("x", 1));
    io.println(lease_donor.label("y", [1, 2]));
    io.println(lease_donor.fact(10));
    lease_donor.Meter m = lease_donor.Meter();
    for (int i = 0; i < 5; i++) {
        m.add(i);
    }
    io.println(m.total);
    Fine f = Fine();
    f.bump();
    io.println(f.bump());
    let g = lease_donor.add;
    io.println(g(2, 3));
    for (int i = 0; i < 3; i++) {
        try {
            io.println(lease_donor.fail(i + 1));
        } catch (RuntimeError e) {
            io.println(e.message);
        }
    }
}

run();
`

func TestParityLeanLeasedCall_ImportedCallsMatchEvaluator(t *testing.T) {
	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"lease_donor.gb": leanLeasedDonor}, leanLeasedMain)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "1000\n1000\nx:1\ny:[1, 2]\n3628800\n10\n20\n5\n1\n2\ntoo big 3\n"
	if vm != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityLeanLeasedCall_DepthLimitAtTheImportedEntry(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	donor := "module depth_donor;\n\nexport func add(int a, int b): int {\n    return a + b;\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "depth_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatalf("write donor: %v", err)
	}
	overflowed := 0
	for n := 34; n <= 40; n++ {
		source := fmt.Sprintf(`import io;
import depth_donor;

func down(int n): int {
    if (n == 0) {
        return depth_donor.add(1, 2);
    }
    return down(n - 1);
}

io.println(down(%d));
`, n)

		// Act
		ev, vm := depthLimitOutputs(t, dir, source, 40)

		// Assert
		if ev != vm {
			t.Fatalf("n=%d: backends diverge\nevaluator:\n%s\nvm:\n%s", n, ev, vm)
		}
		if strings.Contains(vm, "maximum call depth exceeded (40)") {
			overflowed++
		} else if vm != "3\n" {
			t.Fatalf("n=%d: unexpected output:\n%s", n, vm)
		}
	}
	if overflowed == 0 || overflowed == 7 {
		t.Fatalf("sweep did not cross the depth limit: %d of 7 overflowed", overflowed)
	}
}
