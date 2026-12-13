package semantic_test

import (
	"strings"
	"testing"

	"geblang/internal/semantic"
)

func TestInheritedAndInterfaceInvokeAreCallable(t *testing.T) {
	src := `import lib;

interface Fn {
    func __invoke(int n): int;
}

interface Named {
    func name(): string;
}

class Own {
    func __invoke(int n): int { return n; }
}

class Child extends Own {}
class Remote extends lib.Doubler {}

func local(int a, func f): int { return f(a); }
func viaFn(Fn x): int { return local(1, x); }

local(1, Own());
local(1, Child());
local(1, Remote());
callable c = Child();
func viaNamed(Named x): int { return local(1, x); }
`
	surfaces := map[string]map[string]bool{
		"lib.Doubler": {"__invoke": true},
	}

	diagnostics := analyzeWith(t, src, func(a *semantic.Analyzer) {
		a.SetClassSurfaceResolver(func(name string) (map[string]bool, bool) {
			members, ok := surfaces[name]
			return members, ok
		})
	})

	var lines []int
	for _, d := range diagnostics {
		if strings.Contains(d.Message, "func") {
			lines = append(lines, d.Line)
		}
	}
	if len(lines) != 1 || lines[0] != 25 {
		t.Fatalf("want only the Named argument on line 25 rejected, got %#v", diagnostics)
	}
}
