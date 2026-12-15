package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func reexportedAliasErrors(t *testing.T, source string) []string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"leaf.gb": `module leaf;
export class Widget {
    func Widget(string label) {}
}
export enum Shade { Light; Dark; }
`,
		"facade.gb": `module facade;
import leaf as leafmod;
from leaf import Widget, Shade;
export type Widget = leafmod.Widget;
export type Shade = leafmod.Shade;
`,
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	_, diags := Source(filepath.Join(dir, "main.gb"), source, opts)
	var out []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			out = append(out, strings.Join([]string{strconv.Itoa(d.Line), strconv.Itoa(d.Column), d.Message}, ":"))
		}
	}
	return out
}

func TestReexportedAlias_ConstructedValueFitsTheAlias(t *testing.T) {
	got := reexportedAliasErrors(t, `import facade;
func build(): facade.Widget { return facade.Widget("a"); }
func viaLocal(): facade.Widget {
    let w = facade.Widget("b");
    return w;
}
func dark(): facade.Shade { return facade.Shade.Dark; }
class Holder {
    facade.Widget widget;
    func Holder() { this.widget = facade.Widget("c"); }
}
facade.Widget typed = facade.Widget("d");
`)

	if len(got) != 0 {
		t.Fatalf("unexpected errors: %v", got)
	}
}

func TestReexportedAlias_StillRejectsOtherTypes(t *testing.T) {
	got := reexportedAliasErrors(t, `import facade;
class Other {}
func widget(): Other { return facade.Widget("a"); }
func shade(): Other { return facade.Shade.Dark; }
`)

	want := []string{
		"3:31:cannot return leaf.Widget from widget returning Other",
		"4:30:cannot return leaf.Shade from shade returning Other",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
