package check

import (
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/modules"
)

func importedModulesFor(t *testing.T, dir string, files ...string) []Diagnostic {
	t.Helper()
	walk := NewImportedModules(func(file string) Options {
		return Options{Resolver: modules.NewResolver([]string{filepath.Dir(file)}), CrossModule: true}
	})
	for _, name := range files {
		path := filepath.Join(dir, name)
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		program, _ := Source(path, string(source), Options{})
		walk.AddChecked(path, program)
	}
	return walk.Diagnostics()
}

func TestImportedModulesReportsDonorErrorsOnce(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "shared.gb", "module shared;\nexport class A extends B {}\nexport class B extends A {}\n")
	writeModule(t, dir, "a.gb", "import shared;\n")
	writeModule(t, dir, "b.gb", "import shared;\n")
	diags := importedModulesFor(t, dir, "a.gb", "b.gb")
	if len(diags) != 1 || filepath.Base(diags[0].File) != "shared.gb" || diags[0].Line != 2 || diags[0].Message != "inheritance cycle: A -> B -> A" {
		t.Fatalf("expected one inheritance cycle in shared.gb, got %+v", diags)
	}
}

func TestImportedModulesReportsCycleAndSkipsStdlib(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "ca.gb", "module ca;\nimport io;\nimport cb;\nexport let x = 1;\n")
	writeModule(t, dir, "cb.gb", "module cb;\nfrom ca import x;\n")
	writeModule(t, dir, "self.gb", "module self;\nimport self;\n")
	writeModule(t, dir, "main.gb", "import ca;\nimport self;\nimport strings;\n")
	diags := importedModulesFor(t, dir, "main.gb")
	got := map[string]bool{}
	for _, d := range diags {
		if d.Rule == "import" {
			got[filepath.Base(d.File)+":"+d.Message] = true
		}
	}
	for _, want := range []string{"cb.gb:circular import detected for ca (ca -> cb -> ca)", "self.gb:circular import detected for self (self -> self)"} {
		if !got[want] {
			t.Fatalf("missing %q in %+v", want, diags)
		}
	}
	if len(got) != 2 {
		t.Fatalf("expected exactly two cycles, got %+v", diags)
	}
}
