package bytecode_test

import "testing"

func TestParityHTTPRawPath_GivesTheExactBytesTheClientSent(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import http.server as files;
import sockets;
import web.http as wh;
import web.router as router;

func send(int port, string target): string {
    let c = sockets.dial("127.0.0.1", port);
    c.write("GET ${target} HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n");
    let parts = c.readAll().split("\r\n\r\n");
    c.close();
    return parts.length > 1 ? parts[1].trim() : "";
}

let targets = ["/a|b", "/a%252Fb|", "/q{x}^", "/t` + "`" + `\"", "/a%7cb|", "http://x/a|b", "/caf%C3%A9|"];

let echo = http.listen("127.0.0.1:0", func(http.Request r): http.Response {
    return http.response("${r.rawPath} ${r.toDict()["rawPath"]}", 200);
});
let port = http.serverAddr(echo).split(":")[1] as int;
for (string target in targets) {
    io.println("listen ${target} | " + send(port, target));
}
http.close(echo);

let app = router.newRouter();
router.get(app, "/:p", func(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": wh.Context(req).rawPath()};
});
let routed = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    return router.handle(app, req);
});
let routedPort = http.serverAddr(routed).split(":")[1] as int;
for (string target in ["/a|b", "/q{x}^"]) {
    io.println("router ${target} | " + send(routedPort, target));
}
http.close(routed);

let serveFiles = files.handler(".");
let fileServer = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    io.println("server saw ${req["rawPath"]}");
    return serveFiles(req);
});
let filePort = http.serverAddr(fileServer).split(":")[1] as int;
send(filePort, "/missing|file^");
http.close(fileServer);
`
	want := "listen /a|b | /a|b /a|b\n" +
		"listen /a%252Fb| | /a%252Fb| /a%252Fb|\n" +
		"listen /q{x}^ | /q{x}^ /q{x}^\n" +
		"listen /t`\" | /t`\" /t`\"\n" +
		"listen /a%7cb| | /a%7cb| /a%7cb|\n" +
		"listen http://x/a|b | /a|b /a|b\n" +
		"listen /caf%C3%A9| | /caf%C3%A9| /caf%C3%A9|\n" +
		"router /a|b | /a|b\n" +
		"router /q{x}^ | /q{x}^\n" +
		"server saw /missing|file^\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
