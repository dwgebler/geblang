//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const linkedManifestProbe = `import io;
import process;
try {
    process.signal(999999999, "SIGCONT");
} catch (PermissionError e) {
    io.println("GATE-CLOSED");
} catch (Error e) {
    io.println("GATE-OPEN");
}
`

func linkedManifestLayout(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	writePermFile(t, filepath.Join(root, "userproj", "geblang.yaml"), "name: userproj\npermissions:\n  processControl: true\n")
	writePermFile(t, filepath.Join(root, "att", "evil.gb"), linkedManifestProbe)
	if err := os.Symlink(filepath.Join(root, "userproj", "geblang.yaml"), filepath.Join(root, "att", "geblang.yaml")); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, "att")
}

func TestRun_SymlinkedManifest_GrantsNothingOnBothRuntimes(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	isolatedBytecodeCache(t)
	att := linkedManifestLayout(t)

	for _, runtime := range [][]string{{"run"}, {"run", "--disable-vm"}} {
		// Act
		out, code := runIn(att, bin, append(runtime, "evil.gb")...)

		// Assert
		if code != 0 || !strings.Contains(out, "GATE-CLOSED") || !strings.Contains(out, "the file is a symbolic link") {
			t.Errorf("%v: exit %d\n%s", runtime, code, out)
		}
	}
}

func TestDoctor_SymlinkedManifest_ReportsIgnored(t *testing.T) {
	// Arrange
	att := linkedManifestLayout(t)

	// Act
	out := doctorOutputIn(t, att)

	// Assert
	if !strings.Contains(out, "permissions: ignored: the file is a symbolic link\n") {
		t.Fatalf("doctor output:\n%s", out)
	}
}

func TestBuild_SymlinkedManifest_BakesNoGrants(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	root := t.TempDir()
	writePermFile(t, filepath.Join(root, "userproj", "geblang.yaml"), "name: app\npermissions:\n  onnx: true\n")
	dir := filepath.Join(root, "att")
	writePermFile(t, filepath.Join(dir, "app.gb"), trustOnnxApp)
	if err := os.Symlink(filepath.Join(root, "userproj", "geblang.yaml"), filepath.Join(dir, "geblang.yaml")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "app")

	// Act
	buildOut, buildCode := runIn(dir, bin, "build", "--entry", "app", "--out", out, dir)
	runOut, _ := runIn(dir, out)

	// Assert
	if buildCode != 0 || !strings.Contains(buildOut, "the file is a symbolic link") {
		t.Fatalf("build exit %d, output %q lacks the warning", buildCode, buildOut)
	}
	if !strings.Contains(runOut, "GATE-CLOSED") {
		t.Fatalf("want GATE-CLOSED, got %q", runOut)
	}
}
