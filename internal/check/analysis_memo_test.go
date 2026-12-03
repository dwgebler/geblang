package check

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/parser"
)

func TestModuleAnalysisReusesImportCheckAnalysis(t *testing.T) {
	dir := t.TempDir()
	src := "module warn;\nexport func f(): int { int z = 0; if (z == 1) { decimal d = 1 / 0; } int y = \"s\"; return y; }\n"
	path := filepath.Join(dir, "warn.gb")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	parse := func(text string) *ast.Program {
		return parser.New(lexer.New(text)).ParseProgram()
	}
	cache := NewModuleCache()
	cache.EnableAnalysisMemo()
	opts := Options{Resolver: modules.NewResolver([]string{dir}), ModuleCache: cache}
	first := ImportErrors(parse("import warn;\n"), opts, nil)
	again := ImportErrors(parse("import warn;\n"), opts, nil)
	if len(first) != 1 || !reflect.DeepEqual(first, again) {
		t.Fatalf("import check: first %+v, again %+v", first, again)
	}
	moduleOpts := Options{Resolver: modules.NewResolver([]string{dir, dir, filepath.Join(dir, ".")}), CrossModule: true, ModuleCache: cache}
	fresh := CrossModuleAnalysis(path, parse(src), Options{Resolver: moduleOpts.Resolver, CrossModule: true})
	reused := ModuleAnalysis(path, []byte(src), parse(src), moduleOpts)
	if len(fresh) != 2 || !reflect.DeepEqual(fresh, reused) {
		t.Fatalf("reused %+v, fresh %+v", reused, fresh)
	}
	if len(cache.analyses) != 2 {
		t.Fatalf("the module analysis did not reuse the import check's: %d entries", len(cache.analyses))
	}
	reused[0].Message = "changed"
	if again := ModuleAnalysis(path, []byte(src), parse(src), moduleOpts); !reflect.DeepEqual(fresh, again) {
		t.Fatalf("memo shared a caller's slice: %+v", again)
	}
	if diags := ModuleAnalysis(path, []byte(src+"\n"), parse(src), moduleOpts); !reflect.DeepEqual(fresh, diags) {
		t.Fatalf("changed source: %+v", diags)
	}
}

func TestResolverKeyIgnoresRepeatedPaths(t *testing.T) {
	a := modules.NewResolver([]string{"x", "y", "x/", "y"})
	b := modules.NewResolver([]string{"x", "y"})
	c := modules.NewResolver([]string{"y", "x"})
	if resolverKey(a) != resolverKey(b) || resolverKey(b) == resolverKey(c) {
		t.Fatalf("keys: %q %q %q", resolverKey(a), resolverKey(b), resolverKey(c))
	}
}
