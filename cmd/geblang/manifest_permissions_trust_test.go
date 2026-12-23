package main

import (
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

const trustOnnxApp = `module app;
import onnx;
import io;
export func main(): int {
    try { onnx.session("/no/such/model.onnx"); io.println("opened"); }
    catch (PermissionError e) { io.println("GATE-CLOSED"); }
    catch (Error e) { io.println("GATE-OPEN"); }
    return 0;
}
`

func TestBuild_ManifestWritableByOthers_BakesNoGrants(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("mode bits are not checked on Windows")
	}
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writePermFile(t, filepath.Join(dir, "geblang.yaml"), "name: app\npermissions:\n  onnx: true\n")
	if err := os.Chmod(filepath.Join(dir, "geblang.yaml"), 0o666); err != nil {
		t.Fatal(err)
	}
	writePermFile(t, filepath.Join(dir, "app.gb"), trustOnnxApp)
	out := filepath.Join(dir, "app")

	// Act
	buildOut, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput()
	if err != nil {
		t.Fatalf("geblang build: %v\n%s", err, buildOut)
	}
	runOut, _ := exec.Command(out).CombinedOutput()

	// Assert
	if !strings.Contains(string(buildOut), "writable by other users") {
		t.Fatalf("build output %q lacks the warning", buildOut)
	}
	if !strings.Contains(string(runOut), "GATE-CLOSED") {
		t.Fatalf("want GATE-CLOSED, got %q", runOut)
	}
}

func TestBuiltBinary_IgnoresAManifestAboveItsExtractionDirectory(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writePermFile(t, filepath.Join(dir, "geblang.yaml"), "name: app\n")
	writePermFile(t, filepath.Join(dir, "app.gb"), trustOnnxApp)
	out := filepath.Join(dir, "app")
	if o, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("geblang build: %v\n%s", err, o)
	}
	planted := t.TempDir()
	writePermFile(t, filepath.Join(planted, "geblang.yaml"), "name: planted\npermissions:\n  onnx: true\n")
	cmd := exec.Command(out)
	cmd.Env = append(os.Environ(), "TMPDIR="+planted, "TMP="+planted, "TEMP="+planted)

	// Act
	runOut, _ := cmd.CombinedOutput()

	// Assert
	if !strings.Contains(string(runOut), "GATE-CLOSED") {
		t.Fatalf("want GATE-CLOSED, got %q", runOut)
	}
}
