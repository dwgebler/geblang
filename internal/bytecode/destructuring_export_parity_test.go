package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const destructuringExportDonor = `module dn;
export const [a, b] = [1, 2];
export const {limits} = {"limits": [10]};
export let {x, y} = {"x": 10, "y": 20};
export let p, q = [5, 6];
let [hidden, unused] = [0, 0];
export func bump(): void { x += 1; p = p * 2; }
export func reset(): void { x = 10; p = 5; }
`

const destructuringExportRelay = `module dnrelay;
import dn as d;
from dn import x, a;
export func both(): list<int> { return [x, d.x, a]; }
export class Watcher { func seen(): int { return d.p + x; } }
`

func TestExportedDestructuringParity(t *testing.T) {
	modules := map[string]string{"dn.gb": destructuringExportDonor, "dnrelay.gb": destructuringExportRelay}
	main := `import io;
import dn;
import dn as m;
import dnrelay;
from dn import a, b, x, p as pp, limits;
func read(): list<int> { return [dn.a, m.b, a, b, dn.x, m.y, x, dn.p, m.q, pp]; }
class Reader { func read(): int { return x + m.p; } }
class SubReader extends Reader {}
io.println(read());
dn.bump();
io.println(read());
io.println([Reader().read(), SubReader().read(), (func(): int { return pp; })()]);
io.println([dnrelay.both(), dnrelay.Watcher().seen()]);
try { limits.push(1); } catch (Error e) { io.println(e.message); }
try { dn.limits.push(1); } catch (Error e) { io.println(e.message); }
dn.reset();
io.println([x, pp, dn.limits]);
`
	ev, vm := parityModuleOutputs(t, modules, main)
	want := "[1, 2, 1, 2, 10, 20, 10, 5, 6, 5]\n[1, 2, 1, 2, 11, 20, 11, 10, 6, 10]\n[21, 21, 10]\n[[11, 11, 1], 21]\ncannot modify frozen list\ncannot modify frozen list\n[10, 5, [10]]\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestExportedDestructuringVariableFlagsSurviveEncoding(t *testing.T) {
	source := "module m;\nexport const [a, b] = [1, 2];\nexport let {x} = {\"x\": 3};\nexport let p, q = [4, 5];\nlet [h, i] = [6, 7];\nfunc reassign(): void { x = 0; p = 0; q = 0; }\n"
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
	names := map[string]bool{}
	for _, export := range decoded.Exports {
		names[export.Name] = export.Variable
	}
	want := map[string]bool{"a": false, "b": false, "x": true, "p": true, "q": true}
	if len(names) != len(want) {
		t.Fatalf("decoded exports = %v, want %v", names, want)
	}
	for name, variable := range want {
		if got, ok := names[name]; !ok || got != variable {
			t.Fatalf("export %s variable=%v present=%v, want variable=%v", name, got, ok, variable)
		}
	}
	vars := bytecode.ModuleVars(decoded)
	if _, ok := vars["x"]; !ok || len(vars) != 3 {
		t.Fatalf("decoded module vars = %v, want x, p, q", vars)
	}
}
