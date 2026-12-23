package bundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtract_EntryLeavingTheBundle_IsRefused(t *testing.T) {
	parent := t.TempDir()
	b := bundleFrom(t, map[string][]byte{
		"src/main.gb":    []byte("func main() {}"),
		"../escaped.txt": []byte("x"),
	})

	err := b.ExtractTo(filepath.Join(parent, "extract"), nil)

	if err == nil || !strings.Contains(err.Error(), "leaves the bundle") {
		t.Fatalf("got %v, want refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(parent, "escaped.txt")); statErr == nil {
		t.Fatal("entry was written outside the extract directory")
	}
}
