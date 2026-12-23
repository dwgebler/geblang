package bytecode_test

import "testing"

func assertParityOutput(t *testing.T, source, want string) {
	t.Helper()
	eval, vm := parityOutputsStdlib(t, source)
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}

func TestParityServeFileRoot_ServesOnlyFilesResolvingInsideTheRoot(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import path;
import web.http as wh;
let base = io.tempDir("parity-serve-root-*");
let root = path.join(base, "public");
io.mkdir(root, 0o755);
io.writeText(path.join(root, "page.txt"), "ok");
io.writeText(path.join(base, "secret.txt"), "secret");
io.symlink(path.join(base, "secret.txt"), path.join(root, "leak.txt"));
for (file in [path.join(root, "page.txt"), path.join(root, "leak.txt"), root + "/../secret.txt"]) {
    string f = file as string;
    let server = http.listen("127.0.0.1:0", func(Request req): any {
        return wh.serveFile(f, {"root": root});
    });
    io.println(http.get("http://" + http.serverAddr(server) + "/").status());
    http.shutdown(server, 2000);
}
io.remove(base);
`

	// Act + Assert
	assertParityOutput(t, source, "200\n404\n404\n")
}

func TestParityMcpTemplate_NameValuesCannotClimbAPath(t *testing.T) {
	// Arrange
	source := `import io;
import mcp.uritemplate as ut;
let t = ut.UriTemplate("notes://{id}");
for (uri in ["notes://x%2Fy", "notes://..%2Fsecret", "notes://a%2F.", "notes://%2Fetc", "notes://C:%2Fx", "notes://a%5Cb"]) {
    io.println(t.match(uri as string));
}
`

	// Act + Assert
	assertParityOutput(t, source, "{\"id\": \"x/y\"}\nnull\nnull\nnull\nnull\nnull\n")
}

func TestParityClientFileNames_KeepOnlyTheBaseName(t *testing.T) {
	// Arrange
	source := `import io;
import web;
import mailparse;
for (name in ["..\\..\\evil.txt", "a/b/c.txt", ".."]) {
    string body = "--b\r\nContent-Disposition: form-data; name=\"doc\"; filename=\"" + (name as string) + "\"\r\nContent-Type: text/plain\r\n\r\nx\r\n--b--\r\n";
    let parsed = web.parseMultipart({"method": "POST", "path": "/", "headers": {"Content-Type": "multipart/form-data; boundary=b"}, "body": body}) as dict<string, any>;
    io.println("upload [" + (((parsed["files"] as dict<string, any>)["doc"] as dict<string, any>)["filename"] as string) + "]");
}
string raw = "From: a@example.com\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"m\"\r\n\r\n--m\r\nContent-Type: text/plain\r\n\r\nhi\r\n--m\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=\"../../etc/passwd\"\r\n\r\nx\r\n--m--\r\n";
io.println("attachment [" + mailparse.parse(raw).attachments()[0].filename + "]");
`

	// Act + Assert
	assertParityOutput(t, source, "upload [evil.txt]\nupload [c.txt]\nupload []\nattachment [passwd]\n")
}

func TestParityAnthropicUpload_LineBreaksCannotAddFormFields(t *testing.T) {
	// Arrange
	source := `import io;
import bytes;
import http;
import llm;
import store;
import web;
let seen = store.Store();
let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    seen.set("request", req);
    return {"status": 200, "headers": {"Content-Type": "application/json"}, "body": "{\"id\":\"file_1\",\"type\":\"file\",\"filename\":\"x\",\"mime_type\":\"text/plain\",\"size_bytes\":1,\"created_at\":\"2026-12-10T10:00:00Z\",\"downloadable\":false}"};
});
let client = llm.client({"provider": "anthropic", "apiKey": "k", "endpoint": "http://" + http.serverAddr(server), "maxRetries": 0}) as llm.anthropic.AnthropicClient;
client.uploadFile(bytes.fromString("x"), "a\r\nContent-Disposition: form-data; name=\"expires_in_seconds\"\r\n\r\n1", "text/plain\r\nX-Injected: 1");
http.shutdown(server, 2000);
let req = seen.get("request") as dict<string, any>;
let parsed = web.parseMultipart(req) as dict<string, any>;
let file = (parsed["files"] as dict<string, any>)["file"] as dict<string, any>;
io.println((parsed["fields"] as dict<string, any>).contains("expires_in_seconds"));
io.println((file["filename"] as string).contains("\n"));
io.println((file["contentType"] as string).contains("\n"));
`

	// Act + Assert
	assertParityOutput(t, source, "false\nfalse\nfalse\n")
}

func TestParityJsonReader_StopsPastTheExponentBudget(t *testing.T) {
	// Arrange
	source := `import io;
import json;
list<string> parts = [];
for (i in range(1, 11)) {
    parts.push("1e9999");
}
let reader = json.reader("[" + parts.join(",") + "]");
string last = "";
let event = reader.next();
while (event != null) {
    last = event["type"] as string;
    event = reader.next();
}
reader.close();
io.println(last);
`

	// Act + Assert
	assertParityOutput(t, source, "error\n")
}
