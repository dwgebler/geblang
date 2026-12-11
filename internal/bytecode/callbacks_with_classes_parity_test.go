package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const callbacksWithClassesDonor = `module cbdonor;

export class Tally {
    int total = 0;
    func add(int x): int { this.total += x; return this.total; }
}

export func double(int x): int { return x * 2; }
`

const callbacksWithClassesSource = `import io;
import cbdonor;

class Counter {
    int n = 0;
    func bump(int x): int { this.n += x; return this.n; }
}

class Shelf extends Counter {
    func twice(int x): int { return x * 2; }
}

func triple(int x): int { return x * 3; }

func failOn(int x): int {
    if (x == 2) {
        throw ValueError("bad ${x}");
    }
    return x;
}

func wrongType(int x): any { return "s${x}"; }

list<int> a = [1, 2, 3];
io.println("${a.map(triple)} ${a.filter(func(int x): bool { return x > 1; })}");
io.println("${a.reduce(func(int acc, int x): int { return acc + x; }, 0)} ${[1, 2, 3].sortBy(func(int x): int { return 0 - x; })}");
let c = Counter();
let s = Shelf();
io.println("${a.map(c.bump)} ${c.n} ${a.map(s.bump)} ${a.map(s.twice)}");
let t = cbdonor.Tally();
io.println("${a.map(cbdonor.double)} ${a.map(t.add)}");
try {
    a.map(failOn);
} catch (ValueError e) {
    io.println(e.message + "|" + e.stackTrace().toString().split("\n")[0]);
}
try {
    list<int> typed = a.map(wrongType);
} catch (TypeError e) {
    io.println(e.message);
}
`

func TestCallbacksInModulesWithClasses_MatchOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cbdonor.gb"), []byte(callbacksWithClassesDonor), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, callbacksWithClassesSource)

	want := "[3, 6, 9] [2, 3]\n" +
		"6 [3, 2, 1]\n" +
		"[1, 3, 6] 6 [1, 3, 6] [2, 4, 6]\n" +
		"[2, 4, 6] [1, 3, 6]\n" +
		"bad 2|  at failOn (line 17)\n" +
		"type error: cannot assign list to list<int> (element at index 0 is string)\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
