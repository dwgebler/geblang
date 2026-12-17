package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const asyncDepthDonor = `module asyncdepthdonor;
export async func down(int n): int { return 1 + (await down(n + 1)); }
`

func TestParityCallDepthLimitAcrossAwaitAndYield(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "asyncdepthdonor.gb"), []byte(asyncDepthDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	prelude := "import io;\nimport async;\nimport asyncdepthdonor;\n"
	limit := "uncaught FatalError: maximum call depth exceeded (40)\n"
	cases := []struct{ name, body string }{
		{"await", "async func r(int n): int { return 1 + (await r(n + 1)); }\nawait r(0);\n"},
		{"inherited async method", "class A { async func down(int n): int { return 1 + (await this.down(n + 1)); } }\nclass B extends A {}\nawait B().down(0);\n"},
		{"async.run", "func spin(int n): int { return await async.run(func(): int { return spin(n + 1); }); }\nspin(0);\n"},
		{"generator", "func g(int n): generator<int> { for (x in g(n + 1)) { yield x; } yield n; }\nfor (x in g(0)) { io.println(x); }\n"},
		{"closure generator", "func mk(int n): any { return func(): generator<int> { for (x in mk(n + 1)()) { yield x; } yield n; }; }\nfor (x in mk(0)()) { io.println(x); }\n"},
		{"decorated async", "func pass(any next): any { return next; }\n@pass\nasync func r(int n): int { return 1 + (await r(n + 1)); }\nawait r(0);\n"},
		{"cross-module", "await asyncdepthdonor.down(0);\n"},
	}
	for _, c := range cases {
		// Act
		ev, vm := depthLimitOutputs(t, dir, prelude+c.body, 40)

		// Assert
		if ev != vm {
			t.Fatalf("%s: diverges\nevaluator:\n%s\nvm:\n%s", c.name, ev, vm)
		}
		if !strings.HasPrefix(vm, limit) {
			t.Fatalf("%s: got %q, want the depth limit error", c.name, vm)
		}
	}
}

func TestParityAwaitAndYieldBelowDepthLimitRun(t *testing.T) {
	// Arrange
	source := "import io;\nasync func r(int n): int { if (n == 0) { return 0; } return 1 + (await r(n - 1)); }\n" +
		"func g(int n): generator<int> { if (n > 0) { for (x in g(n - 1)) { yield x; } } yield n; }\n" +
		"io.println(await r(15));\nint c = 0;\nfor (x in g(15)) { c = c + 1; }\nio.println(c);\n"

	// Act
	ev, vm := depthLimitOutputs(t, t.TempDir(), source, 40)

	// Assert
	if ev != "15\n16\n" || vm != ev {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
}

func TestParityUncaughtTraceCollapsesFramesAcrossAwait(t *testing.T) {
	// Arrange
	source := "async func down(int n): int {\n    if (n == 0) { throw Error(\"bottom\"); }\n    return (await down(n - 1)) + 1;\n}\nawait down(3);\n"
	want := "uncaught Error: bottom\n  at down (line 2)\n  at down (line 3) [x3]\n  at <top level> (line 5)"

	// Act
	ev, vm := uncaughtOnBothBackends(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
