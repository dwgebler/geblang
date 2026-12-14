package main

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCrossModuleTypeErrorFailsCompilePathBothBackends(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "shapes.gb"), []byte("class Circle {}\n"), 0644)
	mainPath := filepath.Join(dir, "main.gb")
	os.WriteFile(mainPath, []byte("import shapes;\nfunc area(shapes.Nope c): int { return 0; }\nlet x = 1;\n"), 0644)
	for _, mode := range [][]string{{mainPath}, {"--disable-vm", mainPath}} {
		out, err := exec.Command(bin, mode...).CombinedOutput()
		if err == nil {
			t.Fatalf("mode %v: expected failure, got success: %s", mode, out)
		}
		if !strings.Contains(string(out), "has no exported type Nope") {
			t.Fatalf("mode %v: expected qualified-type error, got: %s", mode, out)
		}
	}
}

// TestCrossModuleTypeErrorParityBothBackends asserts the diagnostic is
// identical on the VM and the evaluator (they share the analyzer), so the
// compile-time check cannot diverge across backends.
func TestCrossModuleTypeErrorParityBothBackends(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "shapes.gb"), []byte("class Circle {}\n"), 0644)
	mainPath := filepath.Join(dir, "main.gb")
	os.WriteFile(mainPath, []byte("import shapes;\nfunc area(shapes.Nope c): int { return 0; }\nlet x = 1;\n"), 0644)
	extract := func(b []byte) string {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "has no exported type") {
				return strings.TrimSpace(line)
			}
		}
		return ""
	}
	vmOut, _ := exec.Command(bin, mainPath).CombinedOutput()
	evOut, _ := exec.Command(bin, "--disable-vm", mainPath).CombinedOutput()
	vmDiag, evDiag := extract(vmOut), extract(evOut)
	if vmDiag == "" {
		t.Fatalf("no diagnostic from the VM backend: %s", vmOut)
	}
	if vmDiag != evDiag {
		t.Fatalf("diagnostic differs across backends:\nVM:   %q\neval: %q", vmDiag, evDiag)
	}
}

// TestCrossModuleAnalysisRerunsWhenImportChanges: a warm cache must not hide an error an uncached run reports after an imported module changes.
func TestCrossModuleAnalysisRerunsWhenImportChanges(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	modPath := filepath.Join(dir, "mod.gb")
	mainPath := filepath.Join(dir, "main.gb")
	os.WriteFile(modPath, []byte("export func greet(): string { return \"hi\"; }\n"), 0644)
	os.WriteFile(mainPath, []byte("import mod;\nimport io;\nfunc unused(): string { return mod.greet(); }\nio.println(\"ok\");\n"), 0644)

	cacheDir := cacheRoot
	run := func() (string, error) {
		cmd := exec.Command(bin, "main.gb")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	if out, err := run(); err != nil {
		t.Fatalf("cold run failed: %v\n%s", err, out)
	}
	os.WriteFile(modPath, []byte("export func other(): string { return \"x\"; }\n"), 0644)

	warmOut, warmErr := run()
	if warmErr == nil || !strings.Contains(warmOut, "has no export") {
		t.Fatalf("warm run after the import changed did not report the stale reference: %v\n%s", warmErr, warmOut)
	}

	os.RemoveAll(cacheDir)
	coldOut, coldErr := run()
	if coldErr == nil || coldOut != warmOut {
		t.Fatalf("uncached run disagrees with the warm run:\nwarm: %s\ncold: %s", warmOut, coldOut)
	}
}

// gbcSnapshot captures mtime + content for every .gbc in a cache dir subtree.
type gbcSnapshot map[string]struct {
	modTime int64
	content []byte
}

func snapshotGBC(root string) (gbcSnapshot, error) {
	snap := gbcSnapshot{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".gbc" {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		snap[path] = struct {
			modTime int64
			content []byte
		}{info.ModTime().UnixNano(), data}
		return nil
	})
	return snap, err
}

// TestCrossModuleWarmCacheNoRecompile asserts that a cache-hit run leaves all
// .gbc files byte-for-byte identical and with unchanged mtimes: the binary
// must not re-run the compiler or re-write the cache on a warm hit.
func TestCrossModuleWarmCacheNoRecompile(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "base.gb"), []byte(cmrBaseGb), 0644)
	os.WriteFile(filepath.Join(dir, "main.gb"), []byte(cmrMainGb), 0644)

	cacheDir := cacheRoot
	run := func(label string) {
		cmd := exec.Command(bin, "main.gb")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: run failed: %v\n%s", label, err, out)
		}
	}

	run("cold")

	before, err := snapshotGBC(cacheDir)
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	if len(before) == 0 {
		t.Fatalf("no .gbc files found after cold run in %s", cacheDir)
	}

	run("warm")

	after, err := snapshotGBC(cacheDir)
	if err != nil {
		t.Fatalf("post-warm snapshot failed: %v", err)
	}

	if len(after) != len(before) {
		t.Fatalf("warm run changed the number of .gbc files: before=%d after=%d", len(before), len(after))
	}
	for path, bsnap := range before {
		asnap, ok := after[path]
		if !ok {
			t.Errorf("warm run removed .gbc: %s", path)
			continue
		}
		if asnap.modTime != bsnap.modTime {
			t.Errorf("warm run modified .gbc mtime: %s", path)
		}
		if !bytes.Equal(asnap.content, bsnap.content) {
			t.Errorf("warm run modified .gbc content: %s", path)
		}
	}
}
