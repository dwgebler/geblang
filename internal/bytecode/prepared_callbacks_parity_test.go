package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const preparedCallbacksDonor = `module pcdonor;

export class Meter {
    int total = 0;
    func add(int x): int { this.total += x; return this.total; }
}

export func negate(int x): int { return 0 - x; }

export func scaler(int k): any {
    return func(int x): int { return x * k; };
}
`

const preparedCallbacksSource = `import io;
import pcdonor;

class Counter {
    int n = 0;
    func bump(int x): int { this.n += x; return this.n; }
    func failAt(int x): int {
        if (x == 2) {
            throw ValueError("failed at ${x}");
        }
        return x;
    }
    func withDefault(int x, int extra = 100): int { return x + extra; }
}

class Sub extends Counter {
    func twice(int x): int { return x * 2; }
}

func run(int k): void {
    list<int> a = [3, 1, 2];
    int seen = 0;
    let c = Counter();
    let s = Sub();
    io.println("${a.map(func(int x): int { seen += 1; return x * k; })} ${seen}");
    io.println("${a.map(c.bump)} ${c.n} ${a.map(s.bump)} ${a.map(s.twice)}");
    io.println("${a.reduce(func(int acc, int x): int { return acc * 10 + x * k; }, 0)} ${a.sorted(func(int l, int r): int { return (r - l) * k; })}");
    io.println("${{1, 2}.map(s.twice)} ${{"a": 1}.mapValues(s.twice)} ${"abcb".search(func(string ch): bool { return ch == "b"; })}");
    io.println("${a.map(c.withDefault)} ${a.map(pcdonor.negate)} ${a.map(pcdonor.scaler(k))} ${a.map(pcdonor.Meter().add)}");
    try {
        a.map(s.failAt);
    } catch (ValueError e) {
        io.println(e.message + "|" + e.stackTrace().toString().split("\n")[0]);
    }
}

run(2);
`

func TestPreparedCallbacks_MatchOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pcdonor.gb"), []byte(preparedCallbacksDonor), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, preparedCallbacksSource)

	want := "[6, 2, 4] 3\n" +
		"[3, 4, 6] 6 [3, 4, 6] [6, 2, 4]\n" +
		"624 [3, 2, 1]\n" +
		"set{2, 4} {\"a\": 2} [1, 3]\n" +
		"[103, 101, 102] [-3, -1, -2] [6, 2, 4] [3, 4, 6]\n" +
		"failed at 2|  at Counter.failAt (line 9)\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
