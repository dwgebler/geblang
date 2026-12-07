package check

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/parser"
)

func TestAnalysisDependenciesCoverTransitiveImports(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "pkg")
	if err := os.Mkdir(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(dir, "a.gb"):       "module a;\nimport b;\nimport io;\nexport class A extends b.B {}\n",
		filepath.Join(dir, "b.gb"):       "module b;\nimport a;\nimport pkg.c;\nexport class B {}\n",
		filepath.Join(pkg, "c.gb"):       "module pkg.c;\nfunc lazy(): void {\n    import sibling;\n}\n",
		filepath.Join(pkg, "sibling.gb"): "module sibling;\n",
	}
	for path, source := range files {
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	program := parser.New(lexer.New("import a;\n")).ParseProgram()
	deps := AnalysisDependencies(program, modules.NewResolver([]string{dir}), NewModuleCache())
	var got []string
	for _, d := range deps {
		if want := sha256.Sum256([]byte(files[d.Path])); d.Hash != want {
			t.Fatalf("%s pinned a hash other than the analysed content", d.Path)
		}
		rel, err := filepath.Rel(dir, d.Path)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, d.Module+"="+filepath.ToSlash(rel)+" dirs="+strings.Join(d.Dirs, ","))
	}
	sort.Strings(got)
	want := []string{
		"a=a.gb dirs=",
		"b=b.gb dirs=",
		"pkg.c=pkg/c.gb dirs=",
		"sibling=pkg/sibling.gb dirs=" + pkg,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("dependencies:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAnalysisDependenciesFollowAnEditedImportOnASharedCache(t *testing.T) {
	dir := t.TempDir()
	stamp := time.Now()
	write := func(name, source string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		stamp = stamp.Add(2 * time.Second)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	write("a.gb", "module a;\nimport b;\n")
	write("b.gb", "module b;\n")
	write("c.gb", "module c;\n")
	program := parser.New(lexer.New("import a;\n")).ParseProgram()
	resolver := modules.NewResolver([]string{dir})
	cache := NewModuleCache()
	modulesOf := func() string {
		var names []string
		for _, d := range AnalysisDependencies(program, resolver, cache) {
			names = append(names, d.Module)
		}
		sort.Strings(names)
		return strings.Join(names, ",")
	}
	for i := 0; i < 2; i++ {
		if got := modulesOf(); got != "a,b" {
			t.Fatalf("pass %d: %s", i, got)
		}
	}
	write("a.gb", "module a;\nimport c;\n# edited\n")
	if got := modulesOf(); got != "a,c" {
		t.Fatalf("after editing a's imports: %s", got)
	}
}
