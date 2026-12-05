//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"geblang/internal/tmpenv"
)

func TestBuiltBinaryNeverCachesIntoAnUntrustedExtractionPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	app := buildBundledApp(t, bin, "hello", helloApp)
	probe := t.TempDir()
	runBundledApp(t, app, probe)
	name := bundleDirsIn(t, probe)[0]

	tmp := t.TempDir()
	shared := filepath.Join(tmp, name)
	writePlantedBundle(t, shared)
	if err := os.Chmod(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		cwd := t.TempDir()
		cmd := exec.Command(app)
		cmd.Dir = cwd
		cmd.Env = tmpenv.With(os.Environ(), tmp)
		if got, err := cmd.CombinedOutput(); err != nil || string(got) != "hi\n" {
			t.Fatalf("run: %v %q", err, got)
		}
		if entries, err := os.ReadDir(cwd); err != nil || len(entries) != 0 {
			t.Fatalf("working directory not left empty: %v %v", entries, err)
		}
	}
	if exists(filepath.Join(shared, cacheDirName)) {
		t.Fatal("cache written into a planted extraction dir")
	}
	if got := bundleDirsIn(t, tmp); len(got) != 1 {
		t.Fatalf("private fallback extraction left behind: %v", got)
	}
}
