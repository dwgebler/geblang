package parser

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
)

func TestParseProgram_ListsNestedImports(t *testing.T) {
	const source = `import a;
from b import x;
func f(): void { import c; let g = func(): void { from d import y; }; }
class K { func m(): void { if (true) { import e; } } }
string s = "${(func(): int { import f; return 1; })()}";
`
	program := New(lexer.New(source)).ParseProgram()

	top, nested := program.Imports()

	if got := importPaths(top); got != "a b" {
		t.Errorf("top level imports = %q, want %q", got, "a b")
	}
	if got := importPaths(nested); got != "c d e f" {
		t.Errorf("nested imports = %q, want %q", got, "c d e f")
	}
}

func TestParseProgram_ListsTypeParametersOfInterpolatedFunctions(t *testing.T) {
	program := New(lexer.New(`string s = "${(func(): int { func same<Item>(Item v): Item { return v; } return same(1); })()}";`)).ParseProgram()

	if names := program.TypeParameterNames(); !names["item"] || len(names) != 1 {
		t.Errorf("type parameters = %v, want item", names)
	}
}

// What the parser lists must be what a walk over the whole tree finds.
func TestParseProgram_ListsMatchTheTree(t *testing.T) {
	files := 0
	for _, dir := range []string{"../../stdlib", "../../tests"} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatal(err)
		}
		err := filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".gb") {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files++
			program := New(lexer.New(string(data))).ParseProgram()
			top, nested := program.Imports()
			walked := &ast.Program{Statements: program.Statements}
			walkedTop, walkedNested := walked.Imports()
			if importPaths(top) != importPaths(walkedTop) || importPaths(nested) != importPaths(walkedNested) {
				t.Errorf("%s: imports = %q and %q, the tree has %q and %q", path, importPaths(top), importPaths(nested), importPaths(walkedTop), importPaths(walkedNested))
			}
			names, walkedNames := program.TypeParameterNames(), walked.TypeParameterNames()
			for name := range walkedNames {
				if !names[name] {
					t.Errorf("%s: type parameter %s is not listed", path, name)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files == 0 {
		t.Fatal("no source files found")
	}
}

func importPaths(statements []ast.Statement) string {
	var out []string
	for _, stmt := range statements {
		switch s := stmt.(type) {
		case *ast.ImportStatement:
			out = append(out, strings.Join(s.Path, "."))
		case *ast.FromImportStatement:
			out = append(out, strings.Join(s.Path, "."))
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}
