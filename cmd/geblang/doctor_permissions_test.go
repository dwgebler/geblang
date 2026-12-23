package main

import (
	"bytes"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

func doctorOutputIn(t *testing.T, dir string) string {
	t.Helper()
	isolatedBytecodeCache(t)
	t.Chdir(dir)
	report, err := collectDoctorReport(func(string) (string, error) { return "/usr/bin/go", nil })
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	var out bytes.Buffer
	writeDoctorReport(&out, report)
	return out.String()
}

func doctorProject(t *testing.T, manifest string, mode os.FileMode) string {
	t.Helper()
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	writePermFile(t, filepath.Join(root, "src", "keep.gb"), "import io;\n")
	writePermFile(t, filepath.Join(root, "geblang.yaml"), manifest)
	if err := os.Chmod(filepath.Join(root, "geblang.yaml"), mode); err != nil {
		t.Fatal(err)
	}
	return root
}

const doctorManifestWithGrants = "name: app\nsource: src\npermissions:\n  onnx: true\n  ffi:\n    enabled: true\n    libraries:\n      - glob: libm.so.*\n"

func TestDoctor_InsideModuleRoot_ReportsTheGrants(t *testing.T) {
	// Arrange
	root := doctorProject(t, doctorManifestWithGrants, 0o644)

	// Act
	out := doctorOutputIn(t, filepath.Join(root, "src"))

	// Assert
	for _, want := range []string{"permissions: onnx, ffi\n", "ffi: enabled, 1 allow-list rule(s)", "glob libm.so.*"} {
		if !strings.Contains(out, want) {
			t.Fatalf("doctor output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "test permissions") {
		t.Fatalf("test permissions line should be omitted when it matches:\n%s", out)
	}
}

func TestDoctor_OutsideModuleRoots_ReportsIgnoredAndTheTestGrants(t *testing.T) {
	// Arrange
	root := doctorProject(t, doctorManifestWithGrants, 0o644)

	// Act
	out := doctorOutputIn(t, root)

	// Assert
	for _, want := range []string{
		"permissions: ignored: " + root + " is outside the project's module roots\n",
		"test permissions: onnx, ffi\n",
		"ffi: not granted",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("doctor output missing %q:\n%s", want, out)
		}
	}
}

func TestDoctor_ManifestWritableByOthers_ReportsIgnored(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("mode bits are not checked on Windows")
	}
	// Arrange
	root := doctorProject(t, doctorManifestWithGrants, 0o666)

	// Act
	out := doctorOutputIn(t, filepath.Join(root, "src"))

	// Assert
	if !strings.Contains(out, "permissions: ignored: the file is writable by other users\n") || strings.Contains(out, "allow-list rule") {
		t.Fatalf("doctor output:\n%s", out)
	}
}
