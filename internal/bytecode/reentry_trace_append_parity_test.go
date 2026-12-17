package bytecode_test

import (
	"strings"
	"testing"
)

func TestParityReentryChainsReachTheDepthLimitWithOneTrace(t *testing.T) {
	// Arrange
	cases := map[string]string{
		"cyclic __string": "class S { any next; func __string(): string { return \"S(${this.next})\"; } }\nlet s = S();\ns.next = s;\nlet q = \"${s}\";\n",
		"iterator":        "class It { int n = 0; func __next(): any { for (v in It()) {} return null; } func __done(): bool { return false; } }\nfor (v in It()) {}\n",
	}
	for name, source := range cases {
		// Act
		ev, vm := depthLimitOutputs(t, t.TempDir(), source, 60)

		// Assert
		if ev != vm {
			t.Fatalf("%s: diverges\nevaluator:\n%s\nvm:\n%s", name, ev, vm)
		}
		if !strings.HasPrefix(vm, "uncaught FatalError: maximum call depth exceeded (60)\n") {
			t.Fatalf("%s: got %q", name, vm)
		}
	}
}

const forkedTraceSource = `import io;
import errors;
any saved = null;
class Leaf { func __string(): string { throw ValueError("leaf"); } }
class Wrap { any inner; func Wrap(any inner) { this.inner = inner; } func __string(): string { return "W(${this.inner})"; } }
func g(): generator<int> {
    try { let s = "${Wrap(Wrap(Leaf()))}"; } catch (ValueError e) { saved = e; }
    yield 1;
}
for (x in g()) {}
func viaMap(): void { [1].map(func(int x): int { throw saved; }); }
func viaIter(): generator<int> { throw saved; yield 1; }
try { viaMap(); } catch (ValueError e) { io.println(errors.frames(e)); }
try { for (x in viaIter()) {} } catch (ValueError e) { io.println(errors.frames(e)); }
io.println(errors.frames(saved));
`

func TestParityStoredErrorRethrownThroughTwoPathsKeepsEachTrace(t *testing.T) {
	// Act
	ev, vm := parityOutputs(t, forkedTraceSource)

	// Assert
	if ev != vm {
		t.Fatalf("diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	lines := strings.Split(strings.TrimSpace(vm), "\n")
	if len(lines) != 3 || lines[0] != lines[1] || lines[1] != lines[2] || !strings.Contains(lines[2], "Leaf.__string") {
		t.Fatalf("stored trace changed across rethrows:\n%s", vm)
	}
}
