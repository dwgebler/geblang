package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const forInFreshBindingProgram = `import io;

func calls(list<callable> fs): list<any> {
    return [(f as callable)() for f in fs];
}

func typedAndAssigned(): void {
    list<callable> fs = [];
    for (int i in [10, 20, 30]) {
        if (i == 20) { continue; }
        i += 1;
        fs.push(func(): int { return i; });
        if (i > 30) { break; }
    }
    io.println(calls(fs));
}

func mutatedByClosure(): void {
    list<callable> bumps = [];
    list<callable> reads = [];
    for (n in [1, 2]) {
        bumps.push(func(): void { n += 100; });
        reads.push(func(): int { return n; });
    }
    (bumps[0] as callable)();
    io.println(calls(reads));
}

func nested(): void {
    list<callable> fs = [];
    for (a in ["x", "y"]) {
        for (b in [1, 2]) {
            fs.push(func(): string { return "${a}${b}"; });
        }
    }
    io.println(calls(fs));
}

func gen(): generator<callable> {
    for (i in 0..<3) {
        yield func(): int { return i * 10; };
    }
}

async func later(): list<any> {
    list<callable> fs = [];
    for (i in [7, 8]) {
        fs.push(async func(): int { return i; });
    }
    list<any> out = [];
    for (f in fs) {
        out.push(await (f as callable)());
    }
    return out;
}

class Collector {
    func collect(list<string> names): list<any> {
        list<callable> fs = [];
        for (name in names) {
            fs.push(func(): string { return name.upper(); });
        }
        return calls(fs);
    }
}
class SubCollector extends Collector {}

func earlyReturn(): callable {
    for (i in [4, 5, 6]) {
        if (i == 5) {
            return func(): int { return i; };
        }
    }
    return func(): int { return -1; };
}

func destructured(): void {
    list<callable> gs = [];
    for (k, v in {"a": 1, "b": 2}) {
        gs.push(func(): string { return "${k}${v}"; });
    }
    io.println(calls(gs));
}

func cStyleUnchanged(): void {
    list<callable> js = [];
    for (let i = 0; i < 3; i += 1) {
        js.push(func(): int { return i; });
    }
    io.println(calls(js));
}

typedAndAssigned();
destructured();
cStyleUnchanged();
mutatedByClosure();
nested();
io.println(calls([f for f in gen()]));
io.println(await later());
io.println(Collector().collect(["a", "b"]));
io.println(SubCollector().collect(["c"]));
io.println(earlyReturn()());
`

func TestForInFreshBinding_EveryContext_MatchesEvaluator(t *testing.T) {
	ev, vm := parityOutputs(t, forInFreshBindingProgram)

	want := "[11, 31]\n[\"a1\", \"b2\"]\n[3, 3, 3]\n[101, 2]\n[\"x1\", \"x2\", \"y1\", \"y2\"]\n[0, 10, 20]\n[7, 8]\n[\"A\", \"B\"]\n[\"C\"]\n5\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q vm=%q want %q", ev, vm, want)
	}
}

const forInFreshBindingModule = `module freshloop.makers;

export func makers(list<string> names): list<callable> {
    list<callable> made = [];
    for (name in names) {
        made.push(func(): string { return name; });
    }
    return made;
}

export class Maker {
    func make(int count): list<callable> {
        list<callable> made = [];
        for (i in 0..<count) {
            made.push(func(): int { return i; });
        }
        return made;
    }
}
`

func TestForInFreshBinding_InImportedModule_MatchesEvaluator(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "freshloop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "freshloop", "makers.gb"), []byte(forInFreshBindingModule), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, "import io;\nimport freshloop.makers as m;\nclass Sub extends m.Maker {}\nio.println([(f as callable)() for f in m.makers([\"p\", \"q\"])]);\nio.println([(f as callable)() for f in Sub().make(3)]);\n")

	want := "[\"p\", \"q\"]\n[0, 1, 2]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q vm=%q want %q", ev, vm, want)
	}
}
