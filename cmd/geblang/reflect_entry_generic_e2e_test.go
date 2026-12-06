package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const reflectEntryGenericInspector = `module inspector;
import reflect;

export func show(any target): string {
    return "${reflect.typeParameters(target)} ${reflect.parentType(target)}";
}
`

const reflectEntryGenericDecls = `
class Note {}
class Box<T> {
    ?T value = null;
}
class NoteBox extends Box<Note> {}
`

const reflectEntryGenericWant = "[\"T\"] null\n[] Box<Note>\n[] Box<Note>"

func writeReflectEntryFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestReflectGenericsOfEntryScriptClassesCachedRun covers an unnamed entry script on a fresh and a .gbc-cached run.
func TestReflectGenericsOfEntryScriptClassesCachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeReflectEntryFile(t, dir, "inspector.gb", reflectEntryGenericInspector)
	writeReflectEntryFile(t, dir, "main.gb", "import io;\nimport inspector;\n"+reflectEntryGenericDecls+
		"io.println(inspector.show(Box));\nio.println(inspector.show(NoteBox));\nio.println(inspector.show(NoteBox()));\n")
	for run := 1; run <= 2; run++ {
		cmd := exec.Command(bin, "main.gb")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %d: %v\n%s", run, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != reflectEntryGenericWant {
			t.Fatalf("run %d output = %q, want %q", run, got, reflectEntryGenericWant)
		}
	}
}

// TestReflectGenericsOfEntryModuleClassesBuiltBinary covers the bundled entry module of a geblang build binary.
func TestReflectGenericsOfEntryModuleClassesBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeReflectEntryFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeReflectEntryFile(t, dir, "inspector.gb", reflectEntryGenericInspector)
	writeReflectEntryFile(t, dir, "app.gb", "module app;\nimport io;\nimport inspector;\n"+reflectEntryGenericDecls+
		"export func main(): int {\n    io.println(inspector.show(Box));\n    io.println(inspector.show(NoteBox));\n    io.println(inspector.show(NoteBox()));\n    return 0;\n}\n")
	out := filepath.Join(dir, "out", "app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, ".")
	build.Dir = dir
	if combined, err := build.CombinedOutput(); err != nil {
		t.Fatalf("geblang build failed: %v\n%s", err, combined)
	}
	run := exec.Command(out)
	run.Dir = t.TempDir()
	combined, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("run built binary: %v\n%s", err, combined)
	}
	if got := strings.TrimSpace(string(combined)); got != reflectEntryGenericWant {
		t.Errorf("built binary output = %q, want %q", got, reflectEntryGenericWant)
	}
}
