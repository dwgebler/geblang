package bytecode_test

import "testing"

func TestParityHTTPClientLifetime_KeptAcrossRequests(t *testing.T) {
	// Arrange
	modules := map[string]string{"clients.gb": `module clients;
import http;
export class Service {
    any client = null;
    any jar = null;
    func fetch(string url): string {
        if (this.client == null) {
            this.jar = http.newCookieJar();
            this.client = http.newClient({"cookieJar": this.jar});
        }
        return this.client.get(url).text();
    }
}
`}
	source := `import io;
import http;
import clients;

let target = http.listen("127.0.0.1:0", func(dict<string, any> r): any {
    let headers = r["headers"] as dict<string, any>;
    return {"status": 200, "headers": {"Set-Cookie": "sid=1"}, "body": (headers["Cookie"] ?? "none") as string};
});
string url = "http://" + http.serverAddr(target) + "/";
let service = clients.Service();
let server = http.listen("127.0.0.1:0", func(dict<string, any> r): any {
    try { return {"status": 200, "body": service.fetch(url)}; } catch (Error e) { return {"status": 200, "body": e.message}; }
}, {"shareHandler": true});
for (i in 1..3) { io.println(http.get("http://" + http.serverAddr(server) + "/").text()); }
service.jar.clear();
io.println(service.fetch(url));
http.close(server);
http.close(target);
`
	want := "none\nsid=1\nsid=1\nnone\n"

	// Act
	eval, vm := parityModuleOutputs(t, modules, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}
