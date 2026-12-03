package check

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func TestImportedModulesChecksNestedImports(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "bad.gb", "module bad;\nexport func g(): int { return 2 +; }\n")
	writeModule(t, dir, "sem.gb", "module sem;\nexport func f(): int { return \"x\"; }\n")
	writeModule(t, dir, "fn.gb", "func f(): void { import bad; }\n")
	writeModule(t, dir, "method.gb", "class C {\n    func m(): void { import bad; }\n}\n")
	writeModule(t, dir, "closure.gb", "let f = func(): void { try { import bad; } catch (any e) {} };\n")
	writeModule(t, dir, "deep.gb", "func f(int n): void {\n    if (n > 0) {\n        for (x in [1]) { from sem import f; }\n    }\n}\n")
	writeModule(t, dir, "missing.gb", "func f(): void { try { import not_here; } catch (any e) {} }\n")
	for name, want := range map[string]string{
		"fn.gb":      "bad.gb:2:34:expected expression, got ;",
		"method.gb":  "bad.gb:2:34:expected expression, got ;",
		"closure.gb": "bad.gb:2:34:expected expression, got ;",
		"deep.gb":    "sem.gb:2:31:cannot return string from f returning int",
	} {
		diags := importedModulesFor(t, dir, name)
		if len(diags) == 0 {
			t.Fatalf("%s: nested import of a broken module passed", name)
		}
		d := diags[0]
		if got := fmt.Sprintf("%s:%d:%d:%s", filepath.Base(d.File), d.Line, d.Column, d.Message); got != want {
			t.Fatalf("%s: got %q, want %q", name, got, want)
		}
	}
	if diags := importedModulesFor(t, dir, "missing.gb"); len(diags) != 0 {
		t.Fatalf("a guarded import of a missing module was reported: %+v", diags)
	}
}

func TestNestedImportsDoNotCloseCycles(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "la.gb", "module la;\nimport lb;\nexport func a(): int { return lb.b(); }\n")
	writeModule(t, dir, "lb.gb", "module lb;\nexport func b(): int { import la; return 1; }\n")
	writeModule(t, dir, "main.gb", "import la;\n")
	if diags := importedModulesFor(t, dir, "main.gb"); len(diags) != 0 {
		t.Fatalf("a lazy back-import was reported: %+v", diags)
	}
}

func TestBrokenImportReportsParseErrorsWithoutKnockOnErrors(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "pb.gb", "module pb;\nexport class Base { int n = 1; }\nexport interface Shape { func area(): int; }\nexport func run(func(): void body): void { body(); }\nexport func ok(int x): int { return x; }\n")
	main := "import io;\nimport pb;\nfrom pb import ok;\nclass K extends pb.Base implements pb.Shape { func area(): int { return 1; } }\npb.Base b = pb.Base();\npb.run(() => 1);\nio.println(b.n + ok(\"s\") + pb.missing());\nio.println(K() instanceof pb.Shape);\n"
	path := filepath.Join(dir, "main.gb")
	if err := os.WriteFile(path, []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	program, diags := Source(path, main, opts)
	for _, d := range diags {
		if d.Severity == SeverityError {
			t.Fatalf("knock-on error from a module that does not parse: %s", d)
		}
	}
	walk := NewImportedModules(func(string) Options { return opts })
	walk.AddChecked(path, program)
	imported := walk.Diagnostics()
	if len(imported) == 0 {
		t.Fatal("the parse errors of pb.gb were not reported")
	}
	for _, d := range imported {
		if d.Rule != "parse" || !strings.HasSuffix(d.File, "pb.gb") {
			t.Fatalf("want only pb.gb parse errors, got %s", d)
		}
	}
}
