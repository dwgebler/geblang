package check

import (
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/parser"
)

// The import check's parse goes to the loader once, never with embed placeholders, never for changed or broken source.
func TestImportCheckHandsItsParseToTheLoaderOnce(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"asset.txt": "hi",
		"plain.gb":  "module plain;\nexport func f(): int { return 1; }\n",
		"embeds.gb": "module embeds;\nexport func f(): string { return embed(\"asset.txt\"); }\n",
		"broken.gb": "module broken;\nexport func f(): int { return \"x\"; }\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cache := NewModuleCache()
	program := parser.New(lexer.New("import plain;\nimport embeds;\nimport broken;\n")).ParseProgram()
	ImportErrors(program, Options{Resolver: modules.NewResolver([]string{dir}), ModuleCache: cache}, nil)
	source := []byte(files["plain.gb"])
	path := filepath.Join(dir, "plain.gb")
	if _, ok := cache.TakeParsed(path, []byte("module plain;\nexport func f(): int { return 2; }\n")); ok {
		t.Fatal("handed over a parse of different source")
	}
	if _, ok := cache.TakeParsed(path, source); ok {
		t.Fatal("a rejected handover stayed available")
	}
	fresh := NewModuleCache()
	ImportErrors(program, Options{Resolver: modules.NewResolver([]string{dir}), ModuleCache: fresh}, nil)
	got, ok := fresh.TakeParsed(path, source)
	if !ok || got == nil || len(got.Statements) != 2 {
		t.Fatalf("plain module parse not handed over: %v", ok)
	}
	if _, ok := fresh.TakeParsed(path, source); ok {
		t.Fatal("a parse was handed over twice")
	}
	for _, name := range []string{"embeds.gb", "broken.gb"} {
		if _, ok := fresh.TakeParsed(filepath.Join(dir, name), []byte(files[name])); ok {
			t.Fatalf("%s parse handed over", name)
		}
	}
	var none *ModuleCache
	if _, ok := none.TakeParsed(path, source); ok {
		t.Fatal("nil cache handed over a parse")
	}
	ImportErrors(program, Options{Resolver: modules.NewResolver([]string{dir})}, nil)
}
