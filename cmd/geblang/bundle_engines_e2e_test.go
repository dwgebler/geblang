package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"geblang/internal/tmpenv"
)

// A program built twice, on different engines, finds its bytecode ready in both builds.
func TestBuiltBinary_SameProgramOnTwoEngines_UnpacksForEach(t *testing.T) {
	first := buildGeblangBinary(t, false)
	second := filepath.Join(t.TempDir(), "geblang-relinked"+executableSuffix())
	if out, err := exec.Command("go", "build", "-ldflags=-X=main.cacheIdentitySalt=1", "-o", second, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	project := writeProject(t, map[string]string{
		"geblang.yaml":  "name: twice\nversion: 0.0.0\nsource: src\n",
		"src/main.gb":   "module main;\nimport io;\nimport shapes;\nexport func main(): void { io.println(shapes.area(3)); }\n",
		"src/shapes.gb": "module shapes;\nexport func area(int n): int { return n * n; }\n",
	})
	tmp := t.TempDir()
	var apps []string
	for i, engine := range []string{first, second} {
		app := filepath.Join(project, []string{"one", "two"}[i]+executableSuffix())
		if out, code := runIn(project, first, "build", "--runtime", engine, "--entry", "main", "--out", app); code != 0 {
			t.Fatalf("build: %s", out)
		}
		apps = append(apps, app)
	}

	for _, app := range append(apps, apps...) {
		cmd := exec.Command(app)
		cmd.Dir, cmd.Env = project, tmpenv.With(os.Environ(), tmp)
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != "9\n" {
			t.Fatalf("%s: %v %q", app, err, out)
		}
	}

	unpacked, _ := filepath.Glob(filepath.Join(tmp, bundleDirPrefix+"*"))
	if len(unpacked) != 2 {
		t.Fatalf("unpacked into %v, want a folder for each engine", unpacked)
	}
	for _, dir := range unpacked {
		if engines, _ := filepath.Glob(filepath.Join(dir, cacheDirName, version+"-*")); len(engines) != 1 {
			t.Fatalf("%s holds the bytecode of %d engines: %v", dir, len(engines), engines)
		}
	}
}
