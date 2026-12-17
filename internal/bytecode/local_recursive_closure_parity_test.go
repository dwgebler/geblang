package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const localRecursiveClosureProgram = `import io;

func factorial(int n): int {
    let fact = func(int k): int { return k <= 1 ? 1 : k * fact(k - 1); };
    return fact(n);
}

func shadowed(): string {
    string label = "outer";
    if (true) {
        let label = [label, func(): string { return label[0] as string; }];
        return (label[1] as callable)();
    }
    return "";
}

func perIteration(): list<int> {
    list<callable> made = [];
    for (i in 0..<3) {
        int k = i;
        let count = func(int n): int { return n == 0 ? k : count(n - 1); };
        made.push(count);
    }
    return [(f as callable)(2) as int for f in made];
}

func rebound(): int {
    let fact = 1;
    del fact;
    let fact = func(int n): int { return n <= 1 ? 1 : n * fact(n - 1); };
    return fact(4);
}

func typedAndConst(): int {
    callable fib = func(int n): int { return n < 2 ? n : fib(n - 1) + fib(n - 2); };
    const sum = func(int n): int { return n == 0 ? 0 : n + sum(n - 1); };
    return fib(10) + sum(4);
}

class Walker {
    func depth(list<any> tree): int {
        let walk = func(any node): int {
            if (node instanceof list) {
                int best = 0;
                for (child in node as list<any>) {
                    int d = walk(child);
                    if (d > best) { best = d; }
                }
                return best + 1;
            }
            return 0;
        };
        return walk(tree);
    }
}
class SubWalker extends Walker {}

let nested = func(): int {
    let down = func(int n): int { return n == 0 ? 0 : down(n - 1) + 2; };
    return down(3);
};

async func later(): int {
    let countdown = (int n) => n == 0 ? 0 : countdown(n - 1) + 1;
    return countdown(5);
}

io.println(factorial(5));
io.println(shadowed());
io.println(perIteration());
io.println(rebound());
io.println(typedAndConst());
io.println(Walker().depth([[1, [2]], 3]));
io.println(SubWalker().depth([[]]));
io.println(nested());
io.println(await later());
`

func TestLocalRecursiveClosure_EveryContext_MatchesEvaluator(t *testing.T) {
	ev, vm := parityOutputs(t, localRecursiveClosureProgram)

	want := "120\nouter\n[0, 1, 2]\n24\n65\n3\n2\n6\n5\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q vm=%q want %q", ev, vm, want)
	}
}

const localRecursiveClosureModule = `module recclosure.tree;

export func size(list<any> tree): int {
    let count = func(any node): int {
        if (!(node instanceof list)) {
            return 1;
        }
        int total = 0;
        for (child in node as list<any>) {
            total += count(child);
        }
        return total;
    };
    return count(tree);
}

export class Counter {
    func leaves(list<any> tree): int {
        let walk = func(any node): int {
            if (!(node instanceof list)) {
                return 1;
            }
            int total = 0;
            for (child in node as list<any>) {
                total += walk(child);
            }
            return total;
        };
        return walk(tree);
    }
}
`

func TestLocalRecursiveClosure_InImportedModule_MatchesEvaluator(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "recclosure"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "recclosure", "tree.gb"), []byte(localRecursiveClosureModule), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, "import io;\nimport recclosure.tree as tree;\nclass Sub extends tree.Counter {}\nio.println(tree.size([1, [2, [3, 4]], 5]));\nio.println(Sub().leaves([1, [2, 3]]));\n")

	want := "5\n3\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q vm=%q want %q", ev, vm, want)
	}
}
