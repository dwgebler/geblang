package bytecode_test

import "testing"

// Redirects forwarded Authorization, Cookie and custom headers to a different port or a downgraded scheme.
func TestParityHTTPRedirectStripsCredentials(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
func echo(dict<string, any> r): dict<string, any> {
    let h = r["headers"] as dict<string, any>;
    list<string> seen = [];
    for (name in ["Authorization", "Cookie", "X-Api-Key", "Accept", "User-Agent"]) {
        if (h.hasKey(name)) { seen.push(name); }
    }
    return {"status": 200, "body": seen.join(",")};
}
let target = http.listen("127.0.0.1:0", echo);
let origin = http.listen("127.0.0.1:0", func(dict<string, any> r): dict<string, any> {
    if (r["path"] == "/same") { return {"status": 302, "headers": {"Location": "/final"}}; }
    if (r["path"] == "/final") { return echo(r); }
    return {"status": 302, "headers": {"Location": "http://${http.serverAddr(target)}/"}};
});
let hdrs = {"Authorization": "Bearer secret", "Cookie": "sid=1", "X-Api-Key": "k", "Accept": "text/plain"};
io.println(http.requestWithOptions({"url": "http://${http.serverAddr(origin)}/", "headers": hdrs})["body"]);
io.println(http.requestWithOptions({"url": "http://${http.serverAddr(origin)}/same", "headers": hdrs})["body"]);
io.println(http.newClient({"headers": {"Authorization": "Bearer c"}}).get("http://${http.serverAddr(origin)}/").text());
io.println(http.requestWithOptions({"url": "http://${http.serverAddr(origin)}/", "followRedirects": false})["status"]);
http.close(origin);
http.close(target);
`)
	want := "Accept,User-Agent\nAuthorization,Cookie,X-Api-Key,Accept,User-Agent\nUser-Agent\n302\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
