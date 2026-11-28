package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityListAliasInstanceofAndAliasSuffix(t *testing.T) {
	cases, err := os.ReadFile("../../tests/generics/list_alias_cases.gb")
	if err != nil {
		t.Fatal(err)
	}
	source := "import io;\n" + string(cases) + `
io.println(directResults());
io.println(genericResults());
io.println(aliasResults());
io.println(classResults());
`
	want := `[true, false, true, true, true, true, true, true, true, true, true, false]
[true, false, false, true, false, true, false, true, false, true, false, true, true, true, false, true, false]
[false, true, true, "rejected", 2, 2]
[true, true, false, true, true, true, false, true, false]
`
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("list alias parity:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityListAliasAcrossModules(t *testing.T) {
	dir, err := filepath.Abs("../../tests/crossmodule")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import list_alias_donor as donor;
from list_alias_donor import Ints, MaybeInt;
func localCount(donor.Ints[] rows): int { return rows.length(); }
class LocalProbe<T> extends donor.Probe<T> {
    func LocalProbe() { parent(); }
    func ownRows(any value): bool { return value instanceof T[]; }
}
any flat = [1];
any rows = [[1]];
let probe = LocalProbe<int>();
io.println([rows instanceof Ints[], flat instanceof Ints[], rows instanceof donor.Ints[], [1, null] instanceof MaybeInt[]]);
io.println([donor.isType<int[]>([1]), donor.arrayOf<int[]>([[1]]), donor.arrayOf<int[]>([1])]);
io.println([probe.holdsRows([1]), probe.holdsRows(["a"]), probe.ownRows([1]), donor.Probe<int[]>().holdsRows([[1]])]);
io.println([localCount(rows), donor.countRows(rows)]);
try { localCount(flat); } catch (TypeError e) { io.println(e.message); }
any cells = [donor.Cell<int>(1)];
donor.Cell<string>[] emptyTyped = [];
list<donor.Cell<int>> typed = [donor.Cell<int>(2)];
io.println([cells instanceof list<donor.Cell<int>>, cells instanceof list<donor.Cell>, [donor.Cell<string>("s")] instanceof list<donor.Cell<int>>]);
io.println([emptyTyped instanceof list<donor.Cell<int>>, typed instanceof donor.Cell<int>[], typed instanceof list<donor.Cell<string>>]);
io.println([{"a": donor.Cell<int>(1)} instanceof dict<string, donor.Cell<int>>, {donor.Cell<int>(1)} instanceof set<donor.Cell<int>>]);
try { donor.countCells([donor.Cell<string>("s")] as any); } catch (TypeError e) { io.println(e.message); }
`)
	want := `[true, false, true, true]
[true, true, false]
[true, false, true, true]
[1, 1]
localCount expects list<int[]> for parameter 'rows', got list (element at index 0 is int)
[true, true, false]
[false, true, false]
[true, true]
countCells expects Cell<int>[] for parameter 'cells', got list (element at index 0 is Cell)
`
	if ev != want || vm != want {
		t.Fatalf("cross-module list alias parity:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
