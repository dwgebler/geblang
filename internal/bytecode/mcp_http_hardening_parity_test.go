package bytecode_test

import "testing"

func TestMcpStreamableHttpHardening_MatchOnBothBackends(t *testing.T) {
	// Arrange
	source := `import io;
import json;
import mcp;
func add(int a, int b): int { return a + b; }
let h = mcp.server({"name": "h"}).tool(add).httpHandler({
    "maxSessions": 2,
    "authenticate": func(string token, dict<string, any> request): any { return token == "k" ? "ada" : null; },
});
func req(string method, dict<string, string> extra, dict<string, any> message): dict<string, any> {
    dict<string, string> hdrs = {"Host": "localhost:9", "Content-Type": "application/json", "Authorization": "Bearer k"};
    for (name, value in extra) {
        hdrs[name] = value;
    }
    return {"method": method, "path": "/mcp", "headers": hdrs, "body": json.stringify(message)};
}
func open(func(dict<string, any>): dict<string, any> h): string {
    let r = h(req("POST", {}, {"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-11-25", "capabilities": {}}}));
    return (r["headers"] as dict<string, any>)["Mcp-Session-Id"] as string;
}
func list(func(dict<string, any>): dict<string, any> h, string sid): any {
    return h(req("POST", {"Mcp-Session-Id": sid}, {"jsonrpc": "2.0", "id": 2, "method": "tools/list"}))["status"];
}
io.println(h(req("POST", {"Host": "evil.example:9", "Origin": "http://evil.example:9"}, {}))["status"]);
io.println(h(req("POST", {"Origin": "https://evil.example"}, {}))["status"]);
io.println(h(req("POST", {"Content-Type": "text/plain"}, {}))["status"]);
string a = open(h);
string b = open(h);
io.println(list(h, a));
string c = open(h);
io.println("${list(h, a)} ${list(h, b)} ${list(h, c)}");
io.println(h(req("DELETE", {"Mcp-Session-Id": a, "Authorization": "Bearer nope"}, {}))["status"]);
io.println(h(req("DELETE", {"Mcp-Session-Id": a}, {}))["status"]);
let get = h(req("GET", {}, {}));
io.println("${get["status"]} ${(get["headers"] as dict<string, any>)["Allow"]}");
`

	// Act
	evalOut, vmOut := parityOutputsModulesDir(t, t.TempDir(), source)

	// Assert
	want := "403\n403\n415\n200\n200 404 200\n401\n204\n405 POST, DELETE\n"
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval: %q\nvm:   %q", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output\nwant %q\ngot  %q", want, evalOut)
	}
}
