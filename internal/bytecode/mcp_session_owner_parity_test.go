package bytecode_test

import "testing"

func TestParityMCPSessionsAnswerOnlyTheirOpener(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import json;
import mcp;

func post(string url, dict<string, any> message, dict<string, string> hdrs): http.Response {
    return http.requestWithOptions({"method": "POST", "url": url, "headers": hdrs, "body": json.stringify(message)});
}
func hdrs(string token, string sid): dict<string, string> {
    dict<string, string> out = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream", "Authorization": "Bearer ${token}"};
    if (!sid.isEmpty()) {
        out["Mcp-Session-Id"] = sid;
        out["MCP-Protocol-Version"] = "2025-11-25";
    }
    return out;
}
let srv = http.listen("127.0.0.1:0", mcp.server({"name": "owned"}).httpHandler({
    "authenticate": func(string token, dict<string, any> request): any { return token == "a" ? "alice" : (token == "b" ? "bob" : null); },
}));
string url = "http://${http.serverAddr(srv)}/mcp";
let opening = {"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-11-25", "capabilities": {}, "clientInfo": {"name": "c", "version": "1"}}};
string sid = post(url, opening, hdrs("a", "")).header("Mcp-Session-Id") ?? "";
let level = {"jsonrpc": "2.0", "id": 2, "method": "logging/setLevel", "params": {"level": "info"}};
io.println("other use: ${post(url, level, hdrs("b", sid)).status()}");
io.println("other delete: ${http.requestWithOptions({"method": "DELETE", "url": url, "headers": hdrs("b", sid)}).status()}");
io.println("owner use: ${post(url, level, hdrs("a", sid)).status()}");
io.println("owner delete: ${http.requestWithOptions({"method": "DELETE", "url": url, "headers": hdrs("a", sid)}).status()}");
http.close(srv);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "other use: 404\nother delete: 404\nowner use: 200\nowner delete: 204\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
