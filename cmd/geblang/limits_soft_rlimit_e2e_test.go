package main

import (
	"os/exec"
	goruntime "runtime"
	"testing"
)

func TestKernelBackstop_KeepsALowerSoftLimit(t *testing.T) {
	if goruntime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	// Arrange
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"app.gb": `import io;
for (line in io.readText("/proc/self/limits").split("\n")) {
    if (line.startsWith("Max cpu time") || line.startsWith("Max data size")) {
        io.println(line.split(" ").filter(func(string part): bool { return part != ""; })[3]);
    }
}
`})
	cmd := exec.Command("sh", "-c", `ulimit -S -t 25; ulimit -S -d 3000000; exec "$0" "$@"`, buildGeblangBinary(t, false),
		"--restrict", "pure", "--grant", "fs", "--max-cpu", "30s", "--max-memory", "128M", "app.gb")
	cmd.Dir = dir

	// Act
	out, err := cmd.CombinedOutput()

	// Assert
	if want := "25\n3072000000\n"; err != nil || string(out) != want {
		t.Fatalf("got %q (%v), want %q", out, err, want)
	}
}
