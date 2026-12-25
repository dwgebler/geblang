package typealias

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNamesOtherModule_ComparesFilesNotPathSpellings(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	t.Chdir(dir)
	for _, name := range []string{"tasks.gb", "other.gb"} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths := map[string]string{
		"tasks":     "tasks.gb",
		"pkg.tasks": filepath.Join(dir, "tasks.gb"),
		"pkg.other": filepath.Join(dir, "other.gb"),
	}
	var recorded []string
	names := NamesOtherModule(func(module string) (string, bool) {
		path, ok := paths[module]
		return path, ok
	}, func(module, _ string, _ [32]byte) { recorded = append(recorded, module) })

	// Act
	itself, other, missing := names("tasks", "pkg.tasks"), names("tasks", "pkg.other"), names("gone", "pkg.tasks")

	// Assert
	if itself || !other || missing {
		t.Fatalf("itself=%v other=%v missing=%v", itself, other, missing)
	}
	if len(recorded) != 1 || recorded[0] != "gone" {
		t.Fatalf("recorded %v", recorded)
	}
}
