package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestHTTPMethodRequestHandler_BuiltBinaryAndCacheGiveRequest(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: method_handler\nversion: 0.0.0\n",
		"handlers.gb": `module handlers;
export class RemoteH {
    func ok(Request req): any { return "remote ${typeof(req)} ${req.path}"; }
}
`,
		"app.gb": `module app;
import http;
import io;
import handlers;
class H {
    func ok(Request req): any { return "local ${typeof(req)} ${req.path}"; }
}
func probe(callable handler): void {
    let s = http.listen("127.0.0.1:0", handler);
    io.println(http.get("http://" + http.serverAddr(s) + "/p").text());
    http.close(s);
}
export func main(): void {
    probe(H().ok);
    probe(handlers.RemoteH().ok);
}
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	executable := filepath.Join(dir, "method-handler")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	want := "local Request /p\nremote Request /p\n"

	// Act
	built, builtErr := exec.Command(executable).CombinedOutput()
	var runs [2]string
	for i := range runs {
		run := exec.Command(bin, "-m", "app")
		run.Dir = dir
		output, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("run %d: %v\n%s", i, err, output)
		}
		runs[i] = string(output)
	}

	// Assert
	if builtErr != nil || string(built) != want {
		t.Fatalf("built binary: %v\n%s\nwant %q", builtErr, built, want)
	}
	if runs[0] != want || runs[1] != want {
		t.Fatalf("fresh run %q\ncached run %q\nwant %q", runs[0], runs[1], want)
	}
}
