package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecoratorReturningNamedNestedFunctionOnBothBackends(t *testing.T) {
	source := `import io;
func named(any next): any { func inner(int x): int { return next(x) + 1; } return inner; }
func capture(any next, int by2): any { let k = by2; func inner(int x): int { return next(x) + k; } return inner; }
func doubled(any next): any { return func(int x): int { return next(x) * 2; }; }
func decoratedInner(any next): any { @doubled
 func inner(int x): int { return next(x) + 1; } return inner; }
class Adder { any n; func Adder(any n) { this.n = n; } func call(int x): int { return (this.n)(x) + 100; } }
func viaBound(any next): any { return Adder(next).call; }
@named
func f(int x): int { return x; }
@capture(4)
func g(int x): int { return x; }
@named
@doubled
func h(int x): int { return x; }
@decoratedInner
func k(int x): int { return x; }
@viaBound
func b(int x): int { return x; }
class C {
    @named
    func m(int x): int { return x * 10; }
    @capture(2)
    static func s(int x): int { return x; }
}
class D extends C {}
func outer(): int { @named
 func local(int x): int { return x * 3; } return local(2); }
io.println("${f(1)} ${g(1)} ${h(1)} ${k(1)} ${b(1)} ${C().m(1)} ${D().m(1)} ${C.s(1)} ${outer()}");
`
	ev, vm := parityOutputs(t, source)
	if ev != vm || strings.TrimSpace(ev) != "2 5 3 4 101 11 11 3 7" {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}

func TestDecoratorNamedWrapperRejectionsMatch(t *testing.T) {
	for name, tc := range map[string]struct{ source, want string }{
		"overload_set": {
			"func deco(any next): any { func inner(int x): int { return x; } func inner(string s): string { return s; } return inner; }\n@deco\nfunc f(int x): int { return x; }\nf(1);\n",
			"decorator @deco must return function, got func",
		},
		"incompatible_arity": {
			"func deco(any next): any { func inner(): int { return 1; } return inner; }\n@deco\nfunc f(int x): int { return x; }\nf(1);\n",
			"decorator @deco returned incompatible wrapper for f",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, evErr, vmErr := arrowOutputs(t, "import io;\n"+tc.source)
			if evErr == nil || !strings.Contains(evErr.Error(), tc.want) {
				t.Fatalf("evaluator error %v, want %q", evErr, tc.want)
			}
			if vmErr == nil || !strings.Contains(vmErr.Error(), tc.want) {
				t.Fatalf("vm error %v, want %q", vmErr, tc.want)
			}
		})
	}
}

func TestCrossModuleDecoratorReturningNamedNestedFunction(t *testing.T) {
	dir := t.TempDir()
	donor := `module nwdeco;
export func plusOne(any next): any { func inner(int x): int { return next(x) + 1; } return inner; }
export class Base { @plusOne
 func value(int x): int { return x * 10; } }
`
	if err := os.WriteFile(filepath.Join(dir, "nwdeco.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import nwdeco;
from nwdeco import plusOne;
@plusOne
func f(int x): int { return x; }
class Sub extends nwdeco.Base {}
class Own { @plusOne
 func twice(int x): int { return x * 2; } }
io.println("${f(1)} ${nwdeco.Base().value(1)} ${Sub().value(1)} ${Own().twice(3)}");
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm || strings.TrimSpace(ev) != "2 11 11 7" {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}
