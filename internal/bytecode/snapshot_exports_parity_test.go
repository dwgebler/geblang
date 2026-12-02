package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestExportsReassignedAfterInitStayLive(t *testing.T) {
	source := `module m;
export int fixed = 1;
export int initOnly = 0;
export list<int> mutated = [];
export int byFunc = 0;
export int byIncrement = 0;
export string byAppend = "";
export list<int> byPush = [];
export int byArith = 0;
export int byMethod = 0;
export int byStatic = 0;
export int byClosure = 0;
export int byField = 0;
export int byDefault = 0;
export int byNested = 0;
export let byDestructure, other = [1, 2];
init {
    initOnly = 5;
    mutated.push(1);
}
func f(): void {
    byFunc = 2;
    byIncrement++;
    byAppend += "x";
    byPush = byPush.push(1);
    byArith += 3;
    mutated.push(2);
    [byDestructure, other] = [3, 4];
}
class C {
    int field = byField++;
    func m(): void { byMethod = 3; }
    static func s(): void { byStatic = 4; }
}
let g = func(): void { byClosure = 4; };
func withDefault(int v = byDefault++): int { return v; }
func outer(): void {
    func inner(): void { byNested = 1; }
    inner();
}
`
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "m")
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	encoded, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := bytecode.Decode(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	vars := bytecode.ModuleVars(decoded)
	live := []string{"byFunc", "byIncrement", "byAppend", "byPush", "byArith", "byMethod", "byStatic", "byClosure", "byField", "byDefault", "byNested", "byDestructure", "other"}
	for _, name := range live {
		if _, ok := vars[name]; !ok {
			t.Fatalf("%s should be read live; module vars = %v", name, vars)
		}
	}
	for _, name := range []string{"fixed", "initOnly", "mutated"} {
		if _, ok := vars[name]; ok {
			t.Fatalf("%s is never reassigned after init and should read as a snapshot; module vars = %v", name, vars)
		}
	}
	if len(vars) != len(live) {
		t.Fatalf("module vars = %v, want exactly %v", vars, live)
	}
}

const snapshotExportsDonor = `module snapdonor;
export int fixed = 1;
export int initOnly = 0;
export list<int> items = [];
export dict<string, int> counts = {};
export string label = "a";
export int live = 0;
export callable reader = func(): int { return fixed + initOnly; };
init {
    initOnly = 5;
    items.push(1);
    label = label + "b";
}
export func add(int v): void {
    items.push(v);
    counts["k"] = v;
    live += v;
}
export func withCallback(callable cb): int {
    live += 100;
    int seen = cb();
    live -= 100;
    return seen;
}
`

const snapshotExportsRelay = `module snaprelay;
import snapdonor as d;
from snapdonor import fixed, items, live;
export func both(): list<any> { return [fixed, d.fixed, items, d.initOnly, live, d.live]; }
export class Watcher { func seen(): int { return fixed + d.initOnly + live; } }
`

func TestSnapshotExportsReadLikeLiveExportsParity(t *testing.T) {
	modules := map[string]string{"snapdonor.gb": snapshotExportsDonor, "snaprelay.gb": snapshotExportsRelay}
	main := `import io;
import snapdonor;
import snapdonor as s;
import snaprelay;
from snapdonor import fixed, initOnly, items, counts, label, live, reader;
from snapdonor import fixed as f2;
class Reader { func read(): int { return fixed + s.initOnly + live; } }
let held = snapdonor.items;
io.println([snapdonor.fixed, s.fixed, fixed, f2, initOnly, label, snapdonor.label]);
snapdonor.add(7);
snapdonor.add(8);
io.println([snapdonor.items, items, items is held, counts, snapdonor.counts]);
io.println([live, s.live, Reader().read(), (func(): int { return f2 + live; })()]);
io.println(snaprelay.both());
io.println(snaprelay.Watcher().seen());
io.println(snapdonor.withCallback(func(): int { return s.live + live + fixed; }));
io.println(reader());
io.println([fixed, snapdonor.fixed, items is snapdonor.items, s.reader()]);
`
	ev, vm := parityModuleOutputs(t, modules, main)
	want := "[1, 1, 1, 1, 5, \"ab\", \"ab\"]\n[[1, 7, 8], [1, 7, 8], true, {\"k\": 8}, {\"k\": 8}]\n[15, 15, 21, 16]\n[1, 1, [1, 7, 8], 5, 15, 15]\n21\n231\n6\n[1, 1, true, 6]\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
