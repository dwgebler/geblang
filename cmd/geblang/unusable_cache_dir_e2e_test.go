//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type unusableCacheFixture struct {
	bin, work, cacheHome, tmp string
}

func newUnusableCacheFixture(t *testing.T) unusableCacheFixture {
	t.Helper()
	f := unusableCacheFixture{bin: buildGeblangBinary(t, false), work: t.TempDir(), cacheHome: t.TempDir(), tmp: t.TempDir()}
	if err := os.WriteFile(filepath.Join(f.work, "main.gb"), []byte("import llm;\nimport io;\nio.println(\"ok\");\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	makeShared(t, filepath.Join(f.cacheHome, "geblang"))
	return f
}

func makeShared(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
}

func (f unusableCacheFixture) run(t *testing.T, args ...string) string {
	t.Helper()
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GEBLANG_STDLIB=") && !strings.HasPrefix(e, "TMPDIR=") && !strings.HasPrefix(e, "XDG_CACHE_HOME=") {
			env = append(env, e)
		}
	}
	cmd := exec.Command(f.bin, args...)
	cmd.Dir = f.work
	cmd.Env = append(env, "XDG_CACHE_HOME="+f.cacheHome, "TMPDIR="+f.tmp)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (f unusableCacheFixture) tempEntries(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(f.tmp)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestUnusableUserCacheDir_FallsBackToPrivateTempRoot(t *testing.T) {
	// Arrange
	f := newUnusableCacheFixture(t)
	fallback := filepath.Join(f.tmp, "geblang-"+strconv.Itoa(os.Geteuid()))

	// Act
	first := f.run(t, "main.gb")
	second := f.run(t, "main.gb")
	doctor := f.run(t, "doctor")

	// Assert
	if first != "ok\n" || second != "ok\n" {
		t.Fatalf("outputs %q %q", first, second)
	}
	if got := f.tempEntries(t); len(got) != 1 || got[0] != filepath.Base(fallback) {
		t.Fatalf("temp dir holds %v, want only %s", got, filepath.Base(fallback))
	}
	if entries, _ := filepath.Glob(filepath.Join(fallback, "bytecode", "*", "*.gbc")); len(entries) == 0 {
		t.Fatal("bytecode cache not written to the temp fallback")
	}
	if !strings.Contains(doctor, "cache: "+filepath.Join(fallback, "bytecode")+" ") {
		t.Fatalf("doctor does not report the fallback cache:\n%s", doctor)
	}
}

func TestNoPrivateCacheDir_RunsWithoutLeavingTempDirsAndDoctorSaysDisabled(t *testing.T) {
	// Arrange
	f := newUnusableCacheFixture(t)
	makeShared(t, filepath.Join(f.tmp, "geblang-"+strconv.Itoa(os.Geteuid())))
	before := f.tempEntries(t)

	// Act
	first := f.run(t, "main.gb")
	second := f.run(t, "main.gb")
	doctor := f.run(t, "doctor")

	// Assert
	if first != "ok\n" || second != "ok\n" {
		t.Fatalf("outputs %q %q", first, second)
	}
	if after := f.tempEntries(t); len(after) != len(before) {
		t.Fatalf("runs left temp entries: before %v after %v", before, after)
	}
	if !strings.Contains(doctor, "cache: disabled") {
		t.Fatalf("doctor does not report the disabled cache:\n%s", doctor)
	}
}
