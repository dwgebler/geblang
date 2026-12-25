package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeAnalysisModules(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{
		"depot.gb": `module depot;
export class Item { func name(): string { return "plain"; } }
export interface Mail { func subject(): string; }
export interface Box<T> { func get(): T; }
export type IntBox = Box<int>;
`,
		"deep/depot.gb": `module deep.depot;
export class Item { func name(): string { return "deep"; } func deepOnly(): int { return 7; } }
`,
		"facade.gb": `module facade;
import depot;
export type Mail = depot.Mail;
export type IntBox = depot.IntBox;
`,
		"impls.gb": `module impls;
import facade;
import depot as other;
import deep.depot as depot;
type Later = Row;
type Row = ?depot.Item;
export class Welcome implements facade.Mail { func subject(): string { return "welcome"; } }
export class Loud extends Welcome { func subject(): string { return "loud"; } }
export class Three implements facade.IntBox { func get(): int { return 3; } }
class Bad extends ValueError { func Bad(string m) { parent(m); } }
export func mk(): facade.Mail { return Welcome(); }
export func typed(): string { facade.Mail m = Loud(); other.Mail n = m; return n.subject(); }
export func many(): int { list<facade.Mail> ms = [Welcome(), Loud()]; return ms.length; }
export func box(): other.Box<int> { return Three(); }
export func deep(): int { depot.Item i = depot.Item(); any h = i; if (h instanceof depot.Item) { return h.deepOnly(); } return 0; }
export func later(): list<bool> { Later none = null; Later some = depot.Item(); return [none == null, some == null]; }
func count(int first, int ... rest): int { return first + rest.length; }
func num(int v): string { return "int"; }
func num(decimal v): string { return "decimal"; }
func fault(Error v): string { return "Error"; }
func fault(int v): string { return "int"; }
export func calls(): list<string> { int c = count(1, 2, 3); string a = num(1); string b = fault(1); string d = fault(Bad("x")); return ["${c}", a, b, d]; }
export func label<T implements facade.Mail>(T v): string { return v.subject(); }
export func again<T implements other.Mail>(T v, int n): string { if (n == 0) { return label(v); } return again(v, n - 1); }
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestParityImportedModuleUsesTypesOfItsOwnImports(t *testing.T) {
	source := `import io;
import impls;
import facade;
class Own extends impls.Welcome implements facade.Mail { func subject(): string { return "own"; } }
io.println([impls.mk().subject(), impls.typed(), impls.many(), impls.box().get()]);
io.println([impls.deep(), impls.later()]);
io.println(impls.calls());
io.println([impls.again(Own(), 2), impls.label(impls.Loud())]);
`
	want := "[\"welcome\", \"loud\", 2, 3]\n[7, [true, false]]\n[\"3\", \"int\", \"int\", \"Error\"]\n[\"own\", \"loud\"]\n"
	ev, vm := parityOutputsModulesDir(t, writeAnalysisModules(t), source)
	if ev != want || vm != want {
		t.Fatalf("want %q\nevaluator %q\nvm %q", want, ev, vm)
	}
}

func TestParityAliasThatIsAnotherModulesPathNamesTheImportedModule(t *testing.T) {
	source := `import io;
import depot as other;
import deep.depot as depot;
func name(any v): string { return match (v) { case depot.Item i => "deep ${i.deepOnly()}"; case other.Item i => i.name(); default => "?"; }; }
class Kid extends depot.Item {}
depot.Item kid = Kid();
io.println([name(kid), name(other.Item()), name(depot.Item()), name(1)]);
`
	want := "[\"deep 7\", \"plain\", \"deep 7\", \"?\"]\n"
	ev, vm := parityOutputsModulesDir(t, writeAnalysisModules(t), source)
	if ev != want || vm != want {
		t.Fatalf("want %q\nevaluator %q\nvm %q", want, ev, vm)
	}
}

func TestParityAliasesMayNameLaterAliases(t *testing.T) {
	source := `import io;
type First = Second;
type Second = Third;
type Third = ?int;
type Row = list<First>;
func show(First v): string { return v == null ? "none" : "${v}"; }
class Holder { First v; func Holder(First v) { this.v = v; } }
Row row = [1, null];
io.println([show(null), show(2), show(Holder(null).v), "${row}"]);
`
	want := "[\"none\", \"2\", \"none\", \"[1, null]\"]\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("want %q\nevaluator %q\nvm %q", want, ev, vm)
	}
}
