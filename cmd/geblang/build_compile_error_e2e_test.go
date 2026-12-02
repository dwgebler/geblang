package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuild_StaticErrorInImportedModule_FailsWithoutBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: badbuild\nversion: 0.0.1\n",
		"baddonor.gb": `module baddonor;
export func f(): int { return "x"; }
`,
		"app.gb": `module app;
import io;
import baddonor;
export func main(list<string> args): int {
    io.println("ran ${baddonor.f()}");
    return 0;
}
`,
	})
	out := filepath.Join(dir, "badbuild")
	built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput()
	if err == nil || !strings.Contains(string(built), "baddonor") || !strings.Contains(string(built), "cannot return string from f returning int") {
		t.Fatalf("build should fail on the donor: err %v, output %s", err, built)
	}
	if strings.Contains(string(built), "warn:") {
		t.Fatalf("static error reported as a warning: %s", built)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("failed build wrote a binary: stat err %v", statErr)
	}
}

func TestBuild_CapabilityGapInImportedModule_WarnsAndBuilds(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: gapbuild\nversion: 0.0.1\n",
		"gapdonor.gb": `module gapdonor;
export func names(): any { return dir(); }
export func ok(): int { return 7; }
`,
		"app.gb": `module app;
import io;
import gapdonor;
export func main(list<string> args): int {
    io.println("ran ${gapdonor.ok()}");
    return 0;
}
`,
	})
	out := filepath.Join(dir, "gapbuild")
	built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput()
	if err != nil || !strings.Contains(string(built), "warn: compile gapdonor") {
		t.Fatalf("build should warn and succeed: err %v, output %s", err, built)
	}
	if _, statErr := os.Stat(out); statErr != nil {
		t.Fatalf("build wrote no binary: %v", statErr)
	}
}
