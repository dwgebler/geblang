package bytecode_test

import "testing"

func TestParityHTTPRequestHeaderLookup(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import http;
import io;

func show(string label, any v): void {
    io.println(label + ": " + "${v}");
}

func req(any headers): any {
    return http.Request({"method": "POST", "path": "/", "headers": headers});
}

func main(): void {
    let a = req({"content-type": "application/json", "X-Y": "1", "x-y": "2", "X-y": ["3", "4"], "Empty": [], "Cookie": "s=1; t=2", "Weird Name": "w"});
    show("a ct", a.header("Content-Type"));
    show("a CT", a.header("CONTENT-TYPE"));
    show("a xy", a.header("x-Y"));
    show("a empty", a.header("empty"));
    show("a missing", a.header("nope"));
    show("a weird", a.header("Weird Name"));
    show("a weird lower", a.header("weird name"));
    show("a values xy", a.headerValues("X-Y"));
    show("a values empty", a.headerValues("Empty"));
    show("a values missing", a.headerValues("nope"));
    show("a isJson", a.isJson());
    show("a cookie", a.cookie("t"));
    let b = req({"x-y": "1", "X-Y": "2"});
    show("b xy", b.header("X-Y"));
    show("b values", b.headerValues("x-y"));
    let l = req({"Accept": ["text/html", "application/json"], "Content-Type": ["application/json; charset=utf-8", "text/plain"], "cookie": ["u=9", "v=8"]});
    show("l accept", l.header("accept"));
    show("l values", l.headerValues("ACCEPT"));
    show("l isJson", l.isJson());
    show("l cookie u", l.cookie("u"));
    show("l cookie v", l.cookie("v"));
    let bad = req({"x-bad": 5, "content-type": "application/json", "Content-Type": "text/plain", "Cookie": "c=1", "x-good": "g"});
    show("bad good", bad.header("x-good"));
    show("bad bad", bad.header("x-bad"));
    show("bad values", bad.headerValues("x-good"));
    show("bad isJson", bad.isJson());
    show("bad cookie", bad.cookie("c"));
    let bad2 = req({"Content-Type": ["application/json", 3], "content-type": "text/html", "COOKIE": "", "cookie": "z=1"});
    show("bad2 ct", bad2.header("content-type"));
    show("bad2 isJson", bad2.isJson());
    show("bad2 cookie", bad2.cookie("z"));
    let bad3 = req({"a": ["x", 1], "Content-Type": "application/json"});
    show("bad3 isJson", bad3.isJson());
    show("bad3 a", bad3.header("A"));
    let bad4 = req({"Content-Type": 5, "content-type": "application/json"});
    show("bad4 isJson", bad4.isJson());
    let n = http.Request({"method": "GET", "path": "/"});
    show("n header", n.header("x"));
    show("n values", n.headerValues("x"));
    show("n isJson", n.isJson());
    show("n cookie", n.cookie("x"));
    let s = req("not headers");
    show("s header", s.header("x"));
    show("s values", s.headerValues("x"));
    let e = req({});
    show("e header", e.header("x"));
    let lv = req({"X-L": ["a", "b"]});
    list<any> got = lv.headerValues("x-l") as list<any>;
    got.push("c");
    show("lv after", lv.headerValues("x-l"));
    show("lv field", lv.headers);
    let hh = req(http.Headers({"x-a": ["1", "2"], "Content-Type": "application/json", "Cookie": "k=v"}));
    show("hh a", hh.header("X-A"));
    show("hh values", hh.headerValues("x-a"));
    show("hh missing", hh.header("x-b"));
    show("hh isJson", hh.isJson());
    show("hh cookie", hh.cookie("k"));
    try {
        a.header(5);
    } catch (Error err) {
        show("err1", err.message);
    }
    try {
        a.headerValues(5);
    } catch (Error err) {
        show("err2", err.message);
    }
}
main();
`)
	want := `a ct: application/json
a CT: application/json
a xy: 3
a empty: null
a missing: null
a weird: w
a weird lower: null
a values xy: ["3", "4"]
a values empty: []
a values missing: []
a isJson: true
a cookie: 2
b xy: 2
b values: ["2"]
l accept: text/html
l values: ["text/html", "application/json"]
l isJson: true
l cookie u: 9
l cookie v: null
bad good: null
bad bad: null
bad values: []
bad isJson: true
bad cookie: 1
bad2 ct: null
bad2 isJson: false
bad2 cookie: null
bad3 isJson: true
bad3 a: null
bad4 isJson: true
n header: null
n values: []
n isJson: false
n cookie: null
s header: null
s values: []
e header: null
lv after: ["a", "b"]
lv field: {"X-L": ["a", "b"]}
hh a: 1
hh values: ["1", "2"]
hh missing: null
hh isJson: true
hh cookie: v
err1: Request.header name must be string
err2: Request.headerValues name must be string
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
