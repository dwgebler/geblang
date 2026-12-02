package modules

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func withProcessCache(t *testing.T) {
	t.Helper()
	processCacheEnabled.Store(true)
	t.Cleanup(func() { processCacheEnabled.Store(false) })
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProcessCacheResolvesLikeTheUncachedWalk(t *testing.T) {
	withProcessCache(t)
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "geblang.yaml"), "name: app\nsource: src\n")
	modulePath := filepath.Join(root, "src", "app", "util.gb")
	writeTestFile(t, modulePath, "module app.util;")
	for i := 0; i < 2; i++ {
		got, err := NewResolver([]string{root}).Resolve("app.util")
		if err != nil || got != modulePath {
			t.Fatalf("resolve %d: %q %v", i, got, err)
		}
	}
	if _, err := NewResolver([]string{root}).Resolve("app.missing"); err == nil {
		t.Fatal("missing module resolved")
	}
}

func TestProcessCacheDropsAResolutionWhoseFileIsGone(t *testing.T) {
	withProcessCache(t)
	first := t.TempDir()
	second := t.TempDir()
	firstPath := filepath.Join(first, "shared.gb")
	secondPath := filepath.Join(second, "shared.gb")
	writeTestFile(t, firstPath, "module shared;")
	writeTestFile(t, secondPath, "module shared;")
	resolver := func() *Resolver { return NewResolver([]string{first, second}) }
	if got, err := resolver().Resolve("shared"); err != nil || got != firstPath {
		t.Fatalf("first resolve: %q %v", got, err)
	}
	if err := os.Remove(firstPath); err != nil {
		t.Fatal(err)
	}
	if got, err := resolver().Resolve("shared"); err != nil || got != secondPath {
		t.Fatalf("after removal: %q %v", got, err)
	}
}

func TestProcessCacheKeysOnSearchPaths(t *testing.T) {
	withProcessCache(t)
	first := t.TempDir()
	second := t.TempDir()
	writeTestFile(t, filepath.Join(first, "only.gb"), "module only;")
	writeTestFile(t, filepath.Join(second, "only.gb"), "module only;")
	a, _ := NewResolver([]string{first}).Resolve("only")
	b, _ := NewResolver([]string{second}).Resolve("only")
	if a == b {
		t.Fatalf("different search paths shared a resolution: %q", a)
	}
}

func TestProcessCacheRereadsAnEditedManifest(t *testing.T) {
	withProcessCache(t)
	root := t.TempDir()
	manifestPath := filepath.Join(root, "geblang.yaml")
	writeTestFile(t, manifestPath, "name: before\n")
	if m, err := NewResolver(nil).FindManifest(root); err != nil || m == nil || m.Name != "before" {
		t.Fatalf("first load: %+v %v", m, err)
	}
	writeTestFile(t, manifestPath, "name: after-edit\n")
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(manifestPath, later, later); err != nil {
		t.Fatal(err)
	}
	if m, err := NewResolver(nil).FindManifest(root); err != nil || m == nil || m.Name != "after-edit" {
		t.Fatalf("edited manifest served stale: %+v %v", m, err)
	}
	if m, err := NewResolver(nil).FindManifest(filepath.Join(root, "sub")); err != nil || m == nil || m.Name != "after-edit" {
		t.Fatalf("ancestor lookup: %+v %v", m, err)
	}
}

func TestProcessCacheIsOffByDefault(t *testing.T) {
	if processCacheEnabled.Load() {
		t.Fatal("process cache enabled without EnableProcessCache")
	}
	root := t.TempDir()
	modulePath := filepath.Join(root, "late.gb")
	if _, err := NewResolver([]string{root}).Resolve("late"); err == nil {
		t.Fatal("resolved a module that does not exist yet")
	}
	writeTestFile(t, modulePath, "module late;")
	if got, err := NewResolver([]string{root}).Resolve("late"); err != nil || got != modulePath {
		t.Fatalf("new file not seen: %q %v", got, err)
	}
}
