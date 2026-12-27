package bundle

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/modules"
)

func TestWalkProgram_ResolvesEachImportFromItsOwnFile(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{
		"calm.gb":      "import sub.user;\n",
		"clash.gb":     "import sub.user;\nfunc f(): void { import codec; }\n",
		"codec.gb":     "module codec;\n",
		"sub/codec.gb": "module sub.codec;\n",
		"sub/user.gb":  "module sub.user;\nfunc f(): void { import codec; }\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	resolver := modules.NewImportResolver(root, []string{root})
	notNative := func(string) bool { return false }

	calm, calmErr := WalkProgram("calm", filepath.Join(root, "calm.gb"), resolver, notNative)
	_, clashErr := WalkProgram("clash", filepath.Join(root, "clash.gb"), resolver, notNative)

	if calmErr != nil || calm["codec"].Path != filepath.Join(root, "sub", "codec.gb") {
		t.Fatalf("codec = %+v, %v, want the file beside its importer", calm["codec"], calmErr)
	}
	var clash *modules.ClashError
	if !errors.As(clashErr, &clash) || clash.Module != "codec" {
		t.Fatalf("got %v, want a clash over codec", clashErr)
	}
}
