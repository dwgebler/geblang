package bytecode_test

import "testing"

func TestMcpStdioServe_MatchOnBothBackends(t *testing.T) {
	// Arrange
	source := `import async;
import io;
import json;
import mcp;
func add(int a, int b): int { return a + b; }
func wait(mcp.Context ctx): string {
    while (!ctx.cancelled()) { await async.sleep(5); }
    return "stopped";
}
func work(mcp.Context ctx): string {
    ctx.progress(1, 2);
    ctx.log("info", "working");
    return "done";
}
let m = {"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": {}, "io.modelcontextprotocol/logLevel": "info"};
list<string> lines = [
    "{oops",
    json.stringify({"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "wait", "arguments": {}, "_meta": m}}),
    json.stringify({"jsonrpc": "2.0", "method": "notifications/cancelled", "params": {"requestId": 1}}),
    json.stringify({"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "add", "arguments": {"a": 1, "b": 2}, "_meta": m}}),
    json.stringify({"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": {"name": "work", "arguments": {}, "_meta": {...m, "progressToken": 9}}}),
    json.stringify({"jsonrpc": "2.0", "id": 4, "method": "initialize", "params": {"protocolVersion": "2025-11-25", "capabilities": {}}}),
];
let out = io.memory();
mcp.server({"name": "s"}).tool(add).tool(wait).tool(work).serveStdio({"input": io.memory(lines.join("\n")), "output": out});
for (line in io.toString(out).trim().split("\n").sorted()) {
    io.println(line);
}
`
	want := `{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"3"}],"structuredContent":3,"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"s","version":"0.0.0"}}}}
{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"done"}],"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"s","version":"0.0.0"}}}}
{"jsonrpc":"2.0","id":4,"result":{"protocolVersion":"2025-11-25","capabilities":{"logging":{},"tools":{}},"serverInfo":{"name":"s","version":"0.0.0"}}}
{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse error: expected string key in object"}}
{"jsonrpc":"2.0","method":"notifications/message","params":{"level":"info","data":"working"}}
{"jsonrpc":"2.0","method":"notifications/progress","params":{"progressToken":9,"progress":1,"total":2}}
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
