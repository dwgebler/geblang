//go:build !windows

package modules

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"geblang/internal/version"
)

func plantStdlib(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "geblang.yaml"), []byte("name: stdlib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func embeddedStdlibName(t *testing.T) string {
	t.Helper()
	hash, err := embeddedStdlibDigest()
	if err != nil {
		t.Fatal(err)
	}
	return "stdlib-" + version.Geblang + "-" + hash[:16]
}

func isolateStdlibEnv(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("GEBLANG_STDLIB", "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("TMPDIR", tmp)
	return tmp
}

func TestDefaultStdlibPaths_StdlibInWorkingDirAncestor_IsIgnored(t *testing.T) {
	tmp := isolateStdlibEnv(t)
	planted := filepath.Join(tmp, "stdlib")
	plantStdlib(t, planted)
	work := filepath.Join(tmp, "project", "src")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)

	got := defaultStdlibPaths()

	for _, p := range got {
		if strings.HasPrefix(filepath.Clean(p), planted) {
			t.Fatalf("stdlib paths = %v, must not include the ancestor %s", got, planted)
		}
	}
}

func TestEnsureEmbeddedStdlib_SharedRootWritableByOthers_IsNotTrusted(t *testing.T) {
	tmp := isolateStdlibEnv(t)
	planted := []string{}
	for _, rootName := range []string{"geblang", "geblang-" + strconv.Itoa(os.Geteuid())} {
		root := filepath.Join(tmp, rootName)
		dir := filepath.Join(root, embeddedStdlibName(t))
		plantStdlib(t, dir)
		if err := os.Chmod(root, 0o777); err != nil {
			t.Fatal(err)
		}
		planted = append(planted, dir)
	}

	got := ensureEmbeddedStdlib()

	for _, dir := range planted {
		if got == "" || filepath.Clean(got) == dir {
			t.Fatalf("embedded stdlib = %q, want a private extraction, not %s", got, dir)
		}
	}
	if _, err := os.Stat(filepath.Join(got, "geblang.yaml")); err != nil {
		t.Fatalf("extracted stdlib missing manifest: %v", err)
	}
}

func TestExtractStdlibInto_PlantedNonPrivateDir_IsNotReturned(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	name := embeddedStdlibName(t)
	plantStdlib(t, filepath.Join(root, name))

	got := extractStdlibInto(root, name)

	if got != "" {
		t.Fatalf("extractStdlibInto = %q, want refusal of the world-writable planted dir", got)
	}
}
