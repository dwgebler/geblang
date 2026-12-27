package modules

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestImportResolver_OwnPackageComesFirst(t *testing.T) {
	root := writeTree(t, map[string]string{
		"auth/geblang.yaml":            "name: auth\nsource: src\npaths: [extra]\n",
		"auth/src/init.gb":             "",
		"auth/src/codec.gb":            "",
		"auth/src/nested/init.gb":      "",
		"auth/src/auth/both.gb":        "",
		"auth/src/both.gb":             "",
		"auth/extra/late.gb":           "",
		"auth/tests/support.gb":        "",
		"auth/tests/case_test.gb":      "",
		"unnamed/geblang.yaml":         "source: src\n",
		"unnamed/src/file.gb":          "",
		"app/geblang.yaml":             "name: app\nsource: src\n",
		"app/src/auth/init.gb":         "",
		"app/src/auth/codec.gb":        "",
		"app/src/auth/nested.gb":       "",
		"app/src/auth/both.gb":         "",
		"app/src/auth/late.gb":         "",
		"app/src/auth/appOnly.gb":      "",
		"app/src/authx/codec.gb":       "",
		"app/src/auth/tests/shared.gb": "",
	})
	app := filepath.Join(root, "app", "src")
	for _, tc := range []struct{ name, importer, module, want string }{
		{"module without the package name", "auth/src/x.gb", "auth.codec", "auth/src/codec.gb"},
		{"package itself", "auth/src/x.gb", "auth", "auth/src/init.gb"},
		{"folder module", "auth/src/x.gb", "auth.nested", "auth/src/nested/init.gb"},
		{"full dotted path before the short one", "auth/src/x.gb", "auth.both", "auth/src/auth/both.gb"},
		{"later module root", "auth/src/x.gb", "auth.late", "auth/extra/late.gb"},
		{"from the package's tests", "auth/tests/case_test.gb", "auth.codec", "auth/src/codec.gb"},
		{"test helper", "auth/tests/case_test.gb", "auth.tests.support", "auth/tests/support.gb"},
		{"nothing in the package", "auth/src/x.gb", "auth.appOnly", "app/src/auth/appOnly.gb"},
		{"other package with a longer name", "auth/src/x.gb", "authx.codec", "app/src/authx/codec.gb"},
		{"package without a name", "unnamed/src/file.gb", "auth.codec", "app/src/auth/codec.gb"},
		{"importer outside the package", "app/src/main.gb", "auth.codec", "app/src/auth/codec.gb"},
	} {
		importer := filepath.Join(root, tc.importer)

		got, err := NewImportResolver(importer, []string{filepath.Dir(importer), app}).Resolve(tc.module)

		if err != nil || got != filepath.Join(root, tc.want) {
			t.Errorf("%s: %s, %v, want %s", tc.name, got, err, tc.want)
		}
	}
}

func TestImportResolver_CachedAnswersDependOnTheImportingPackage(t *testing.T) {
	root := writeTree(t, map[string]string{
		"auth/geblang.yaml": "name: auth\n", "auth/codec.gb": "",
		"app/auth/codec.gb": "",
	})
	app := filepath.Join(root, "app")
	was := processCacheEnabled.Load()
	EnableProcessCache()
	t.Cleanup(func() { processCacheEnabled.Store(was); ResetProcessCache() })

	fromApp, errApp := NewImportResolver(app, []string{app}).Resolve("auth.codec")
	fromAuth, errAuth := NewImportResolver(filepath.Join(root, "auth"), []string{app}).Resolve("auth.codec")

	if errApp != nil || errAuth != nil || fromApp != filepath.Join(app, "auth", "codec.gb") || fromAuth != filepath.Join(root, "auth", "codec.gb") {
		t.Fatalf("app: %s %v, auth: %s %v", fromApp, errApp, fromAuth, errAuth)
	}
}

func TestImportResolver_FetchedPackageCannotImportItsOwnModuleThroughALinkOut(t *testing.T) {
	root := writeTree(t, map[string]string{
		"app/geblang.yaml":             "name: app\ndependencies:\n  auth:\n    git: https://example.invalid/auth.git\n",
		"app/vendor/auth/geblang.yaml": "name: auth\n",
		"app/vendor/auth/totp.gb":      "",
		"outside/codec.gb":             "",
	})
	pkg := filepath.Join(root, "app", "vendor", "auth")
	if err := os.Symlink(filepath.Join(root, "outside", "codec.gb"), filepath.Join(pkg, "codec.gb")); err != nil {
		t.Skip("symbolic links are not available:", err)
	}

	path, err := NewImportResolver(filepath.Join(pkg, "totp.gb"), []string{pkg, filepath.Join(root, "app")}).Resolve("auth.codec")

	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("resolved %q, %v", path, err)
	}
}

func TestProgram_OneNameKeepsOneFile(t *testing.T) {
	root := writeTree(t, map[string]string{"a/helper.gb": "", "b/helper.gb": "", "c/other.gb": ""})
	paths := func(names ...string) []string {
		out := make([]string, len(names))
		for i, name := range names {
			out[i] = filepath.Join(root, name)
		}
		return out
	}
	program := NewProgram(EntryImporter("", filepath.Join(root, "a", "main.gb"), paths("a")))
	first, err := program.Resolve(program.Entry(), "helper")
	if err != nil {
		t.Fatal(err)
	}
	program.Loading(Importer{Name: "main", Paths: paths("b")}, "same", filepath.Join(root, "a", "same.gb"))
	program.Loading(Importer{Name: "main", Paths: paths("b")}, "far", filepath.Join(root, "b", "far.gb"))
	program.Loading(Importer{Name: "main", Paths: paths("c")}, "blind", filepath.Join(root, "c", "blind.gb"))

	sameErr, farErr, blindErr := program.Check("same", "helper"), program.Check("far", "helper"), program.Check("blind", "helper")

	var clash *ClashError
	if first != filepath.Join(root, "a", "helper.gb") || sameErr != nil || blindErr != nil || !errors.As(farErr, &clash) || clash.Module != "helper" {
		t.Fatalf("first %s, same %v, far %v, blind %v", first, sameErr, farErr, blindErr)
	}
	if again := program.Check("far", "helper"); again == nil {
		t.Fatal("a repeated import of the clashing name was accepted")
	}
}

func TestImportsOf_ListsTopLevelFirstAndSeesAddedStatements(t *testing.T) {
	program := parser.New(lexer.New("func f(): void { import late; }\nimport early;\nfrom a.b import c;\n")).ParseProgram()
	before := ModuleNames(ImportsOf(program))
	program.Statements = append(program.Statements, parser.New(lexer.New("import added;\n")).ParseProgram().Statements...)

	after := ModuleNames(ImportsOf(program))

	if strings.Join(before, " ") != "early a.b late" || strings.Join(after, " ") != "early a.b added late" {
		t.Fatalf("before %v, after %v", before, after)
	}
}
