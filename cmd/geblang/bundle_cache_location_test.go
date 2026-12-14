package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"geblang/internal/tmpenv"
)

const cachedBundleApp = "module main;\nimport io;\nimport json;\nimport cachedhelper;\nexport func main(): int { io.println(json.stringify(cachedhelper.value())); return 0; }\n"

// cacheFiles maps each chunk under root to its modification time.
func cacheFiles(t *testing.T, root string) map[string]time.Time {
	t.Helper()
	files := map[string]time.Time{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files[path] = info.ModTime()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func runBundledFrom(t *testing.T, app, cwd, tmp string) {
	t.Helper()
	cmd := exec.Command(app)
	cmd.Dir = cwd
	cmd.Env = tmpenv.With(os.Environ(), tmp)
	if got, err := cmd.CombinedOutput(); err != nil || string(got) != "[1,2]\n" {
		t.Fatalf("run: %v %q", err, got)
	}
	if entries, err := os.ReadDir(cwd); err != nil || len(entries) != 0 {
		t.Fatalf("built binary wrote to its working directory: %v %v", entries, err)
	}
}

func TestBuiltBinaryKeepsItsBytecodeCacheInItsExtraction(t *testing.T) {
	userCache := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cachedhelper.gb"), []byte("module cachedhelper;\nexport func value(): list<int> { return [1, 2]; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "cached")
	if err := os.WriteFile(filepath.Join(dir, "main.gb"), []byte(cachedBundleApp), 0o644); err != nil {
		t.Fatal(err)
	}
	if built, err := exec.Command(bin, "build", "--entry", "main", "--out", app, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	tmp := t.TempDir()
	runBundledFrom(t, app, t.TempDir(), tmp)
	dirs := bundleDirsIn(t, tmp)
	if len(dirs) != 1 {
		t.Fatalf("want one extraction, got %v", dirs)
	}
	cacheRoot := filepath.Join(tmp, dirs[0], cacheDirName)
	first := cacheFiles(t, cacheRoot)
	if len(first) < 3 {
		t.Fatalf("want the entry, helper and launcher chunks cached in the extraction, got %v", first)
	}
	if exists(filepath.Join(tmp, cacheDirName)) {
		t.Fatal("cache written beside the extraction")
	}
	if written, _ := filepath.Glob(filepath.Join(userCache, "*", "*.gbc")); len(written) != 0 {
		t.Fatalf("built binary wrote to the per-user bytecode cache: %v", written)
	}
	time.Sleep(20 * time.Millisecond)
	runBundledFrom(t, app, t.TempDir(), tmp)
	second := cacheFiles(t, cacheRoot)
	if len(second) != len(first) {
		t.Fatalf("second run compiled again: %v then %v", first, second)
	}
	for path, mod := range first {
		if !second[path].Equal(mod) {
			t.Fatalf("second run rewrote %s instead of loading it", path)
		}
	}

	script := t.TempDir()
	if err := os.WriteFile(filepath.Join(script, "hello.gb"), []byte("import io;\nio.println(\"hi\");\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := exec.Command(bin, "run", "hello.gb")
	run.Dir = script
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("run: %v %s", err, out)
	}
	if exists(filepath.Join(script, cacheDirName)) {
		t.Fatal("geblang run cached in the working directory")
	}
	if written, _ := filepath.Glob(filepath.Join(userCache, "*", "*.gbc")); len(written) == 0 {
		t.Fatal("geblang run did not use the per-user bytecode cache")
	}
}
