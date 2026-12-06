package bcloader

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/bytecode"
)

func TestAnalysisDepsFresh(t *testing.T) {
	root, nested := t.TempDir(), t.TempDir()
	write := func(path, source string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	base := "module base;\nexport func f(int x): int { return x; }\n"
	basePath := filepath.Join(root, "base.gb")
	write(basePath, base)
	chunk := bytecode.Chunk{AnalysisDeps: []bytecode.AnalysisDep{
		{Module: "base", Path: basePath, Hash: sha256.Sum256([]byte(base))},
		{Module: "base", Dirs: []string{nested}, Path: basePath, Hash: sha256.Sum256([]byte(base))},
	}}
	if !AnalysisDepsFresh(chunk, []string{root}) {
		t.Fatal("unchanged dependencies reported stale")
	}
	write(basePath, base)
	if !AnalysisDepsFresh(chunk, []string{root}) {
		t.Fatal("rewriting identical content reported stale")
	}
	write(basePath, "module base;\nexport func f(string x): string { return x; }\n")
	if AnalysisDepsFresh(chunk, []string{root}) {
		t.Fatal("an edited dependency reported fresh")
	}
	write(basePath, base)
	write(filepath.Join(nested, "base.gb"), base)
	if AnalysisDepsFresh(chunk, []string{root}) {
		t.Fatal("a dependency now shadowed on a nested search path reported fresh")
	}
	if err := os.Remove(filepath.Join(nested, "base.gb")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(basePath); err != nil {
		t.Fatal(err)
	}
	if AnalysisDepsFresh(chunk, []string{root}) {
		t.Fatal("a deleted dependency reported fresh")
	}
}
