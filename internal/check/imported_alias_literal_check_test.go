package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func importedAliasLiteralErrors(t *testing.T, source string) []string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"lib.gb": `module lib;
export class Part {}
export type Grid = Part[];
export type MaybeGrid = ?Grid;
export func take(Grid g): int { return g.length(); }
export func nested(list<Grid> g): int { return g.length(); }
export class Board {
    func Board(Grid cells) {}
    func add(Grid more): int { return more.length(); }
}
`,
		"relay.gb": "module relay;\nimport lib;\nexport type Grid2 = lib.Grid;\n",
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

func TestImportedAliasAcceptsLiterals(t *testing.T) {
	got := importedAliasLiteralErrors(t, `import lib;
import relay;
from lib import Grid;
func mine(lib.Grid g): int { return g.length(); }
func fromGrid(Grid g): int { return g.length(); }
func relayed(relay.Grid2 g): int { return g.length(); }
func maybe(lib.MaybeGrid g): int { return 1; }
any p = lib.Part();
mine([p]);
fromGrid([p]);
relayed([p]);
maybe([p]);
lib.take([p]);
lib.nested([[p]]);
lib.Board b = lib.Board([p]);
b.add([p]);
lib.Grid local = [p];
`)
	if len(got) != 0 {
		t.Fatalf("unexpected errors: %v", got)
	}
}

func TestImportedAliasStillRejectsMismatches(t *testing.T) {
	got := importedAliasLiteralErrors(t, `import lib;
lib.take([1]);
lib.take(5);
lib.nested([[1]]);
lib.Board(["x"]);
lib.Grid local = [1];
`)
	want := []string{
		"2:5:lib.take expects lib.Part[] for parameter 'g', got list<int>",
		"3:5:lib.take expects lib.Part[] for parameter 'g', got int",
		"4:5:lib.nested expects list<lib.Part[]> for parameter 'g', got list<list<int>>",
		"5:5:lib.Board expects lib.Part[] for parameter 'cells', got list<string>",
		"6:19:cannot use int as lib.Part element of list local",
		"6:18:cannot assign list<int> to lib.Grid local",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestImportedAliasScalarMismatchReportedByCompiler(t *testing.T) {
	got := importedAliasLiteralErrors(t, `import lib;
func mine(lib.Grid g): int { return g.length(); }
mine(5);
`)
	want := "3:1:mine expects lib.Grid for parameter 'g', got int"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %v, want %q", got, want)
	}
}
