package bytecode_test

import (
	"strings"
	"testing"
)

func TestMcpHttpClient_MatchOnBothBackends(t *testing.T) {
	// Arrange
	source := `import http;
import io;
import mcp;
func add(int a, int b): int { return a + b; }
func work(mcp.Context ctx): string {
    ctx.progress(1, 2, "half");
    ctx.log("info", "busy");
    return "done";
}
func note(string id): string { return "note ${id}"; }
let server = mcp.server({"name": "p", "version": "1.0.0"}).tool(add).tool(work).resourceTemplate("n://{id}", note);
let srv = http.listen("127.0.0.1:0", server.httpHandler({"authenticate": func(string token, dict<string, any> r): any { return token == "k" ? token : null; }}));
string url = "http://${http.serverAddr(srv)}/mcp";
for (version in ["auto", "2025-11-25"]) {
    let c = mcp.connect({"url": url, "token": "k", "protocolVersion": version});
    io.println("${c.version} ${c.serverInfo} ${c.capabilities}");
    io.println(c.callTool("add", {"a": 1, "b": 2})["content"]);
    let r = c.callTool("work", {}, {
        "onProgress": func(dict<string, any> p): void { io.println("progress ${p}"); },
        "onLog": func(dict<string, any> m): void { io.println("log ${m}"); },
        "logLevel": "info",
    });
    io.println(r["content"]);
    io.println(c.readResource("n://\u{e9}t\u{e9}"));
    io.println(c.callTool("add", {"a": "x"})["isError"]);
    c.close();
}
http.close(srv);
`
	want := `2026-07-28 {"name": "p", "version": "1.0.0"} {"logging": {}, "tools": {}, "resources": {}}
[{"type": "text", "text": "3"}]
progress {"progressToken": "p3", "progress": 1, "total": 2, "message": "half"}
log {"level": "info", "data": "busy"}
[{"type": "text", "text": "done"}]
[{"uri": "n://ETE", "text": "note ETE"}]
true
2025-11-25 {"name": "p", "version": "1.0.0"} {"logging": {}, "tools": {}, "resources": {}}
[{"type": "text", "text": "3"}]
progress {"progressToken": "p3", "progress": 1, "total": 2, "message": "half"}
log {"level": "info", "data": "busy"}
[{"type": "text", "text": "done"}]
[{"uri": "n://ETE", "text": "note ETE"}]
true
`
	want = strings.ReplaceAll(want, "ETE", "\u00e9t\u00e9")

	// Act
	evalOut, vmOut := parityOutputsModulesDir(t, t.TempDir(), source)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q\nwant     %q", evalOut, want)
	}
}
