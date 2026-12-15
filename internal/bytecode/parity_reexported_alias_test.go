package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityReexportedAlias_ConstructedValueFitsTheAlias(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"reexleaf.gb": `module reexleaf;
export class Widget {
    string label;
    func Widget(string label) { this.label = label; }
}
export enum Shade { Light; Dark; }
`,
		"reexfacade.gb": `module reexfacade;
import reexleaf as leaf;
from reexleaf import Widget, Shade;
export type Widget = leaf.Widget;
export type Shade = leaf.Shade;
`,
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import reexfacade as facade;
func build(string label): facade.Widget {
    return facade.Widget(label);
}
func dark(): facade.Shade {
    return facade.Shade.Dark;
}
facade.Widget typed = facade.Widget("typed");
io.println(build("built").label);
io.println(typed.label);
io.println(dark() == facade.Shade.Dark);
`)

	want := "built\ntyped\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q vm=%q want %q", ev, vm, want)
	}
}
