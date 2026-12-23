//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const serveOnnxGatePage = `import http;
import onnx;

export func handle(Request req): Response {
    try {
        onnx.session("/no/such/model.onnx");
        return http.response("opened");
    } catch (PermissionError e) {
        return http.response("GATE-CLOSED");
    } catch (Error e) {
        return http.response("GATE-OPEN");
    }
}
`

// servePermissionProject lays out a project whose geblang.yaml grants onnx to an entry file and to a folder of pages inside it.
func servePermissionProject(t *testing.T, manifestMode os.FileMode) string {
	t.Helper()
	dir := t.TempDir()
	writePermFile(t, filepath.Join(dir, "geblang.yaml"), "name: app\npermissions:\n  onnx: true\n")
	if err := os.Chmod(filepath.Join(dir, "geblang.yaml"), manifestMode); err != nil {
		t.Fatal(err)
	}
	writePermFile(t, filepath.Join(dir, "app.gb"), serveOnnxGatePage)
	writePermFile(t, filepath.Join(dir, "site", "index.gb"), serveOnnxGatePage)
	return dir
}

func servePermissionRuns(t *testing.T, bin, dir string) (map[string][]string, map[string]string) {
	t.Helper()
	builtEntry := filepath.Join(t.TempDir(), "app")
	builtSite := filepath.Join(t.TempDir(), "site")
	buildOutput := map[string]string{}
	for name, build := range map[string][]string{
		"entry": {"build", "--serve", "--entry", "app", "--out", builtEntry, dir},
		"site":  {"build", "--serve", "--out", builtSite, filepath.Join(dir, "site")},
	} {
		out, err := exec.Command(bin, build...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", build, err, out)
		}
		buildOutput[name] = string(out)
	}
	return map[string][]string{
		"entry vm":         {bin, "serve", filepath.Join(dir, "app.gb"), "--port", "0"},
		"entry evaluator":  {bin, "serve", "--disable-vm", filepath.Join(dir, "app.gb"), "--port", "0"},
		"entry dev":        {bin, "serve", "--dev", filepath.Join(dir, "app.gb"), "--port", "0"},
		"folder vm":        {bin, "serve", filepath.Join(dir, "site"), "--port", "0"},
		"folder evaluator": {bin, "serve", "--disable-vm", filepath.Join(dir, "site"), "--port", "0"},
		"entry built":      {builtEntry, "--port", "0"},
		"folder built":     {builtSite, "--port", "0"},
	}, buildOutput
}

func TestServe_TrustedManifestGrant_AppliesToEveryServeDriver(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := servePermissionProject(t, 0o644)
	runs, builds := servePermissionRuns(t, bin, dir)
	for name, out := range builds {
		if strings.Contains(out, "ignoring the permissions block") {
			t.Fatalf("build %s: %s", name, out)
		}
	}

	for name, args := range runs {
		t.Run(name, func(t *testing.T) {
			p := startServe(t, args[0], args[1:]...)
			base := "http://" + p.awaitListeners(1, 1)["http"]

			_, body, _ := fetch(t, "GET", base+"/", "")
			p.terminate()

			if body != "GATE-OPEN" || strings.Contains(p.stderrText(), "ignoring the permissions block") {
				t.Fatalf("body %q, stderr: %s", body, p.stderrText())
			}
		})
	}
}

func TestServe_UntrustedManifestGrant_WarnsAndStaysClosed(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := servePermissionProject(t, 0o666)
	runs, builds := servePermissionRuns(t, bin, dir)
	for name, out := range builds {
		if !strings.Contains(out, "writable by other users") {
			t.Fatalf("build %s did not warn: %s", name, out)
		}
	}

	for name, args := range runs {
		t.Run(name, func(t *testing.T) {
			p := startServe(t, args[0], args[1:]...)
			base := "http://" + p.awaitListeners(1, 1)["http"]

			_, body, _ := fetch(t, "GET", base+"/", "")
			p.terminate()

			if body != "GATE-CLOSED" {
				t.Fatalf("body %q, stderr: %s", body, p.stderrText())
			}
			if !strings.HasSuffix(name, "built") && !strings.Contains(p.stderrText(), "writable by other users") {
				t.Fatalf("no warning: %s", p.stderrText())
			}
		})
	}
}

func TestServe_Dev_ManifestGrantChanges_ApplyToTheNextGeneration(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	granted := "name: app\npermissions:\n  onnx: true\n"
	for name, runtimeFlags := range serveRuntimes {
		for label, launch := range map[string]string{"manifest only": "", "launch flag": "--allow-onnx"} {
			t.Run(name+"/"+label, func(t *testing.T) {
				// Arrange
				dir := t.TempDir()
				writePermFile(t, filepath.Join(dir, "geblang.yaml"), "name: app\n")
				writePermFile(t, filepath.Join(dir, "app.gb"), serveOnnxGatePage)
				args := append(append([]string{"serve", "--dev"}, runtimeFlags...), filepath.Join(dir, "app.gb"), "--port", "0")
				if launch != "" {
					args = append(args, launch)
				}
				p := startServe(t, bin, args...)
				gate := func(generation int) string {
					_, body, _ := fetch(t, "GET", "http://"+p.awaitListeners(1, generation)["http"]+"/", "")
					return body
				}
				first := gate(1)

				// Act
				writePermFile(t, filepath.Join(dir, "geblang.yaml"), granted)
				rewrite(t, filepath.Join(dir, "app.gb"), `"opened"`, `"opened."`)
				added := gate(2)
				writePermFile(t, filepath.Join(dir, "geblang.yaml"), "name: app\n")
				rewrite(t, filepath.Join(dir, "app.gb"), `"opened."`, `"opened.."`)
				removed := gate(3)
				p.terminate()

				// Assert
				want := [3]string{"GATE-CLOSED", "GATE-OPEN", "GATE-CLOSED"}
				if launch != "" {
					want = [3]string{"GATE-OPEN", "GATE-OPEN", "GATE-OPEN"}
				}
				if got := [3]string{first, added, removed}; got != want {
					t.Fatalf("gate %q, want %q\n%s", got, want, p.stderrText())
				}
			})
		}
	}
}
