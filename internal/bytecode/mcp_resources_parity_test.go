package bytecode_test

import "testing"

func TestMcpResourcesAndPrompts_MatchOnBothBackends(t *testing.T) {
	// Arrange
	dir := moduleDirFor(t, map[string]string{
		"mcprdonor": `module mcprdonor;
import mcp;
export func note(string id, mcp.Context ctx): string {
    ctx.log("info", "note ${id}");
    return "note ${id}";
}
/** Review a file. */
export func review(string path, ?string focus = null): list<dict<string, any>> {
    return [{"role": "user", "content": "Review ${path} ${focus}"}];
}
`,
	})
	source := `import io;
import json;
import mcp;
import mcprdonor as d;
func data(): dict<string, any> { return {"a": 1}; }
func raw(): bytes { return bytes.fromString("hi"); }
func file(string path): string { return path; }
let server = mcp.server({"name": "r"});
server.resource("d://data", data).resource("d://raw", raw, {"mimeType": "image/png"});
server.resourceTemplate("n://{id}", d.note).resourceTemplate("f:///{+path}", file);
server.prompt(d.review);
for (version in ["auto", "2025-11-25"]) {
    let c = mcp.connectTo(server, {"protocolVersion": version});
    io.println("${c.version} ${json.stringify(c.capabilities)}");
    io.println(json.stringify(c.resources()));
    io.println(json.stringify(c.resourceTemplates()));
    io.println(json.stringify(c.readResource("d://data")));
    io.println(json.stringify(c.readResource("d://raw")));
    io.println(json.stringify(c.readResource("n://x%2Fy", {"logLevel": "info", "onLog": func(dict<string, any> n): void { io.println("log ${n["data"]}"); }})));
    io.println(json.stringify(c.readResource("f:///a/b.gb")));
    try {
        c.readResource("z://none");
    } catch (mcp.McpError e) {
        io.println("${e.code} ${e.message}");
    }
    io.println(json.stringify(c.prompts()));
    io.println(json.stringify(c.getPrompt("review", {"path": "a.gb"})));
}
`
	want := `2026-07-28 {"logging":{},"resources":{},"prompts":{}}
[{"uri":"d://data","name":"d://data"},{"uri":"d://raw","name":"d://raw","mimeType":"image/png"}]
[{"uriTemplate":"n://{id}","name":"note"},{"uriTemplate":"f:///{+path}","name":"file"}]
[{"uri":"d://data","text":"{\"a\":1}","mimeType":"application/json"}]
[{"uri":"d://raw","blob":"aGk=","mimeType":"image/png"}]
log note x/y
[{"uri":"n://x%2Fy","text":"note x/y"}]
[{"uri":"f:///a/b.gb","text":"a/b.gb"}]
-32602 resource not found: z://none
[{"name":"review","arguments":[{"name":"path","required":true},{"name":"focus","required":false}],"description":"Review a file."}]
{"messages":[{"role":"user","content":{"type":"text","text":"Review a.gb null"}}],"description":"Review a file.","resultType":"complete","_meta":{"io.modelcontextprotocol/serverInfo":{"name":"r","version":"0.0.0"}}}
2025-11-25 {"logging":{},"resources":{},"prompts":{}}
[{"uri":"d://data","name":"d://data"},{"uri":"d://raw","name":"d://raw","mimeType":"image/png"}]
[{"uriTemplate":"n://{id}","name":"note"},{"uriTemplate":"f:///{+path}","name":"file"}]
[{"uri":"d://data","text":"{\"a\":1}","mimeType":"application/json"}]
[{"uri":"d://raw","blob":"aGk=","mimeType":"image/png"}]
log note x/y
[{"uri":"n://x%2Fy","text":"note x/y"}]
[{"uri":"f:///a/b.gb","text":"a/b.gb"}]
-32002 resource not found: z://none
[{"name":"review","arguments":[{"name":"path","required":true},{"name":"focus","required":false}],"description":"Review a file."}]
{"messages":[{"role":"user","content":{"type":"text","text":"Review a.gb null"}}],"description":"Review a file."}
`

	// Act
	evalOut, vmOut := parityOutputsModulesDir(t, dir, source)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q\nwant     %q", evalOut, want)
	}
}
