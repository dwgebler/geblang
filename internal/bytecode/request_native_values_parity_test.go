package bytecode_test

import "testing"

func TestServerCallback_NativeClassesAndMembersAsValues_WorkAsOutsideOne(t *testing.T) {
	facade := `module facade;
import http;
export type Response = http.Response;
export type Request = http.Request;
`
	pages := `module pages;
import facade; import http; import json;
export func aliased(dict<string, any> request): any { return facade.Response("aliased", 402); }
export func values(dict<string, any> request): any {
    let make = http.Response;
    let encode = json.stringify;
    return make(encode({"path": facade.Request({"path": "/p"}).path}), 403);
}
`
	source := `import http; import io; import facade; import pages;
func entry(dict<string, any> request): any { return facade.Response("entry", 404); }
for (handler in [pages.aliased, pages.values, entry]) {
    for (shared in [false, true]) {
        let server = http.listen("127.0.0.1:0", handler, {"shareHandler": shared});
        let reply = http.get("http://" + http.serverAddr(server));
        io.println("${reply["status"]} ${reply["body"]}");
        http.shutdown(server);
    }
}
`
	want := "402 aliased\n402 aliased\n" +
		"403 {\"path\":\"/p\"}\n403 {\"path\":\"/p\"}\n" +
		"404 entry\n404 entry\n"

	ev, vm := parityModuleOutputs(t, map[string]string{"facade.gb": facade, "pages.gb": pages}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
