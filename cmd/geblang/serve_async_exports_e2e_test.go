//go:build !windows

package main

import (
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const asyncServeImports = `import async;
import http;
import io;
`

const asyncServeHandle = `
export async func handle(Request req): Response {
    await async.sleep(1);
    return http.response("ok");
}
`

const asyncServeExports = `
export async func serverOptions(): dict<string, any> {
    await async.sleep(5);
    return {"maxBodyBytes": 4};
}

export async func shutdown(): void {
    await async.sleep(50);
    io.println("async shutdown done");
}
`

const asyncServeFailingShutdown = `
export async func shutdown(): void {
    await async.sleep(5);
    throw RuntimeError("cleanup failed");
}
`

func TestServe_AsyncServerOptionsAndShutdown_AreWaitedFor(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	entryDir := t.TempDir()
	writeFile(t, filepath.Join(entryDir, "app.gb"), asyncServeImports+asyncServeHandle+asyncServeExports)
	site := t.TempDir()
	writeFile(t, filepath.Join(site, "index.gb"), asyncServeImports+asyncServeHandle)
	writeFile(t, filepath.Join(site, "_serve.gb"), asyncServeImports+asyncServeExports)
	builtEntry := filepath.Join(t.TempDir(), "app")
	builtSite := filepath.Join(t.TempDir(), "site")
	for _, build := range [][]string{
		{"build", "--serve", "--entry", "app", "--out", builtEntry, entryDir},
		{"build", "--serve", "--out", builtSite, site},
	} {
		if data, err := exec.Command(bin, build...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", build, err, data)
		}
	}
	runs := []struct {
		name string
		args []string
	}{
		{"entry vm", []string{bin, "serve", filepath.Join(entryDir, "app.gb"), "--port", "0"}},
		{"entry vm second run", []string{bin, "serve", filepath.Join(entryDir, "app.gb"), "--port", "0"}},
		{"entry evaluator", []string{bin, "serve", "--disable-vm", filepath.Join(entryDir, "app.gb"), "--port", "0"}},
		{"entry built", []string{builtEntry, "--port", "0"}},
		{"folder vm", []string{bin, "serve", site, "--port", "0"}},
		{"folder vm second run", []string{bin, "serve", site, "--port", "0"}},
		{"folder evaluator", []string{bin, "serve", "--disable-vm", site, "--port", "0"}},
		{"folder built", []string{builtSite, "--port", "0"}},
	}

	for _, run := range runs {
		t.Run(run.name, func(t *testing.T) {
			p := startServe(t, run.args[0], run.args[1:]...)
			base := "http://" + p.awaitListeners(1, 1)["http"]

			status, body, _ := fetch(t, "GET", base+"/", "")
			tooLong, _, _ := fetch(t, "POST", base+"/", "0123456789")
			code := p.terminate()

			if status != 200 || body != "ok" {
				t.Fatalf("request: %d %q", status, body)
			}
			if tooLong != http.StatusRequestEntityTooLarge {
				t.Fatalf("async serverOptions maxBodyBytes not applied: status %d", tooLong)
			}
			if code != 0 || strings.Count(p.stdout.String(), "async shutdown done") != 1 {
				t.Fatalf("exit %d, stdout %q, stderr %s", code, p.stdout.String(), p.stderrText())
			}
		})
	}
}

func TestServe_AsyncShutdownThatThrows_ExitsOneWithOneLine(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	entryDir := t.TempDir()
	writeFile(t, filepath.Join(entryDir, "app.gb"), asyncServeImports+asyncServeHandle+asyncServeFailingShutdown)
	site := t.TempDir()
	writeFile(t, filepath.Join(site, "index.gb"), asyncServeImports+asyncServeHandle)
	writeFile(t, filepath.Join(site, "_serve.gb"), asyncServeImports+asyncServeFailingShutdown)
	runs := map[string][]string{
		"entry vm":         {bin, "serve", filepath.Join(entryDir, "app.gb"), "--port", "0"},
		"entry evaluator":  {bin, "serve", "--disable-vm", filepath.Join(entryDir, "app.gb"), "--port", "0"},
		"folder vm":        {bin, "serve", site, "--port", "0"},
		"folder evaluator": {bin, "serve", "--disable-vm", site, "--port", "0"},
	}

	for name, args := range runs {
		t.Run(name, func(t *testing.T) {
			p := startServe(t, args[0], args[1:]...)
			p.awaitListeners(1, 1)

			code := p.terminate()

			stderr := p.stderrText()
			if code != 1 || !strings.Contains(stderr, "geblang serve: shutdown() failed: cleanup failed") || strings.Contains(stderr, "uncaught") {
				t.Fatalf("exit %d, stderr: %s", code, stderr)
			}
		})
	}
}
