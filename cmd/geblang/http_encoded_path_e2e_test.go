package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestHTTPEncodedPath_BuiltBinaryRefusesEscapingPaths(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	source := `module app;
import http;
import io;
export func main(): void {
    let s = http.listen("127.0.0.1:0", func(http.Request r): http.Response {
        return http.response(r.path + " " + r.rawPath, 200);
    });
    let origin = "http://" + http.serverAddr(s);
    for (target in ["/users/..%2Fadmin/delete", "/a%5Cb", "/users/%2E%2E/delete", "/a%252Fb", "/caf%C3%A9"]) {
        let r = http.get(origin + target);
        io.println("${r.status()} ${r.text().trim()}");
    }
    http.close(s);
}
`
	for name, content := range map[string]string{"geblang.yaml": "name: encoded_path\nversion: 0.0.0\n", "app.gb": source} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	executable := filepath.Join(dir, "encoded-path")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	// Act
	output, err := exec.Command(executable).CombinedOutput()

	// Assert
	want := "400 invalid request path\n400 invalid request path\n400 invalid request path\n200 /a%2Fb /a%252Fb\n200 /caf\u00e9 /caf%C3%A9\n"
	if err != nil || string(output) != want {
		t.Fatalf("run: %v\n%s\nwant %q", err, output, want)
	}
}
