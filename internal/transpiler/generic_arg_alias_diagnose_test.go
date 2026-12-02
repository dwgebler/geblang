package transpiler_test

import (
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/transpiler"
	"geblang/internal/transpiler/types"
)

func transpileForDiagnostics(t *testing.T, src string) ([]transpiler.Diagnostic, map[string][]byte) {
	t.Helper()
	p := parser.New(lexer.New(src))
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) != 0 {
		t.Fatalf("parse: %s", strings.Join(errs, "; "))
	}
	out, diags, err := transpiler.Transpile(transpiler.Input{
		Modules: map[string]*ast.Program{"main": prog},
	}, transpiler.Options{EntryModule: "main", IntMode: types.IntModeFast})
	if err != nil {
		t.Fatalf("transpile: %v", err)
	}
	return diags, out.Files
}

func TestUnionAliasGenericArgumentLowersToAnyElements(t *testing.T) {
	for _, src := range []string{
		"import io;\ntype N2 = int | float;\nexport func main() {\n    list<N2> xs = [1, 2];\n    io.println(xs);\n}",
		"import io;\ntype N2 = int | float;\nexport func main() {\n    N2[] xs = [1, 2];\n    io.println(xs);\n}",
		"import io;\ntype N2 = int | float;\ntype Wrapped = list<N2>;\nexport func main() {\n    dict<string, Wrapped> xs = {\"a\": [1]};\n    io.println(xs);\n}",
	} {
		diags, out := transpileForDiagnostics(t, src)
		for _, d := range diags {
			if d.Severity == transpiler.SeverityError {
				t.Fatalf("unexpected diagnostic for\n%s\ngot: %v", src, d)
			}
		}
		found := false
		for _, code := range out {
			if strings.Contains(string(code), "[]any{") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected an []any literal for\n%s", src)
		}
	}
}

func TestScalarAliasGenericArgumentLowersWithoutDiagnostics(t *testing.T) {
	src := "import io;\ntype Id = int;\ntype Name = string;\nexport func main() {\n    list<Id> ids = [1, 2];\n    dict<Name, Id> ages = {\"a\": 1};\n    Id[] more = [3];\n    io.println(ids);\n    io.println(ages);\n    io.println(more);\n}"
	diags, out := transpileForDiagnostics(t, src)
	for _, d := range diags {
		if d.Severity == transpiler.SeverityError {
			t.Fatalf("unexpected diagnostic: %v", d)
		}
	}
	for path, code := range out {
		for _, leaked := range []string{"[]Id", "Name,", "Id]"} {
			if strings.Contains(string(code), leaked) {
				t.Fatalf("%s still names the alias (%q):\n%s", path, leaked, code)
			}
		}
	}
}
