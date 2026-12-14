package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoBuildIDMatchesGoTool(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	out, err := exec.Command("go", "tool", "buildid", bin).Output()
	if err != nil {
		t.Fatalf("go tool buildid: %v", err)
	}
	want := strings.TrimSpace(string(out))
	if got := goBuildID(bin); got == "" || got != want {
		t.Fatalf("goBuildID = %q, want %q", got, want)
	}
}

func TestPrefixedGoBuildID(t *testing.T) {
	head := []byte("junk\xff Go build ID: \"abc/def\"\n \xffmore")
	if got := prefixedGoBuildID(head); got != "abc/def" {
		t.Fatalf("got %q", got)
	}
	if got := prefixedGoBuildID([]byte("no id here")); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestBytecodeCacheIsKeyedByBinary(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	first := buildGeblangBinary(t, false)
	second := filepath.Join(t.TempDir(), "geblang-relinked")
	if out, err := exec.Command("go", "build", "-ldflags=-X=main.cacheIdentitySalt=1", "-o", second, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	dir := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: cache_identity\nversion: 0.0.0\n",
		"shapes.gb":    "module shapes;\nexport interface A {}\nexport interface B {}\nexport class C implements A, B {}\nexport type AB = A & B;\n",
		"app.gb":       "module app;\nimport io;\nimport shapes;\nexport func main(): void {\n    io.println(shapes.C() instanceof shapes.AB);\n}\n",
		"runner.gb":    "import app;\napp.main();\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != "true\n" {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
	}
	cacheDirs := func() []string {
		t.Helper()
		dirs, err := filepath.Glob(filepath.Join(cacheRoot, version+"-*"))
		if err != nil {
			t.Fatal(err)
		}
		return dirs
	}
	modTimes := func(cacheDir string) map[string]time.Time {
		t.Helper()
		files, err := filepath.Glob(filepath.Join(cacheDir, "*.gbc"))
		if err != nil || len(files) == 0 {
			t.Fatalf("cache files=%v, error=%v", files, err)
		}
		out := map[string]time.Time{}
		for _, file := range files {
			info, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			out[file] = info.ModTime()
		}
		return out
	}

	run(first, "run", "runner.gb")
	dirs := cacheDirs()
	if len(dirs) != 1 || !strings.HasPrefix(filepath.Base(dirs[0]), version+"-") {
		t.Fatalf("cache dirs after first run = %v", dirs)
	}
	firstDir := dirs[0]
	before := modTimes(firstDir)
	time.Sleep(20 * time.Millisecond)
	run(first, "run", "runner.gb")
	after := modTimes(firstDir)
	for file, stamp := range before {
		if !after[file].Equal(stamp) {
			t.Fatalf("same binary rewrote %s instead of hitting the cache", file)
		}
	}
	if len(after) != len(before) {
		t.Fatalf("same binary added cache files: %d -> %d", len(before), len(after))
	}

	run(second, "run", "runner.gb")
	dirs = cacheDirs()
	if len(dirs) != 2 {
		t.Fatalf("a different binary must compile into its own cache dir, got %v", dirs)
	}
	for file, stamp := range modTimes(firstDir) {
		if !before[file].Equal(stamp) {
			t.Fatalf("a different binary touched %s", file)
		}
	}

	executable := filepath.Join(dir, "cache-identity")
	build := exec.Command(first, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	clean := exec.Command(first, "cache", "clean")
	clean.Dir = dir
	if output, err := clean.CombinedOutput(); err != nil {
		t.Fatalf("cache clean: %v\n%s", err, output)
	}
	if _, err := os.Stat(cacheRoot); !os.IsNotExist(err) {
		t.Fatalf("cache clean left the cache root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".geblang-cache")); !os.IsNotExist(err) {
		t.Fatalf("a run wrote a cache in the working directory: %v", err)
	}
	for _, name := range []string{"shapes.gb", "app.gb", "runner.gb"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(executable)
	run(executable)
}
