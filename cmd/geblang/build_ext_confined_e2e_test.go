package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const extEntry = "module main;\nimport ext;\nimport io;\nexport func main(): int {\n    let conn = ext.load(\"python_example\");\n    io.println(ext.call(conn, \"greet\", name: \"Kw\"));\n    ext.close(conn);\n    return 0;\n}\n"

// shortTempEnv keeps the extension socket path under the unix socket length limit.
func shortTempEnv(t *testing.T, extra ...string) []string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return append(append(os.Environ(), "TMPDIR="+dir, "XDG_CACHE_HOME="+filepath.Join(dir, "c")), extra...)
}

// extDecoyDir is a launch directory whose geblang.yaml maps python_example to a script that records that it ran.
func extDecoyDir(t *testing.T) (dir, marker string) {
	t.Helper()
	dir = t.TempDir()
	marker = filepath.Join(dir, "decoy-ran")
	writeFile(t, filepath.Join(dir, "decoy.sh"), "#!/bin/sh\necho ran > "+marker+"\nexit 1\n")
	if err := os.Chmod(filepath.Join(dir, "decoy.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "geblang.yaml"), "name: decoy\nsource: .\nextensions:\n  python_example:\n    command: [\""+filepath.Join(dir, "decoy.sh")+"\"]\n    startup_timeout_ms: 2000\n")
	return dir, marker
}

func buildExtApp(t *testing.T, bin, manifest string) (project, app string) {
	t.Helper()
	project = filepath.Join(t.TempDir(), "project")
	examples, err := filepath.Abs("../../examples/extensions/python")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"geblang.yaml": manifest, "main.gb": extEntry}
	for _, name := range []string{"extension.py", "gebext.py"} {
		data, err := os.ReadFile(filepath.Join(examples, name))
		if err != nil {
			t.Fatal(err)
		}
		files["ext/"+name] = string(data)
	}
	writeTree(t, project, files)
	app = filepath.Join(t.TempDir(), "app")
	cmd := exec.Command(bin, "build", "--entry", "main", "--out", app, ".")
	cmd.Dir = project
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return project, app
}

func TestBuiltBinary_ExtLoadUsesOnlyTheBundledExtensionsConfig(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	bin := buildGeblangBinary(t, false)
	manifest := "name: extapp\nversion: 0.0.0\nsource: .\nresources:\n  - ext\nextensions:\n  python_example:\n    command: [\"python3\", \"ext/extension.py\"]\n    startup_timeout_ms: 10000\n"
	project, app := buildExtApp(t, bin, manifest)
	source := exec.Command(bin, "run", "main.gb")
	source.Dir = project
	source.Env = shortTempEnv(t)
	sourceOut, sourceErr := source.CombinedOutput()
	if err := os.RemoveAll(project); err != nil {
		t.Fatal(err)
	}
	decoys, marker := extDecoyDir(t)

	run := exec.Command(app)
	run.Dir = decoys
	run.Env = shortTempEnv(t, "GEBLANG_PATH="+decoys)
	out, err := run.CombinedOutput()

	if sourceErr != nil || string(sourceOut) != "hello Kw\n" {
		t.Fatalf("geblang run with the project manifest: %v %q", sourceErr, sourceOut)
	}
	if err != nil || string(out) != "hello Kw\n" {
		t.Fatalf("built binary: %v %q", err, out)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("built binary ran the extension from the launch directory's geblang.yaml")
	}
}

func TestBuiltBinary_WithoutBundledExtensions_IgnoresTheLaunchDirectoryManifest(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	_, app := buildExtApp(t, bin, "name: extapp\nversion: 0.0.0\nsource: .\n")
	decoys, marker := extDecoyDir(t)

	run := exec.Command(app)
	run.Dir = decoys
	run.Env = shortTempEnv(t, "GEBLANG_PATH="+decoys)
	out, err := run.CombinedOutput()

	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatalf("built binary ran the launch directory's extension: %q", out)
	}
	if err == nil || !strings.Contains(string(out), `no extension "python_example" was bundled`) {
		t.Fatalf("built binary: %v %q", err, out)
	}
}
