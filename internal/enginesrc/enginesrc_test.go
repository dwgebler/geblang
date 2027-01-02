package enginesrc

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for name, text := range files {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func writeExecutable(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "geblang")
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAttach_AgainAndAgain_KeepsOnlyTheLastArchive(t *testing.T) {
	path := writeExecutable(t, "machine code")
	for _, archive := range []string{"a longer first archive", "second", "second"} {
		if err := Attach(path, []byte(archive)); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Read(path)
	data, _ := os.ReadFile(path)

	if err != nil || string(got) != "second" {
		t.Errorf("read %q, %v", got, err)
	}
	if string(Detach(data)) != "machine code" {
		t.Errorf("detached %q", Detach(data))
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("left files behind: %v", entries)
	}
}

func TestRead_ExecutableWithoutSource_ReportsNotAttached(t *testing.T) {
	for _, content := range []string{"", "short", "a program with no source at all"} {
		path := writeExecutable(t, content)
		if _, err := Read(path); !errors.Is(err, ErrNotAttached) {
			t.Errorf("%q: %v", content, err)
		}
		if got := Detach([]byte(content)); string(got) != content {
			t.Errorf("detached %q from %q", got, content)
		}
	}
}

func TestRead_SizeBeyondTheFile_Fails(t *testing.T) {
	path := writeExecutable(t, "x\xff\xff\xff\xff\xff\xff\xff\xff"+magic)

	if _, err := Read(path); err == nil || errors.Is(err, ErrNotAttached) {
		t.Fatalf("got %v", err)
	}
}

func TestUnpack_SameArchiveTwice_UsesOneFolder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "source")
	archive := zipOf(t, map[string]string{"go.mod": "module x", "a/b.go": "package a"})

	first, err := Unpack(context.Background(), root, archive)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Unpack(context.Background(), root, archive)

	if err != nil || first != second {
		t.Errorf("unpacked to %s, then %s, %v", first, second, err)
	}
	if text, err := os.ReadFile(filepath.Join(first, "a", "b.go")); err != nil || string(text) != "package a" {
		t.Errorf("read %q, %v", text, err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 1 {
		t.Errorf("left folders behind: %v", entries)
	}
}

func TestUnpack_NewArchive_RemovesOnlySourceUnusedForAMonth(t *testing.T) {
	root := t.TempDir()
	old := time.Now().Add(-31 * 24 * time.Hour)
	for name, used := range map[string]time.Time{"0123456789abcdef": old, "fedcba9876543210": time.Now(), "mine": old} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir, used, used); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := Unpack(context.Background(), root, zipOf(t, map[string]string{"go.mod": "module x"})); err != nil {
		t.Fatal(err)
	}

	for name, kept := range map[string]bool{"0123456789abcdef": false, "fedcba9876543210": true, "mine": true} {
		if _, err := os.Stat(filepath.Join(root, name)); (err == nil) != kept {
			t.Errorf("%s: kept %v, want %v", name, err == nil, kept)
		}
	}
}

func TestUnpack_BadArchive_LeavesNothingUsable(t *testing.T) {
	for name, archive := range map[string][]byte{
		"path outside": zipOf(t, map[string]string{"../escape.go": "package x"}),
		"not a zip":    []byte("nonsense"),
	} {
		root := filepath.Join(t.TempDir(), "source")
		if _, err := Unpack(context.Background(), root, archive); err == nil {
			t.Errorf("%s was accepted", name)
		}
		if entries, _ := os.ReadDir(root); len(entries) != 0 {
			t.Errorf("%s left %v", name, entries)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape.go")); err == nil {
			t.Errorf("%s wrote outside the folder", name)
		}
	}
}
