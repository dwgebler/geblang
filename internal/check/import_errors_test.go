package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/parser"
)

func TestImportErrorsReportsImportedAnalysisErrors(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"sem.gb":  "module sem;\nexport func f(): int { return \"x\"; }\n",
		"mid.gb":  "module mid;\nimport deep;\nexport func h(): int { return deep.g(); }\n",
		"deep.gb": "module deep;\nexport func g(): int { int x = \"s\"; return x; }\n",
		"warn.gb": "module warn;\nexport func f(): int { int z = 0; if (z == 1) { decimal d = 1 / 0; } return 1; }\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	errorsOf := func(src string, compiled func(string, []string) bool) []string {
		p := parser.New(lexer.New(src))
		program := p.ParseProgram()
		var out []string
		for _, d := range ImportErrors(program, Options{Resolver: modules.NewResolver([]string{dir})}, compiled) {
			out = append(out, filepath.Base(d.File)+":"+d.Message)
		}
		return out
	}
	if got := errorsOf("import sem;\nimport mid;\n", nil); strings.Join(got, "|") != "sem.gb:cannot return string from f returning int|deep.gb:cannot assign string to int x" {
		t.Fatalf("got %q", got)
	}
	if got := errorsOf("import warn;\n", nil); len(got) != 0 {
		t.Fatalf("a warning-only module reported %q", got)
	}
	skipSem := func(path string, _ []string) bool { return filepath.Base(path) == "sem.gb" }
	if got := errorsOf("import sem;\n", skipSem); len(got) != 0 {
		t.Fatalf("a compiled module reported %q", got)
	}
}

func TestImportErrorsFoldsEmbedsInImportedModules(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"asset.txt": "hi",
		"good.gb":   "module good;\nexport func f(): string { return embed(\"asset.txt\"); }\n",
		"bad.gb":    "module bad;\nexport func f(): string { return embed(\"missing.txt\"); }\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	diagsOf := func(src string) []Diagnostic {
		program := parser.New(lexer.New(src)).ParseProgram()
		return ImportErrors(program, Options{Resolver: modules.NewResolver([]string{dir})}, nil)
	}
	if got := diagsOf("import good;\n"); len(got) != 0 {
		t.Fatalf("a module with a valid embed reported %+v", got)
	}
	got := diagsOf("import bad;\n")
	if len(got) != 1 || got[0].Rule != "embed" || filepath.Base(got[0].File) != "bad.gb" || !strings.Contains(got[0].Message, "missing.txt") {
		t.Fatalf("missing embed in an imported module: %+v", got)
	}
}
