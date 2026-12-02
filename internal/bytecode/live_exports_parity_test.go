package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const liveExportsDonor = `module counter;
export int total = 0;
export list<int> items = [];
export dict<string, int> counts = {};
export const int LIMIT = 3;
export int seeded = 0;
init { seeded = 7; }
export func bump(): void { total += 1; items.push(total); counts["n"] = total; seeded += 1; }
export func replace(): void { items = [90]; counts = {"r": 1}; }
export func withBonus(callable cb): int { total += 100; int seen = cb(); total -= 100; return seen; }
`

const liveExportsRelay = `module relay;
import counter as c;
from counter import total;
export func both(): list<int> { return [total, c.total]; }
export class Watcher { func seen(): int { return total + c.total; } }
`

func TestLiveExportedVariablesParity(t *testing.T) {
	modules := map[string]string{"counter.gb": liveExportsDonor, "relay.gb": liveExportsRelay}
	main := `import io;
import counter;
import counter as q;
import relay;
from counter import total, counts, LIMIT, seeded;
from counter import total as tally;
func readAll(): list<int> { return [counter.total, q.total, total, tally]; }
class Reader { func read(): int { return total + q.total; } }
let held = counter.items;
counter.bump();
counter.bump();
io.println(readAll());
io.println([Reader().read(), (func(): int { return total; })()]);
io.println([relay.both(), relay.Watcher().seen()]);
io.println([counter.items is held, held, counts["n"], LIMIT, seeded]);
io.println(counter.withBonus(func(): int { return counter.total + total; }));
counter.replace();
io.println([counter.items, counter.items is held, counts]);
`
	ev, vm := parityModuleOutputs(t, modules, main)
	want := "[2, 2, 2, 2]\n[4, 2]\n[[2, 2], 4]\n[true, [1, 2], 2, 3, 9]\n204\n[[90], false, {\"r\": 1}]\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestExportVariableFlagSurvivesChunkEncoding(t *testing.T) {
	source := "module m;\nexport int a = 1;\nexport const int B = 2;\nexport func f(): int { return a; }\nfunc bump(): void { a += 1; }\n"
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
	if _, ok := vars["a"]; !ok || len(vars) != 1 {
		t.Fatalf("decoded module vars = %v, want only a", vars)
	}
}
