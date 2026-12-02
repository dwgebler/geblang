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

func errorWith(diags []transpiler.Diagnostic, needle string) bool {
	for _, d := range diags {
		if d.Severity == transpiler.SeverityError && strings.Contains(d.Message, needle) {
			return true
		}
	}
	return false
}

func TestStaticFieldUnsupportedFormsDiagnose(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"decorated static": {`import io;
func mark(any f): any { return f; }
class C { @mark static int x = 1; }
io.println(C.x);`, "decorators on a static field"},
		"generic class": {`import io;
class Box<T> { static int n = 1; }
io.println(Box.n);`, "static fields on a generic class"},
		"no initializer": {`import io;
class C { static int x; }
io.println(C.x);`, "without an initializer"},
		"read before initializer": {`import io;
func six(): int { return 6; }
class C { static any early = C.late; static int late = six(); }
io.println(C.early);`, "before its initializer ran"},
		"instance access": {`import io;
class C { static int x = 1; }
C c = C();
io.println(c.x);`, "must be accessed through its class"},
		"postfix": {`import io;
class C { static int x = 1; }
C.x++;
io.println(C.x);`, "supports identifiers only"},
		"error class": {`import io;
class Oops extends Error { static int n = 1; }
io.println(1);`, "static fields on an error class"},
	}
	for name, c := range cases {
		diags, _ := transpileForDiagnostics(t, c.src)
		if !errorWith(diags, c.want) {
			t.Fatalf("%s: want diagnostic %q, got %v", name, c.want, diags)
		}
	}
}

func TestStaticFieldComputedOutsideEntryDiagnoses(t *testing.T) {
	parse := func(src string) *ast.Program {
		p := parser.New(lexer.New(src))
		prog := p.ParseProgram()
		if errs := p.Errors(); len(errs) != 0 {
			t.Fatalf("parse: %s", strings.Join(errs, "; "))
		}
		return prog
	}
	lib := parse("module lib;\nfunc six(): int { return 6; }\nexport class C { static int x = six(); }\n")
	main := parse("import io;\nfrom lib import C;\nexport func main() { io.println(C.x); }\n")
	_, diags, err := transpiler.Transpile(transpiler.Input{
		Modules: map[string]*ast.Program{"main": main, "lib": lib},
	}, transpiler.Options{EntryModule: "main", IntMode: types.IntModeFast})
	if err != nil {
		t.Fatalf("transpile: %v", err)
	}
	if !errorWith(diags, "computed static initializer outside the entry module") {
		t.Fatalf("want computed-static diagnostic, got %v", diags)
	}
}

func TestStaticFieldsLowerToAccessors(t *testing.T) {
	diags, out := transpileForDiagnostics(t, `import io;
class C { static int x = 1; static list<int> xs = [1]; }
C.x = C.x + 1;
io.println(C.xs);`)
	for _, d := range diags {
		if d.Severity == transpiler.SeverityError {
			t.Fatalf("unexpected diagnostic: %v", d)
		}
	}
	code := string(out["main/main.go"])
	for _, want := range []string{"var C__s_x int64 = 1", "C__set_x((C__get_x() + 1))", "C__declared = true", "C__set_xs(transpilert.NewList([]int64{1}))"} {
		if !strings.Contains(code, want) {
			t.Fatalf("missing %q in:\n%s", want, code)
		}
	}
}
