//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func cacheFolder(t *testing.T) string {
	t.Helper()
	root := filepath.Dir(isolatedBytecodeCache(t))
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

func namesIn(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return strings.Join(names, " ")
}

func TestCacheClean_RemovesOnlyStdlibCopiesOfOtherBuilds(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	root := cacheFolder(t)
	outside := t.TempDir()
	writeCheckFiles(t, outside, map[string]string{"keep.gb": "", "main.gb": "import io;\nimport strings;\nio.println(\"ran\");\n"})
	if out, code := runIn(outside, bin, "main.gb"); code != 0 || out != "ran\n" {
		t.Fatalf("exit %d %q", code, out)
	}
	own, err := filepath.Glob(filepath.Join(root, "stdlib-*"))
	if err != nil || len(own) != 1 {
		t.Fatalf("the run extracted %v, %v", own, err)
	}
	unused := []string{"stdlib-1.53.3-0123456789abcdef", "stdlib-1.54.0-fedcba9876543210"}
	kept := []string{
		"stdlib-1.53.3", "stdlib-1.53.3-0123456789abcde", "stdlib-1.53.3-0123456789abcdef0", "stdlib-1.53.3-0123456789ABCDEF",
		"stdlib-1.53-0123456789abcdef", "stdlib-tmp-123", "my-stdlib-1.53.3-0123456789abcdef", "stdlib-1.53.3-0123456789abcdef.bak", "photos",
	}
	for _, name := range append(append([]string{}, unused...), kept...) {
		writeCheckFiles(t, root, map[string]string{name + "/web/router.gb": "", name + "/geblang.yaml": ""})
	}
	writeCheckFiles(t, root, map[string]string{"stdlib-1.52.0-0123456789abcdef": "a file", "photos/stdlib-1.53.3-0123456789abcdef/a.gb": ""})
	for _, link := range []string{filepath.Join(root, "stdlib-1.51.0-0123456789abcdef"), filepath.Join(root, unused[0], "link")} {
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
	}

	// Act
	out, code := runIn(outside, bin, "cache", "clean")

	// Assert
	want := "bytecode cache cleaned\n"
	for _, name := range unused {
		want += "removed unused standard library " + filepath.Join(root, name) + "\n"
	}
	if code != 0 || out != want {
		t.Fatalf("exit %d, output %q, want %q", code, out, want)
	}
	left := append([]string{filepath.Base(own[0]), "stdlib-1.52.0-0123456789abcdef", "stdlib-1.51.0-0123456789abcdef"}, kept...)
	sort.Strings(left)
	if got := namesIn(t, root); got != strings.Join(left, " ") {
		t.Fatalf("left %s, want %v", got, left)
	}
	if got := namesIn(t, outside); got != "keep.gb main.gb" {
		t.Fatalf("a linked folder now holds %q", got)
	}
	if got := namesIn(t, filepath.Join(root, "photos", "stdlib-1.53.3-0123456789abcdef")); got != "a.gb" {
		t.Fatalf("a nested folder now holds %q", got)
	}
	if out, code := runIn(outside, bin, "main.gb"); code != 0 || out != "ran\n" {
		t.Fatalf("after cleaning: exit %d %q", code, out)
	}
}

func TestCacheClean_CacheFolderThatIsALink_IsLeftAlone(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	root := cacheFolder(t)
	target := t.TempDir()
	writeCheckFiles(t, target, map[string]string{"stdlib-1.53.3-0123456789abcdef/geblang.yaml": ""})
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, root); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", t.TempDir())

	out, code := runIn(target, bin, "cache", "clean")

	if got := namesIn(t, target); code != 0 || strings.Contains(out, "removed") || got != "stdlib-1.53.3-0123456789abcdef" {
		t.Fatalf("exit %d %q, left %q", code, out, got)
	}
}
