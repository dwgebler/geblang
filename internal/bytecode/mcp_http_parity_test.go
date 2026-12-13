package bytecode_test

import "testing"

func TestMcpStreamableHttp_MatchOnBothBackends(t *testing.T) {
	// Arrange
	source := `import http;
import io;
import json;
import mcp;
func add(int a, int b): int { return a + b; }
func who(mcp.Context ctx): string { return "${ctx.auth}"; }
func work(mcp.Context ctx): string {
    ctx.progress(1, 2);
    return "done";
}
let handler = mcp.server({"name": "h"}).tool(add).tool(who).tool(work).httpHandler({
    "authenticate": func(string token, dict<string, any> request): any { return token == "k" ? "ada" : null; },
    "resourceMetadata": {"authorization_servers": ["https://a.example"]},
});
let srv = http.listen("127.0.0.1:0", handler);
string base = "http://${http.serverAddr(srv)}";
let m = {"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": {}};
func send(string base, dict<string, any> message, dict<string, string> headers): void {
    let r = http.requestWithOptions({"method": "POST", "url": "${base}/mcp", "headers": headers, "body": json.stringify(message)});
    string body = r.text().replace(base, "BASE");
    string challenge = (r.header("WWW-Authenticate") ?? "-").replace(base, "BASE");
    io.println("${r.status()} ${r.header("Content-Type") ?? "-"} ${challenge} ${body}");
}
dict<string, string> h = {"Content-Type": "application/json", "Authorization": "Bearer k", "Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "add"};
send(base, {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "add", "arguments": {"a": 1, "b": 2}, "_meta": m}}, h);
send(base, {"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "add", "arguments": {"a": 1, "b": 2}, "_meta": m}}, {"Content-Type": "application/json", "Accept": "application/json"});
h["Mcp-Name"] = "who";
send(base, {"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": {"name": "who", "arguments": {}, "_meta": m}}, h);
send(base, {"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": {"name": "add", "arguments": {"a": 1, "b": 2}, "_meta": m}}, h);
h["Mcp-Name"] = "work";
send(base, {"jsonrpc": "2.0", "id": 5, "method": "tools/call", "params": {"name": "work", "arguments": {}, "_meta": {...m, "progressToken": 1}}}, h);
let meta = http.get("${base}/.well-known/oauth-protected-resource/mcp");
io.println("${meta.status()} ${meta.text().replace(base, "BASE")}");
http.close(srv);
`
	want := `200 application/json - {"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"3"}],"structuredContent":3,"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"h","version":"0.0.0"}}}}
401 application/json Bearer resource_metadata="BASE/.well-known/oauth-protected-resource/mcp" {"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"unauthorized"}}
200 application/json - {"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"ada"}],"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"h","version":"0.0.0"}}}}
400 application/json - {"jsonrpc":"2.0","id":4,"error":{"code":-32020,"message":"Header mismatch: Mcp-Name header value 'who' does not match body value 'add'"}}
200 text/event-stream - event: message
data: {"jsonrpc":"2.0","method":"notifications/progress","params":{"progressToken":1,"progress":1,"total":2}}

event: message
data: {"jsonrpc":"2.0","id":5,"result":{"content":[{"type":"text","text":"done"}],"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"h","version":"0.0.0"}}}}


200 {"resource":"BASE/mcp","authorization_servers":["https://a.example"]}
`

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
