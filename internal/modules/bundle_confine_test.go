package modules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeModule(t *testing.T, path, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("module "+name+";\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestConfineToBundle_ResolvesOnlyInsideTheBundle(t *testing.T) {
	bundle := t.TempDir()
	src := filepath.Join(bundle, "src")
	writeModule(t, filepath.Join(src, "inside.gb"), "inside")
	work := t.TempDir()
	writeModule(t, filepath.Join(work, "cwdmod.gb"), "cwdmod")
	envDir := t.TempDir()
	writeModule(t, filepath.Join(envDir, "envmod.gb"), "envmod")
	outside := t.TempDir()
	writeModule(t, filepath.Join(outside, "pathmod.gb"), "pathmod")
	dep := t.TempDir()
	writeModule(t, filepath.Join(dep, "depmod.gb"), "depmod")
	manifest := "name: app\nsource: src\ndependencies:\n  dep:\n    path: " + dep + "\n"
	if err := os.WriteFile(filepath.Join(bundle, "geblang.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	t.Setenv("GEBLANG_PATH", envDir)
	t.Cleanup(func() { bundleRoot.Store(nil) })
	resolver := NewResolver([]string{src, outside, ""})

	ConfineToBundle(bundle)
	inside, insideErr := resolver.Resolve("inside")
	var leaked []string
	for _, name := range []string{"cwdmod", "envmod", "pathmod", "depmod"} {
		if path, err := resolver.Resolve(name); err == nil {
			leaked = append(leaked, name+"="+path)
		}
	}

	if insideErr != nil || !strings.HasPrefix(inside, src) {
		t.Fatalf("inside: %q %v", inside, insideErr)
	}
	if len(leaked) > 0 {
		t.Fatalf("resolved outside the bundle: %v", leaked)
	}
}

func TestUnconfinedResolver_StillUsesWorkingDirectoryAndGeblangPath(t *testing.T) {
	work := t.TempDir()
	writeModule(t, filepath.Join(work, "cwdmod.gb"), "cwdmod")
	envDir := t.TempDir()
	writeModule(t, filepath.Join(envDir, "envmod.gb"), "envmod")
	t.Chdir(work)
	t.Setenv("GEBLANG_PATH", envDir)
	resolver := NewResolver([]string{t.TempDir()})

	_, cwdErr := resolver.Resolve("cwdmod")
	_, envErr := resolver.Resolve("envmod")

	if cwdErr != nil || envErr != nil {
		t.Fatalf("unconfined resolution: cwd %v, GEBLANG_PATH %v", cwdErr, envErr)
	}
}
