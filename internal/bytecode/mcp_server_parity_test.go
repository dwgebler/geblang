package bytecode_test

import "testing"

const mcpServerParitySource = `import io;
import json;
import mcp;
import mcp.protocol as protocol;

class Point {
    int x;
    ?string label;
    func Point(int x) { this.x = x; this.label = null; }
}

/** Add two numbers. */
func add(int a, decimal b): decimal { return a + b; }
func point(int x): Point { return Point(x); }
func fail(string why): string { throw RuntimeError("no: ${why}"); }
func work(int n, mcp.Context ctx): list<int> {
    for (i in 1..n) {
        ctx.progress(i, n);
        ctx.log("info", "step ${i}");
    }
    return [n];
}

let server = mcp.server({"name": "p", "version": "1"});
server.tool(add).tool(point).tool(fail).tool(work);
dict<string, any> meta = {protocol.META_VERSION: protocol.MODERN, protocol.META_CAPABILITIES: {}};
func send(string method, dict<string, any> params, ?mcp.Session session = null): void {
    let r = server.handle({"jsonrpc": "2.0", "id": 7, "method": method, "params": params}, session, func(dict<string, any> n): void {
        io.println("note ${json.stringify(n)}");
    });
    io.println(json.stringify(r));
}
send("server/discover", {"_meta": meta});
send("tools/list", {"_meta": meta});
send("tools/call", {"_meta": meta, "name": "add", "arguments": {"a": 1, "b": 2.5}});
send("tools/call", {"_meta": meta, "name": "point", "arguments": {"x": 3}});
send("tools/call", {"_meta": meta, "name": "fail", "arguments": {"why": "x"}});
send("tools/call", {"_meta": meta, "name": "add", "arguments": {"a": "1", "b": 2}});
send("tools/call", {"_meta": {...meta, "progressToken": 9, protocol.META_LOG_LEVEL: "info"}, "name": "work", "arguments": {"n": 2}});
send("tools/call", {"_meta": meta, "name": "nope"});
send("tools/list", {});
let session = mcp.Session();
send("initialize", {"protocolVersion": "2025-11-25", "capabilities": {}}, session);
send("tools/call", {"name": "work", "arguments": {"n": 1}}, session);
let client = mcp.connectTo(server);
io.println("${client.version} ${client.callTool("add", {"a": 2, "b": 0.5})["structuredContent"]}");
`

const mcpServerParityWant = `{"jsonrpc":"2.0","id":7,"result":{"supportedVersions":["2026-07-28","2025-11-25"],"capabilities":{"logging":{},"tools":{}},"ttlMs":300000,"cacheScope":"public","resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"p","version":"1"}}}}
{"jsonrpc":"2.0","id":7,"result":{"tools":[{"name":"add","inputSchema":{"type":"object","properties":{"a":{"type":"integer"},"b":{"type":"number"}},"required":["a","b"],"additionalProperties":false},"description":"Add two numbers."},{"name":"point","inputSchema":{"type":"object","properties":{"x":{"type":"integer"}},"required":["x"],"additionalProperties":false},"outputSchema":{"type":"object","properties":{"label":{"type":["string","null"]},"x":{"type":"integer"}},"required":["label","x"],"additionalProperties":false}},{"name":"fail","inputSchema":{"type":"object","properties":{"why":{"type":"string"}},"required":["why"],"additionalProperties":false}},{"name":"work","inputSchema":{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"],"additionalProperties":false}}],"ttlMs":300000,"cacheScope":"public","resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"p","version":"1"}}}}
{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"3.5"}],"structuredContent":3.5,"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"p","version":"1"}}}}
{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"{\"label\":null,\"x\":3}"}],"structuredContent":{"label":null,"x":3},"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"p","version":"1"}}}}
{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"no: x"}],"isError":true,"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"p","version":"1"}}}}
{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"invalid arguments for add: a must be integer, got string"}],"isError":true,"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"p","version":"1"}}}}
note {"jsonrpc":"2.0","method":"notifications/progress","params":{"progressToken":9,"progress":1,"total":2}}
note {"jsonrpc":"2.0","method":"notifications/message","params":{"level":"info","data":"step 1"}}
note {"jsonrpc":"2.0","method":"notifications/progress","params":{"progressToken":9,"progress":2,"total":2}}
note {"jsonrpc":"2.0","method":"notifications/message","params":{"level":"info","data":"step 2"}}
{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"[2]"}],"structuredContent":[2],"resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"p","version":"1"}}}}
{"jsonrpc":"2.0","id":7,"error":{"code":-32602,"message":"unknown tool nope"}}
{"jsonrpc":"2.0","id":7,"error":{"code":-32602,"message":"missing io.modelcontextprotocol/protocolVersion in _meta"}}
{"jsonrpc":"2.0","id":7,"result":{"protocolVersion":"2025-11-25","capabilities":{"logging":{},"tools":{}},"serverInfo":{"name":"p","version":"1"}}}
{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"[1]"}]}}
2026-07-28 2.5
`

func TestMcpServerDispatch_MatchOnBothBackends(t *testing.T) {
	// Arrange
	source := mcpServerParitySource

	// Act
	evalOut, vmOut := parityOutputsModulesDir(t, t.TempDir(), source)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != mcpServerParityWant {
		t.Fatalf("output = %q\nwant     %q", evalOut, mcpServerParityWant)
	}
}
