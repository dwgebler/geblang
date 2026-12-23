package bytecode_test

import (
	"path/filepath"
	"testing"
)

func TestParityStaticServerHandler_DotDotPathIsNotFoundDirectAndOverHttp(t *testing.T) {
	// Arrange
	root := writeStaticServerFixture(t)
	source := `
import io;
import http;
import http.server as staticserver;

let serve = staticserver.handler("` + filepath.ToSlash(root) + `");
let paths = ["/..", "..", "/../secret.txt", "/./../secret.txt", "/sub/../../secret.txt", "/sub/.."];
for (p in paths) {
    let r = serve({"method": "GET", "path": p}) as dict<string, any>;
    io.println("direct ${p} ${r["status"]} ${(r["body"] as string).trim()}");
}
let server = http.listen("127.0.0.1:0", serve);
let origin = "http://" + http.serverAddr(server);
for (p in ["/../secret.txt", "/sub/../../secret.txt"]) {
    let r = http.get(origin + p);
    io.println("http ${p} ${r.status()} ${r.text().trim()}");
}
http.close(server);
`
	want := `direct /.. 404 not found
direct .. 404 not found
direct /../secret.txt 404 not found
direct /./../secret.txt 404 not found
direct /sub/../../secret.txt 404 not found
direct /sub/.. 404 not found
http /../secret.txt 404 not found
http /sub/../../secret.txt 404 not found
`
	stdlibDir, err := filepath.Abs(filepath.Join("..", "..", "stdlib"))
	if err != nil {
		t.Fatalf("stdlib dir: %v", err)
	}

	// Act
	eval, vm := parityOutputsModulesDir(t, stdlibDir, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
