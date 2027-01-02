package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/enginesrc"
	"geblang/internal/gocompile"
)

// compiledScripts returns the programs to compare.
func compiledScripts(folder string) ([]string, error) {
	if folder == "" {
		folder = filepath.Join("testdata", "compiled")
	}
	var scripts []string
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if entry != nil && entry.IsDir() && entry.Name() == "multimodule" {
			mains, _ := filepath.Glob(filepath.Join(path, "*", "src", "main.gb"))
			scripts = append(scripts, mains...)
			return fs.SkipDir
		}
		if err == nil && filepath.Ext(path) == ".gb" {
			scripts = append(scripts, path)
		}
		return err
	})
	return scripts, err
}

// scriptOutput runs a script with the arguments in the .args file next to it, if there is one.
func scriptOutput(t *testing.T, geblang, script string) []byte {
	t.Helper()
	args := []string{script}
	if text, err := os.ReadFile(script + ".args"); err == nil {
		args = append(args, strings.Fields(string(text))...)
	}
	output, err := exec.Command(geblang, args...).CombinedOutput()
	return fmt.Appendf(output, "\n%v", err)
}

// TestCompiledCode_BehavesAsTheVM runs each script below testdata/compiled on the VM, then with its functions compiled to Go: those worth compiling, and every one.
func TestCompiledCode_BehavesAsTheVM(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping native build e2e in -short mode")
	}
	folder := os.Getenv("GEBLANG_COMPILED_SCRIPTS")
	scripts, err := compiledScripts(folder)
	if err != nil || len(scripts) == 0 {
		t.Fatalf("no scripts: %v", err)
	}
	archive, err := attachSource()
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(work, "cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(work, "cache"))
	plain := buildGeblangBinary(t, false)
	want := map[string][]byte{}
	for _, script := range scripts {
		want[script] = scriptOutput(t, plain, script)
	}
	chunks, err := gocompile.ReadChunks(work)
	if err != nil || len(chunks) == 0 || folder == "" && len(chunks) < len(scripts) {
		t.Fatalf("%d cached bytecode files for %d scripts: %v", len(chunks), len(scripts), err)
	}
	source, err := enginesrc.Unpack(context.Background(), filepath.Join(work, "source"), archive)
	if err != nil {
		t.Fatal(err)
	}
	setup := newNativeGo(false)
	tool, err := setup.locate()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []struct {
		name       string
		everywhere bool
	}{{"worthwhile", false}, {"everywhere", true}} {
		gocompile.Everywhere = mode.everywhere
		program := gocompile.Generate("compiled", "geblang/internal/compiled", chunks)
		gocompile.Everywhere = false
		if len(program.Skipped) > 0 || len(program.Files) < 2 {
			t.Fatalf("%d Go files, skipped: %v", len(program.Files), program.Skipped)
		}
		engine, err := goBuildEngine(context.Background(), tool, source, hostTarget(), setup, program.Files)
		if err != nil {
			t.Fatal(err)
		}
		compiled := filepath.Join(work, mode.name+executableSuffix())
		if err := os.WriteFile(compiled, engine, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, script := range scripts {
			t.Run(mode.name+"/"+filepath.ToSlash(script), func(t *testing.T) {
				got := scriptOutput(t, compiled, script)

				if !bytes.Equal(got, want[script]) {
					t.Errorf("compiled:\n%s\nVM:\n%s", got, want[script])
				}
			})
		}
	}
}
