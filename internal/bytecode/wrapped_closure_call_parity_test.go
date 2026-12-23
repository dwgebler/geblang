package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const wrappedClosureHolder = `module holder;

let int calls = 0;

export func keep(dict<string, any> box): void {
    box["kept"] = true;
}

export func callIt(dict<string, any> box, int x): int {
    let f = box["fn"] as callable;
    return f(x);
}

export func makeBox(): dict<string, any> {
    return {"fn": func(int x): int {
        calls = calls + 1;
        return x * 2 + calls;
    }};
}

export func callCount(): int {
    return calls;
}
`

const wrappedClosureOther = `module other;

export func pass(dict<string, any> box): void {
    box["passed"] = true;
}

export func run(dict<string, any> box, int x): int {
    let f = box["fn"] as callable;
    return f(x);
}
`

const wrappedClosureProgram = `import http;
import io;
import holder;
import other;

let int hits = 0;

class Maker {
    func make(): dict<string, any> {
        return {"fn": func(int x): int {
            hits = hits + 1;
            return x + hits;
        }};
    }
}

class SubMaker extends Maker {
}

let box = SubMaker().make();
holder.keep(box);
io.println("same module: ${(box["fn"] as callable)(1)} ${box["fn"](2)} hits=${hits}");
io.println("other module: ${other.run(box, 3)} hits=${hits}");
io.println("home of the call: ${holder.callIt(box, 4)} hits=${hits}");

let hbox = holder.makeBox();
other.pass(hbox);
io.println("foreign closure: ${(hbox["fn"] as callable)(5)} ${other.run(hbox, 6)} count=${holder.callCount()}");

let dbox = {"fn": func(int x, int y = 5): int { return x * 10 + y; }};
other.pass(dbox);
let d = dbox["fn"] as callable;
io.println("named: ${d(1)} ${d(1, 2)} ${d(x: 3)} ${d(y: 1, x: 4)}");

let server = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
    let a = (box["fn"] as callable)(10);
    let b = other.run(box, 20);
    let c = (hbox["fn"] as callable)(30);
    return {"status": 200, "body": "${a},${b},${c} hits=${hits} count=${holder.callCount()}", "headers": {}};
});
let base = "http://" + http.serverAddr(server);
let first = http.get(base + "/").text();
let second = http.get(base + "/").text();
http.close(server);
io.println("isolated: ${first} | ${second}");
io.println("after isolated: hits=${hits} count=${holder.callCount()}");

func boom(int x): int {
    throw ValueError("boom ${x}");
}
let ebox = {"fn": boom};
holder.keep(ebox);
try {
    other.run(ebox, 7);
} catch (ValueError e) {
    io.println("caught: " + e.message);
}
`

func TestClosureWrappedInPlaceKeepsItsBehaviour(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{"holder.gb": wrappedClosureHolder, "other.gb": wrappedClosureOther} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ev, vm := parityOutputsModulesDir(t, dir, wrappedClosureProgram)

	want := "same module: 2 4 hits=2\n" +
		"other module: 6 hits=3\n" +
		"home of the call: 8 hits=4\n" +
		"foreign closure: 11 14 count=2\n" +
		"named: 15 12 35 41\n" +
		"isolated: 15,26,63 hits=6 count=3 | 15,26,63 hits=6 count=3\n" +
		"after isolated: hits=4 count=2\n" +
		"caught: boom 7\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}
