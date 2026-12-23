package evaluator

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindExtensionConfig_BundledConfigIgnoresManifestsOnDisk(t *testing.T) {
	work := t.TempDir()
	manifest := "name: decoy\nextensions:\n  tool:\n    command: [\"decoy\"]\n  other:\n    command: [\"decoy\"]\n"
	if err := os.WriteFile(filepath.Join(work, "geblang.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	t.Cleanup(func() { bundledExtensions.Store(nil) })
	root := t.TempDir()
	e := NewWithArgsAndModulePaths(io.Discard, nil, []string{work})

	UseBundledExtensions(root, map[string]*ExtensionConfig{"tool": {Command: []string{"bundled"}}})
	tool, toolErr := e.findExtensionConfig("tool")
	_, otherErr := e.findExtensionConfig("other")

	if toolErr != nil || tool.Command[0] != "bundled" || tool.Root != root {
		t.Fatalf("tool = %+v, %v", tool, toolErr)
	}
	if otherErr == nil || !strings.Contains(otherErr.Error(), "was bundled") {
		t.Fatalf("other err = %v, want the bundled-only error", otherErr)
	}
}

func TestFindExtensionConfig_UnbundledReadsTheProjectManifest(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "geblang.yaml"), []byte("name: app\nextensions:\n  tool:\n    command: [\"local\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := NewWithArgsAndModulePaths(io.Discard, nil, []string{work})

	cfg, err := e.findExtensionConfig("tool")

	if err != nil || cfg.Command[0] != "local" || cfg.Root != work {
		t.Fatalf("cfg = %+v, %v", cfg, err)
	}
}
