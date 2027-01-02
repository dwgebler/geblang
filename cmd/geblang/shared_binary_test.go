package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
	for _, name := range []string{"XDG_CACHE_HOME", "LocalAppData"} {
		if err := os.Setenv(name, filepath.Join(dir, "cache-home")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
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
	env := os.Environ()
	if raceDetector {
		requireCCompiler(t)
		sub = "race"
		args = append(args, "-race")
		// The race detector needs cgo, which make test turns off.
		env = append(env, "CGO_ENABLED=1")
	}
	bin := filepath.Join(sharedBinDir, sub, "geblang")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	args = append(args, "-o", bin, ".")
	build := exec.Command("go", args...)
	build.Env = env
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build geblang: %v\n%s", err, out)
	}
	sharedBins[raceDetector] = bin
	return bin
}

func requireCCompiler(t testing.TB) {
	t.Helper()
	out, err := exec.Command("go", "env", "CC").Output()
	if err != nil {
		t.Fatalf("go env CC: %v", err)
	}
	command := strings.Fields(string(out))
	if len(command) == 0 {
		t.Skip("the race detector needs a C compiler and none is configured")
	}
	if _, err := exec.LookPath(command[0]); err != nil {
		t.Skipf("the race detector needs a C compiler: %v", err)
	}
}

// isolatedBytecodeCache gives this test's geblang runs their own user cache and returns its bytecode root.
func isolatedBytecodeCache(t testing.TB) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("LocalAppData", home)
	return filepath.Join(home, "geblang", "bytecode")
}
