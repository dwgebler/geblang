package bytecode_test

import "testing"

var importedAliasLiteralModules = map[string]string{
	"lib.gb": `module lib;
export class Part {}
export type Grid = Part[];
export type PartMap = dict<string, Part>;
export type PartSet = set<Part>;
export type Rows = list<Grid>;
export type MaybeGrid = ?Grid;
export type GridOrInt = Grid | int;
export func part(): any { return Part(); }
export func take(Grid g): int { return g.length(); }
export class Board {
    Grid cells = [];
    func Board(Grid cells) { this.cells = cells; }
    func add(Grid more): int { return more.length(); }
    static func make(Grid g): Board { return Board(g); }
}
`,
	"relay.gb": `module relay;
import lib;
export type Grid2 = lib.Grid;
export type Grids = list<lib.Grid>;
`,
}

const importedAliasLiteralPrelude = `import io;
import lib;
import lib as l;
import relay;
from lib import Grid, PartMap;
func failure(callable f): string {
    try { f(); } catch (TypeError e) { return e.message; }
    return "ok";
}
any p = lib.part();
any one = 1;
`

func TestParityImportedAliasLiteralArguments(t *testing.T) {
	ev, vm := parityModuleOutputs(t, importedAliasLiteralModules, importedAliasLiteralPrelude+`
func f(lib.Grid g): int { return g.length(); }
func fa(l.Grid g): int { return g.length(); }
func ff(Grid g): int { return g.length(); }
func fm(PartMap m): int { return m.length(); }
func fs(lib.PartSet s): int { return s.length(); }
func fr(lib.Rows r): int { return r.length(); }
func f2(relay.Grid2 g): int { return g.length(); }
func f2s(relay.Grids g): int { return g.length(); }
func fn(lib.MaybeGrid g): string { return g == null ? "null" : "${g.length()}"; }
func fu(lib.GridOrInt g): string { return "${typeof(g)}"; }
func fd(lib.Grid g = [lib.part()]): int { return g.length(); }
func fv(lib.Grid... gs): int { return gs.length(); }
func ret(): lib.Grid { return [lib.part()]; }
class Holder {
    lib.Grid g;
    func Holder(lib.Grid g) { this.g = g; }
    static func count(lib.Grid g): int { return g.length(); }
    func size(lib.Grid g): int { return g.length(); }
}
list<any> spread = [[p]];
io.println("${f([p])} ${fa([p, p])} ${ff([p])} ${fm({"a": p})} ${fs({p})} ${fr([[p], [p]])}");
io.println("${f2([p])} ${f2s([[p]])} ${fn([p])} ${fn(null)} ${fu([p])} ${fu(3)}");
io.println("${fd()} ${fd([p, p])} ${fv([p], [p])} ${ret().length()} ${f(g: [p])} ${f(...spread)}");
Holder h = Holder([p]);
h.g = [p, p];
lib.Grid a = [p];
relay.Grid2 b = [p];
lib.MaybeGrid c = [p];
io.println("${h.g.length()} ${h.size([p])} ${Holder.count([p])} ${a.length()} ${b.length()} ${c.length()}");
io.println(failure(() => f([one])));
io.println(failure(() => fm({"a": one})));
io.println(failure(() => fr([[one]])));
io.println(failure(() => f2([one])));
io.println(failure(() => Holder([one])));
io.println(failure(() => h.g = [one]));
`)
	want := `1 2 1 1 1 2
1 1 1 null list int
1 2 2 1 1 1
2 1 1 1 1 1
f expects lib.Part[] for parameter 'g', got list (element at index 0 is int)
fm expects dict<string, lib.Part> for parameter 'm', got dict (value for key a is int)
fr expects list<lib.Part[]> for parameter 'r', got list (element at index 0 is list)
f2 expects lib.Part[] for parameter 'g', got list (element at index 0 is int)
Holder expects lib.Part[] for parameter 'g', got list (element at index 0 is int)
cannot assign list to lib.Part[] field Holder.g (element at index 0 is int)
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParityImportedAliasInstanceof(t *testing.T) {
	ev, vm := parityModuleOutputs(t, importedAliasLiteralModules, importedAliasLiteralPrelude+`
any parts = [p];
any ints = [one];
io.println("${parts instanceof lib.Grid} ${[p] instanceof l.Grid} ${parts instanceof Grid} ${parts instanceof relay.Grid2}");
io.println("${ints instanceof lib.Grid} ${null instanceof lib.MaybeGrid} ${[[p]] instanceof lib.Rows} ${([p] as lib.Grid).length()}");
`)
	want := `true true true true
false true true 1
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParityImportedAliasLiteralDonorSignatures(t *testing.T) {
	ev, vm := parityModuleOutputs(t, importedAliasLiteralModules, importedAliasLiteralPrelude+`
class SubBoard extends lib.Board {
    func SubBoard(lib.Grid g) { parent(g); }
}
lib.Board b = lib.Board([p, p]);
SubBoard s = SubBoard([p]);
b.cells = [p];
io.println("${lib.take([p])} ${b.cells.length()} ${b.add([p])} ${lib.Board.make([p]).cells.length()} ${s.add([p, p])}");
io.println(failure(() => lib.take([one])));
io.println(failure(() => s.add([one])));
io.println(failure(() => s.cells = [one]));
`)
	want := `1 1 1 1 2
take expects Part[] for parameter 'g', got list (element at index 0 is int)
Board.add expects Part[] for parameter 'more', got list (element at index 0 is int)
cannot assign list to Part[] field SubBoard.cells (element at index 0 is int)
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
