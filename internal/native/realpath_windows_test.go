//go:build windows

package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRealPath_ResolvesJunctionsLikeSymlinks(t *testing.T) {
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	root := filepath.Join(base, "root")
	for _, dir := range []string{outside, root} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(root, "leak")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, outside).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v\n%s", err, out)
	}
	wantDir, err := RealPath(outside)
	if err != nil {
		t.Fatal(err)
	}

	gotDir, dirErr := RealPath(junction)
	gotFile, fileErr := RealPath(filepath.Join(junction, "secret.txt"))

	if dirErr != nil || !strings.EqualFold(gotDir, wantDir) {
		t.Errorf("RealPath(junction) = %q, %v; want %q", gotDir, dirErr, wantDir)
	}
	if fileErr != nil || !strings.EqualFold(gotFile, filepath.Join(wantDir, "secret.txt")) {
		t.Errorf("RealPath(junction\\secret.txt) = %q, %v", gotFile, fileErr)
	}
	if _, err := RealPath(filepath.Join(root, "missing.txt")); !os.IsNotExist(err) {
		t.Errorf("RealPath(missing) error = %v, want not-exist", err)
	}
}
