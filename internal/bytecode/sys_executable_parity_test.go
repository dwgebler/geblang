package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSysExecutable_ReturnsRunningBinaryOnBothBackends(t *testing.T) {
	// Arrange
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	want := exe + "\n"

	// Act
	ev, vm := parityOutputs(t, "import io;\nimport sys;\nio.println(sys.executable());\n")

	// Assert
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
