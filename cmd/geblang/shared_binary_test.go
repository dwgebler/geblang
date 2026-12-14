package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"geblang/internal/tmpenv"
)

var (
	sharedBinMu  sync.Mutex
	sharedBins   = map[bool]string{}
	sharedBinDir string
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "geblang-cli-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	sharedBinDir = dir
	if err := os.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache-home")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	removeTemp, err := tmpenv.Isolate("geblang-cli-tmp-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	removeTemp()
	os.RemoveAll(dir)
	os.Exit(code)
}

// buildGeblangBinary builds the CLI under test once per race setting; tests share it read-only.
func buildGeblangBinary(t testing.TB, raceDetector bool) string {
	t.Helper()
	sharedBinMu.Lock()
	defer sharedBinMu.Unlock()
	if bin, ok := sharedBins[raceDetector]; ok {
		return bin
	}
	sub := "plain"
	args := []string{"build"}
	if raceDetector {
		sub = "race"
		args = append(args, "-race")
	}
	bin := filepath.Join(sharedBinDir, sub, "geblang")
	args = append(args, "-o", bin, ".")
	if out, err := exec.Command("go", args...).CombinedOutput(); err != nil {
		t.Fatalf("go build geblang: %v\n%s", err, out)
	}
	sharedBins[raceDetector] = bin
	return bin
}

// isolatedBytecodeCache gives this test's geblang runs their own user cache and returns its bytecode root.
func isolatedBytecodeCache(t testing.TB) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", home)
	return filepath.Join(home, "geblang", "bytecode")
}
