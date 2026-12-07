package bytecode_test

import "testing"

const arraySuffixPrelude = `import io;
class Part {}
class Box<T> { T v; func Box(T v) { this.v = v; } }
type Grid = int[][];
type Row = int[];
type MaybeInt = ?int;
func message(callable body): string {
    try { return "ok ${body()}"; } catch (Error e) { return e.message; }
}
any good = [[1], [2]];
any flat = [1, 2];
`

func TestParityArraySuffixCasts(t *testing.T) {
	ev, vm := parityOutputs(t, arraySuffixPrelude+`
io.println(message(() => [[1]] as int[][]));
io.println(message(() => [[Part()]] as Part[][]));
io.println(message(() => [[1], ["x"]] as int[][]));
io.println(message(() => flat as int[][]));
io.println(message(() => [[[1]]] as int[][][]));
io.println(message(() => [[1]] as int[][][]));
io.println(message(() => null as ?int[][]));
io.println(message(() => [[1, null]] as MaybeInt[][]));
io.println(message(() => [[1]] as list<int[]>));
io.println(message(() => [[1], 3] as list<int[]>));
io.println(message(() => "${good instanceof int[][]} ${flat instanceof int[][]} ${[[[1]]] instanceof int[][][]}"));
`)
	want := `ok [[1]]
ok [[<Part>]]
cannot cast list to list<list<int>>: [1][0] is string, not int
cannot cast list to list<list<int>>: [0] is int, not list<int>
ok [[[1]]]
cannot cast list to list<list<list<int>>>: [0][0] is int, not list<int>
ok null
ok [[1, null]]
ok [[1]]
cannot cast list to list<list<int>>: [1] is int, not list<int>
ok true false true
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParityArraySuffixSignaturesAndStorage(t *testing.T) {
	ev, vm := parityOutputs(t, arraySuffixPrelude+`
class Holder {
    Part[][] parts = [];
    ?int[][] maybe = null;
}
class SubHolder extends Holder {}
func p1(int[][] g): int { return g.length(); }
func p2(?int[][] g): string { return "${g}"; }
func p3(int[][] | string g): string { return "${g}"; }
func p4(Box<int[][]> b): int { return b.v.length(); }
func p5(Grid g): int { return 5; }
func p6(Row[] g): int { return 6; }
func p7(int[][][] g): int { return 7; }
func r1(any v): int[][] { return v; }
func first<T>(T x): T { return x; }
io.println(message(() => p1(good)));
io.println(message(() => p1(flat)));
io.println(message(() => p2(null)));
io.println(message(() => p3(good)));
io.println(message(() => p3(flat)));
io.println(message(() => p4(Box<int[][]>(good))));
io.println(message(() => Box<int[][]>(flat)));
io.println(message(() => p5(flat)));
io.println(message(() => p6(good)));
io.println(message(() => p7(good)));
io.println(message(() => r1(flat)));
io.println(message(() => first<int[][]>(flat)));
io.println(message(func(): any { Holder h = Holder(); h.parts = [[Part()]]; return h.parts.length(); }));
io.println(message(func(): any { any h = SubHolder(); h.parts = [Part()]; return 0; }));
io.println(message(func(): any { int[][] g = [[1]]; any a = g; a.push([2]); return g; }));
io.println(message(func(): any { int[][] g = [[1]]; any a = g; a.push(3); return g; }));
io.println(message(func(): any { list<int[]> g = [[1]]; any a = g; a.push(3); return g; }));
io.println(message(func(): any { Row[] g = [[1]]; any a = g; a.push(3); return g; }));
io.println(message(func(): any { any x = {"a": [1]}; dict<string, int[][]> d = x; return d; }));
`)
	want := `ok 2
p1 expects int[][] for parameter 'g', got list (element at index 0 is int)
ok null
ok [[1], [2]]
p3 expects int[][] | string for parameter 'g', got list<int>
ok 2
Box expects list<list<int>> for parameter 'v', got list (element at index 0 is int)
p5 expects int[][] for parameter 'g', got list (element at index 0 is int)
ok 6
p7 expects int[][][] for parameter 'g', got list (element at index 0 is list)
r1 expects int[][] return, got list<int>
first expects list<list<int>> for parameter 'x', got list (element at index 0 is int)
ok 1
cannot assign list to Part[][] field SubHolder.parts (element at index 0 is Part)
ok [[1], [2]]
cannot push int to list<list<int>>
cannot push int to list<list<int>>
cannot push int to list<list<int>>
type error: cannot assign dict to dict<string, int[][]> (value for key a is list)
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParityArraySuffixAcrossModules(t *testing.T) {
	modules := map[string]string{
		"lib.gb": `module lib;
export class Part {}
export type Grid = Part[][];
export func cells(Part[][] g): int { return g.length(); }
export func part(): any { return Part(); }
`,
	}
	ev, vm := parityModuleOutputs(t, modules, `import io;
import lib;
class Part {}
func message(callable body): string {
    try { return "ok ${body()}"; } catch (Error e) { return e.message; }
}
func mine(Part[][] g): int { return g.length(); }
func theirs(lib.Grid g): int { return g.length(); }
any p = lib.part();
any grid = [[p]];
io.println(message(() => lib.cells(grid)));
io.println(message(() => theirs(grid)));
io.println(message(() => [[p]] as lib.Part[][]));
io.println(message(() => [[p]] as Part[][]));
io.println(message(() => mine([[p]])));
io.println(message(() => lib.cells([[Part()]])));
`)
	want := `ok 1
ok 1
ok [[<Part>]]
cannot cast list to list<list<Part>>: [0][0] is lib.Part, not Part
mine expects Part[][] for parameter 'g', got list (element at index 0 is list)
cells expects lib.Part[][] for parameter 'g', got list (element at index 0 is list)
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
