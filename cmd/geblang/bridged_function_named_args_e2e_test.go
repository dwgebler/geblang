package main

import (
	"path/filepath"
	"testing"
)

const bridgedNamedArgsProgram = `module main;
import io;
import http;
import store;
import bridgedonor;

func top(int x, int y = 10): int { return x + y; }

func makeHandler(string prefix): any {
    int n = 0;
    return func(Request q): Response {
        n++;
        return http.response("${prefix}=${n}");
    };
}

func serveTwice(any h): void {
    let s = http.listen("127.0.0.1:0", h);
    let base = "http://" + http.serverAddr(s);
    io.println(http.get(base + "/").text());
    io.println(http.get(base + "/").text());
    http.close(s);
}

export func main(list<string> args): int {
    let st = store.Store();
    st.set("top", top);
    st.set("anon", func(int a, int b = 5): int { return a * b; });
    st.set("lib", bridgedonor.add);
    io.println(st.get("top")(1, y: 2));
    io.println(st.get("anon")(2, b: 3));
    io.println(st.get("lib")(x: 1));
    bridgedonor.keep(top);
    io.println(bridgedonor.callNamed());
    try {
        st.get("top")(1, z: 2);
    } catch (Error e) {
        io.println(e.message);
    }
    st.set("h", makeHandler("local"));
    serveTwice(st.get("h"));
    st.set("x", bridgedonor.makeHandler("cross"));
    serveTwice(st.get("x"));
    return 0;
}
`

const bridgedNamedArgsDonor = `module bridgedonor;
import http;
import store;
let shared = store.Store();
export func add(int x, int y = 10): int { return x + y; }
export func keep(callable f): void { shared.set("f", f); }
export func callNamed(): any { return shared.get("f")(1, y: 5); }
export func makeHandler(string prefix): any {
    int n = 0;
    return func(Request q): Response {
        n++;
        return http.response("${prefix}=${n}");
    };
}
`

func TestBridgedFunctionNamedArgsAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, bridgedNamedArgsProgram, map[string]string{"bridgedonor.gb": bridgedNamedArgsDonor})
	exitLanes(t, bin, dir, app, filepath.Join(dir, "main.gb"), nil, 0, "3\n6\n11\n6\ntop has no parameter z\nlocal=1\nlocal=1\ncross=1\ncross=1")
}
