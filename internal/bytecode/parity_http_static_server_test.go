package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeStaticServerFixture(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "pub")
	files := map[string]string{
		filepath.Join(base, "secret.txt"):           "secret",
		filepath.Join(root, "ok.txt"):               "ok",
		filepath.Join(root, "a%41.txt"):             "percent",
		filepath.Join(root, "aA.txt"):               "decoded",
		filepath.Join(root, "a?b.txt"):              "question",
		filepath.Join(root, "sub", "my file#1.txt"): "spaced",
	}
	for p, body := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	if err := os.Symlink(filepath.Join(base, "secret.txt"), filepath.Join(root, "leak.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(base, filepath.Join(root, "up")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := os.Symlink(filepath.Join("..", "ok.txt"), filepath.Join(root, "sub", "inner.txt")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	return root
}

func TestStaticServerHandler_ConfinesPathsAndKeepsDecodedNames(t *testing.T) {
	// Arrange
	root := writeStaticServerFixture(t)
	source := `
import io;
import http.server as staticserver;

let serve = staticserver.handler("` + filepath.ToSlash(root) + `");
for (p in ["/ok.txt", "/a%41.txt", "/a?b.txt", "/sub/inner.txt", "/leak.txt", "/up/secret.txt", "/../secret.txt", "/sub/../../secret.txt"]) {
    let r = serve({"method": "GET", "path": p}) as dict<string, any>;
    let body = r["body"];
    string text = body instanceof bytes ? (body as bytes).toString() : (body as string).trim();
    io.println("${p} ${r["status"]} ${text}");
}
let listing = serve({"method": "GET", "path": "/sub/"}) as dict<string, any>;
io.println((listing["body"] as string).contains("href=\"/sub/my%20file%231.txt\""));
`

	// Act
	stdlibDir, err := filepath.Abs(filepath.Join("..", "..", "stdlib"))
	if err != nil {
		t.Fatalf("stdlib dir: %v", err)
	}
	evalOut, vmOut := parityOutputsModulesDir(t, stdlibDir, source)

	// Assert
	want := strings.Join([]string{
		"/ok.txt 200 ok",
		"/a%41.txt 200 percent",
		"/a?b.txt 200 question",
		"/sub/inner.txt 200 ok",
		"/leak.txt 404 not found",
		"/up/secret.txt 404 not found",
		"/../secret.txt 404 not found",
		"/sub/../../secret.txt 404 not found",
		"true",
	}, "\n") + "\n"
	if evalOut != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", evalOut, want)
	}
	if vmOut != evalOut {
		t.Fatalf("vm output differs:\nvm:\n%s\neval:\n%s", vmOut, evalOut)
	}
}
