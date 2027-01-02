package modules

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProgram_BundledOnlyForTheStdlibsOwnFile(t *testing.T) {
	// Arrange
	stdlib, app := t.TempDir(), t.TempDir()
	for _, dir := range []string{stdlib, app} {
		if err := os.WriteFile(filepath.Join(dir, "file.gb"), []byte("module file;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GEBLANG_STDLIB", stdlib)
	tests := []struct {
		name, entry, loaded string
		want                bool
	}{
		{"the stdlib's file", "main.gb", stdlib, true},
		{"a program's file of the same name", "main.gb", app, false},
		{"an entry file that declares the same name", "file", stdlib, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			program := NewProgram(EntryImporter(test.entry, "", []string{app}))
			program.Loading(program.Entry(), "file", filepath.Join(test.loaded, "file.gb"))

			// Act
			got := program.Bundled("file")

			// Assert
			if got != test.want || program.Bundled("streams") {
				t.Fatalf("bundled = %v, want %v; an unloaded module is never bundled", got, test.want)
			}
		})
	}
}
