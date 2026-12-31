package bytecode_test

import "testing"

func TestTrustedHeadersReachTheHandlerOnlyThroughATrustedProxy(t *testing.T) {
	source := `import io;
import http;
let object = func(http.Request r): any {
    return http.response("${r.viaTrustedProxy()} ${r.header("X-User")} ${r.headerValues("X-User")} ${r.header("X-Other")}");
};
let plain = func(dict<string, any> r): dict<string, any> {
    return {"status": 200, "body": "${r["viaTrustedProxy"]} ${(r["headers"] as dict<string, any>).get("X-User")}"};
};
for (opts in [
    {"trustedHeaders": ["x-user"], "trustedProxies": ["127.0.0.1"]},
    {"trustedHeaders": ["x-user"], "trustedProxies": ["10.0.0.1"]},
    {"trustedHeaders": ["x-user"]},
    {"trustedProxies": ["127.0.0.1"]},
    {}
]) {
    for (handler in [object, plain]) {
        let server = http.listen("127.0.0.1:0", handler as callable, opts as dict<string, any>);
        io.println(http.get("http://" + http.serverAddr(server) + "/", {"X-USER": "ann", "X-Other": "o", "X-Forwarded-For": "127.0.0.1"}).text());
        http.shutdown(server, 2000);
    }
}
io.println("${http.Request({"method": "GET", "path": "/"}).viaTrustedProxy()} ${http.Request({"viaTrustedProxy": true}).viaTrustedProxy()}");
`

	evaluator, vm := parityOutputsStdlib(t, source)

	want := `true ann ["ann"] o
true ann
false null [] o
false null
false null [] o
false null
true ann ["ann"] o
true ann
false ann ["ann"] o
false ann
false true
`
	if evaluator != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", evaluator, vm, want)
	}
}
