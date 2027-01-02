package bytecode_test

import "testing"

func TestParityLoopCursor_SubclassAndFatalError(t *testing.T) {
	// Arrange
	source := `
import http;

class Pool extends db.Connection {
    func Pool(dict<string, any> options) { parent(options); }
}
let sub = Pool({"driver": "sqlite", "dsn": "file:loop_cursor_sub?mode=memory&cache=shared", "maxOpenConns": 20});
for (r in sub.query(Q)) { io.println(r["id"]); break; }
io.println(sub.stats()["inUse"]);
int seen = 0;
for (r in sub.query(Q)) { seen++; }
io.println("${seen} ${sub.stats()["inUse"]}");
sub.close();

func deep(int n): int { return 1 + deep(n + 1); }
let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    for (r in c.query(Q)) { return http.response("${deep(0)}"); }
    return http.response("none");
});
io.println(http.get("http://" + http.serverAddr(server)).status());
show("fatal error in a request");
http.close(server);
c.close();
`
	want := "1\n1\n2 1\n500\nfatal error in a request 0\n"

	// Act
	ev, vm := parityOutputsStdlib(t, loopCursorSetup+source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
