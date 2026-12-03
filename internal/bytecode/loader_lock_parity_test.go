package bytecode_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/runtime"
)

func writeLoaderLockModules(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
}

// Goroutines first-loading overlapping nested import chains each see every module loaded once and fully initialised (run under the -race gate).
func TestConcurrentNestedChainLoads(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"tail.gb": "module tail;\nlet loads = 0;\ninit { loads = loads + 1; }\nexport func v(): int { return loads * 100; }\n",
	}
	const chains, depth = 4, 6
	for c := 0; c < chains; c++ {
		for d := 0; d < depth; d++ {
			next := fmt.Sprintf("c%dm%d", c, d+1)
			if d == depth-1 {
				next = "tail"
			}
			files[fmt.Sprintf("c%dm%d.gb", c, d)] = fmt.Sprintf("module c%dm%d;\nimport %s;\nexport func v(): int { return %s.v() + 1; }\n", c, d, next, next)
		}
	}
	writeLoaderLockModules(t, dir, files)

	var out bytes.Buffer
	stateful := evaluator.NewWithArgsAndModulePaths(&out, nil, []string{dir})
	loader := newHarnessLoader(&out, stateful)
	loader.SetModulePaths([]string{dir})

	var wg sync.WaitGroup
	errs := make(chan error, chains*4)
	for g := 0; g < chains*4; g++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			name := fmt.Sprintf("c%dm0", c)
			m, err := loader.LoadModule(name, name)
			if err != nil {
				errs <- fmt.Errorf("load %s: %w", name, err)
				return
			}
			fn, ok := m.Exports["v"].(runtime.BytecodeFunction)
			if !ok {
				errs <- fmt.Errorf("%s.v is not a bytecode function", name)
				return
			}
			got, err := loader.CallModuleFunction(fn, nil, nil)
			if err != nil {
				errs <- fmt.Errorf("call %s.v: %w", name, err)
				return
			}
			if got.Inspect() != fmt.Sprint(100+depth) {
				errs <- fmt.Errorf("%s.v() = %s, want %d", name, got.Inspect(), 100+depth)
			}
		}(g % chains)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// A cycle reached through nested imports is still reported, with the same message as a top-level cycle.
func TestNestedImportCycleStillDetected(t *testing.T) {
	dir := t.TempDir()
	writeLoaderLockModules(t, dir, map[string]string{
		"ca.gb": "module ca;\nimport cb;\nexport func a(): int { return 1; }\n",
		"cb.gb": "module cb;\nimport cc;\nexport func b(): int { return 2; }\n",
		"cc.gb": "module cc;\nimport ca;\nexport func c(): int { return 3; }\n",
	})
	var out bytes.Buffer
	stateful := evaluator.NewWithArgsAndModulePaths(&out, nil, []string{dir})
	loader := newHarnessLoader(&out, stateful)
	loader.SetModulePaths([]string{dir})
	_, err := loader.LoadModule("ca", "ca")
	if err == nil || !strings.Contains(err.Error(), "circular import detected for ca") {
		t.Fatalf("expected circular import error for ca, got %v", err)
	}
	if _, err := loader.LoadModule("cb", "cb"); err == nil || !strings.Contains(err.Error(), "circular import detected for cb") {
		t.Fatalf("expected the lock to be released and cb's cycle reported, got %v", err)
	}
}
