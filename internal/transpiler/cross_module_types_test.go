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

func transpileModules(t *testing.T, srcs map[string]string) ([]transpiler.Diagnostic, string) {
	t.Helper()
	progs := map[string]*ast.Program{}
	for name, src := range srcs {
		p := parser.New(lexer.New(src))
		prog := p.ParseProgram()
		if errs := p.Errors(); len(errs) != 0 {
			t.Fatalf("parse %s: %s", name, strings.Join(errs, "; "))
		}
		progs[name] = prog
	}
	out, diags, err := transpiler.Transpile(transpiler.Input{Modules: progs},
		transpiler.Options{EntryModule: "main", IntMode: types.IntModeFast})
	if err != nil {
		t.Fatalf("transpile: %v", err)
	}
	return diags, string(out.Files["main/main.go"])
}

func TestCrossModuleClassLowersToSharedType(t *testing.T) {
	diags, code := transpileModules(t, map[string]string{
		"lib":  "module lib;\nexport class Store { int n = 0; func Store(int n) { this.n = n; } static func make(): Store { return Store(2); } }\n",
		"main": "import io;\nimport lib as m;\nfrom lib import Store as S;\nexport func main() { m.Store a = m.Store(1); S b = S(3); io.println(a.n + b.n + m.Store.make().n + S.make().n); }\n",
	})
	for _, d := range diags {
		if d.Severity == transpiler.SeverityError {
			t.Fatalf("unexpected diagnostic: %v", d)
		}
	}
	for _, want := range []string{"var a *Store = NewStore(1)", "var b *Store = NewStore(3)", "Store_make_().n"} {
		if !strings.Contains(code, want) {
			t.Fatalf("missing %q in:\n%s", want, code)
		}
	}
	if strings.Contains(code, "lib_Store") {
		t.Fatalf("class call routed to a module function:\n%s", code)
	}
}

func TestCrossModuleTypeNameCollisionDiagnoses(t *testing.T) {
	diags, _ := transpileModules(t, map[string]string{
		"a":    "module a;\nexport class Item { }\n",
		"b":    "module b;\nexport interface Item { }\n",
		"main": "import a;\nimport b;\nexport func main() { }\n",
	})
	if !errorWith(diags, "type Item is declared in both a and b") {
		t.Fatalf("want collision diagnostic, got %v", diags)
	}
}

func TestCrossModuleUnknownMemberDiagnoses(t *testing.T) {
	diags, _ := transpileModules(t, map[string]string{
		"lib":  "module lib;\nexport func f(): int { return 1; }\n",
		"main": "import io;\nimport lib as m;\nexport func main() { m.Missing x = null; io.println(x); }\n",
	})
	if !errorWith(diags, "type m.Missing does not name a type declared in module lib") {
		t.Fatalf("want unknown-type diagnostic, got %v", diags)
	}
	diags, _ = transpileModules(t, map[string]string{
		"lib":  "module lib;\nexport func f(): int { return 1; }\n",
		"main": "import io;\nimport lib as m;\nexport func main() { io.println(m.g()); }\n",
	})
	if !errorWith(diags, "cannot resolve g from module m") {
		t.Fatalf("want unresolved-member diagnostic, got %v", diags)
	}
}

func TestFromImportBindingStaysInItsModule(t *testing.T) {
	diags, code := transpileModules(t, map[string]string{
		"a":    "module a;\nexport func helper(): int { return 1; }\n",
		"b":    "module b;\nfunc helper(): int { return 2; }\nexport func run(): int { return helper(); }\n",
		"main": "import io;\nimport b;\nfrom a import helper;\nexport func main() { io.println(helper() + b.run()); }\n",
	})
	for _, d := range diags {
		if d.Severity == transpiler.SeverityError {
			t.Fatalf("unexpected diagnostic: %v", d)
		}
	}
	if !strings.Contains(code, "return b_helper()") {
		t.Fatalf("module b's own helper was rebound to a's from-import:\n%s", code)
	}
}
