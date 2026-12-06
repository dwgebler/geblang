package main

import (
	"path/filepath"
	"testing"
)

const namedNestedHandlerProgram = `module main;
import io;
import http;
import store;
import nesteddonor;

func makeHandler(string prefix): any {
    int n = 0;
    func handler(Request q): Response {
        n++;
        return http.response("${prefix} ${n}");
    }
    return handler;
}

func serveTwice(any h): void {
    let s = http.listen("127.0.0.1:0", h, {"shareHandler": true});
    let base = "http://" + http.serverAddr(s);
    io.println(http.get(base + "/").text());
    io.println(http.get(base + "/").text());
    http.close(s);
}

export func main(list<string> args): int {
    serveTwice(makeHandler("local"));
    serveTwice(nesteddonor.make("cross"));
    let st = store.Store();
    st.set("f", nesteddonor.makeAdder(5));
    any back = st.get("f");
    io.println(back(1, y: 2));
    return 0;
}
`

const namedNestedHandlerDonor = `module nesteddonor;
import http;
export func make(string prefix): any {
    int n = 0;
    func handler(Request q): Response {
        n++;
        return http.response("${prefix} ${n}");
    }
    return handler;
}
export func makeAdder(int k): any {
    func add(int x, int y = 0): int { return x + k + y; }
    return add;
}
`

func TestNamedNestedHandlerAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, namedNestedHandlerProgram, map[string]string{"nesteddonor.gb": namedNestedHandlerDonor})
	exitLanes(t, bin, dir, app, filepath.Join(dir, "main.gb"), nil, 0, "local 1\nlocal 2\ncross 1\ncross 2\n8")
}
