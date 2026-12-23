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

func TestSnapshotResolverMatchesTheUncachedWalk(t *testing.T) {
	root, nested, extra := t.TempDir(), t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(root, "geblang.yaml"), "name: app\nsource: src\n")
	writeTestFile(t, filepath.Join(root, "src", "app", "util.gb"), "module app.util;")
	writeTestFile(t, filepath.Join(root, "shared.gb"), "module shared;")
	writeTestFile(t, filepath.Join(nested, "shared.gb"), "module shared;")
	writeTestFile(t, filepath.Join(extra, "pkg", "init.gb"), "module pkg;")
	searches := [][]string{{root}, {nested, root}, {root, nested}, {extra, root}, {nested, extra, root, root}}
	names := []string{"app.util", "shared", "pkg", "missing", "io"}
	want := map[string]string{}
	for _, paths := range searches {
		for _, name := range names {
			got, err := NewResolver(paths).Resolve(name)
			want[joinKey(append([]string{name}, paths...))] = got + "|" + errText(err)
		}
	}
	withProcessCache(t)
	for round := 0; round < 2; round++ {
		for _, paths := range searches {
			for _, name := range names {
				got, err := NewSnapshotResolver(paths).Resolve(name)
				key := joinKey(append([]string{name}, paths...))
				if got+"|"+errText(err) != want[key] {
					t.Fatalf("round %d %s over %v: %q %v, want %s", round, name, paths, got, err, want[key])
				}
			}
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestResolvedSourceHashSharesOneHashPerFile(t *testing.T) {
	withProcessCache(t)
	root, nested := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "dep.gb")
	writeTestFile(t, path, "module dep;")
	first, sum, ok := ResolvedSourceHash([]string{root}, "dep")
	if !ok || first != path {
		t.Fatalf("first: %q %v", first, ok)
	}
	if direct, err := FileHash(path); err != nil || direct != sum {
		t.Fatalf("FileHash disagrees with ResolvedSourceHash: %v", err)
	}
	writeTestFile(t, path, "module dep; # edited")
	if _, again, ok := ResolvedSourceHash([]string{nested, root}, "dep"); !ok || again != sum {
		t.Fatal("a second search path re-read a file the process already hashed")
	}
}

func TestFileHashSeesEditsWithoutTheProcessCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dep.gb")
	writeTestFile(t, path, "module dep;")
	before, err := FileHash(path)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, "module dep; # edited")
	if after, err := FileHash(path); err != nil || after == before {
		t.Fatalf("edit not seen: %v", err)
	}
}

func TestResetProcessCache_SeesEditsMadeBeforeTheReset(t *testing.T) {
	withProcessCache(t)
	root := t.TempDir()
	path := filepath.Join(root, "dep.gb")
	writeTestFile(t, path, "module dep;")
	_, before, _ := ResolvedSourceHash([]string{root}, "dep")
	writeTestFile(t, path, "module dep; # edited")

	ResetProcessCache()

	_, after, ok := ResolvedSourceHash([]string{root}, "dep")
	direct, err := FileHash(path)
	if !ok || after == before || err != nil || direct != after {
		t.Fatalf("stale fingerprint after reset: ok %v changed %v err %v", ok, after != before, err)
	}
}
