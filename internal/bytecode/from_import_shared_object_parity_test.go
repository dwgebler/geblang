package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFromImportDoesNotFreezeExporterObjectsOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	donor := `module lmshared;
export list<int> items = [];
export dict<string, int> d = {};
export set<int> s = {0};
export class Box { int v = 0; }
export Box box = Box();
export func bump(): void { items.push(1); d["k"] = items.length(); s.add(items.length()); box.v += 1; }
export func show(): string { return "${items} ${d} ${s} ${box.v}"; }
`
	if err := os.WriteFile(filepath.Join(dir, "lmshared.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import freeze;
from lmshared import items, d, s, box, bump, show;
bump();
bump();
io.println(show());
io.println("${items} ${d} ${s} ${box.v}");
io.println("${freeze.isFrozen(items)} ${freeze.isFrozen(d)} ${freeze.isFrozen(s)}");
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "[1, 1] {\"k\": 2} set{0, 1, 2} 2\n[1, 1] {\"k\": 2} set{0, 1, 2} 2\nfalse false false\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
