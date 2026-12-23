package bytecode_test

import "testing"

func TestParityHTTPResponseHeaderRendering(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import http;
import io;

func show(string label, any v): void {
    io.println(label + ": " + "${v}");
}

func keysOf(any headers): string {
    list<string> out = [];
    for (k, v in headers as dict<any, any>) {
        out.push("${k}=${v}");
    }
    return out.join("|");
}

func main(): void {
    let a = http.response({"status": 201, "body": "b", "headers": {"zeta": "z", "Alpha": "a", "content-type": "text/plain", "x-y": "1", "X-Y": "2"}});
    show("a.headers", keysOf(a.headers()));
    show("a.toDict", keysOf(a.toDict()["headers"]));
    show("a.header x-y", a.header("x-Y"));
    let a2 = http.response("", 200, {"X-Y": "1", "x-y": "2", "x-Y": ["3", "4"]});
    show("a2", keysOf(a2.headers()));
    show("a2.h", a2.header("X-y"));
    show("a2.w", keysOf(a2.withHeader("x-z", "z").headers()));
    let m = http.response("", 200, {"x-y": "1"}).withHeader("a", "b");
    dict<string, any> mlive = m.headers() as dict<string, any>;
    mlive["X-Y"] = "2";
    show("m", m.header("X-Y") + " " + keysOf(m.toDict()["headers"]) + " " + keysOf(m.withHeader("a", "c").headers()));
    let b = a.withHeader("ALPHA", "A2").withHeader("Beta", "b").withHeader("Content-Type", "application/json");
    show("b.headers", keysOf(b.headers()));
    show("a.after", keysOf(a.headers()));
    let c = http.response("", 200, {"Set-Cookie": ["a=1; Path=/", "b=2"], "Vary": ["Accept"], "Empty": [], "Multi": ["m1", "m2"]});
    show("c.headers", keysOf(c.headers()));
    show("c.header multi", c.header("multi"));
    show("c.header empty", c.header("EMPTY"));
    show("c.header vary", c.header("vary"));
    show("c.values", c.headerValues("set-cookie"));
    let d = c.withHeader("set-cookie", "a=3").withHeader("Set-Cookie", "c=4");
    show("d.headers", keysOf(d.headers()));
    show("d.values", d.headerValues("Set-Cookie"));
    let e = http.response("", 200).withHeader("Set-Cookie", "only=1");
    show("e.headers", keysOf(e.headers()));
    let bad = http.response({"status": 200, "body": "", "headers": {"x-bad": 5, "x-good": "g", "X-GOOD": "G"}});
    show("bad.headers", keysOf(bad.headers()));
    show("bad.header good", bad.header("x-good"));
    show("bad.header bad", bad.header("x-bad"));
    show("bad.toDict", keysOf(bad.toDict()["headers"]));
    let bad2 = bad.withHeader("x-new", "n");
    show("bad2.headers", keysOf(bad2.headers()));
    let f = http.response("", 200, {"k": "v"});
    dict<string, any> fd = f.toDict();
    (fd["headers"] as dict<string, any>)["k"] = "changed";
    show("f.after toDict mutate", keysOf(f.headers()));
    dict<string, any> live = f.headers() as dict<string, any>;
    live["New-One"] = ["x", "y"];
    live["k"] = 7;
    show("f.header k (mutated invalid)", f.header("K"));
    show("f.header new", f.header("new-one"));
    let g = f.withHeader("Other", "o");
    show("g.headers", keysOf(g.headers()));
    live["k"] = ["only"];
    let h = f.withHeader("Other", "o");
    show("h.headers", keysOf(h.headers()));
    show("h.toDict", keysOf(h.toDict()["headers"]));
    let hd = http.Headers({"x-h": "1"}).add("X-H", "2");
    let i = http.response("", 200, hd);
    show("i.headers", "${i.headers()}");
    show("i.header", i.header("x-h"));
    show("i.toDict", keysOf(i.toDict()["headers"]));
    let j = i.withHeader("x-h", "3");
    show("j.headers", keysOf(j.headers()));
    let k = http.jsonResponse({"a": 1}).withHeader("x-request-id", "r").withStatus(202).withBody("x");
    show("k", keysOf(k.toDict()));
    show("k.headers", keysOf(k.headers()));
    let rd = http.redirect("/next").withHeader("location", "/other");
    show("rd", keysOf(rd.headers()));
    let n = http.response({"status": 200, "body": "", "headers": null});
    show("n.headers", "${n.headers()}");
    show("n.header", n.header("x"));
    let n2 = n.withHeader("A", "1");
    show("n2", keysOf(n2.headers()));
    let o = http.response({"status": 200, "body": "", "headers": {1: "x", "y": "z"}});
    show("o.headers", "${o.headers()}");
    show("o.header y", o.header("Y"));
    show("o.with", keysOf(o.withHeader("q", "r").headers()));
    try {
        http.response("", 200).withHeader("a", 1);
    } catch (Error err) {
        show("err", "${err}");
    }
}
main();
`)
	want := `a.headers: Alpha=a|X-Y=2|content-type=text/plain|zeta=z
a.toDict: Alpha=a|X-Y=2|content-type=text/plain|zeta=z
a.header x-y: 2
a2: x-Y=["3", "4"]
a2.h: 3
a2.w: x-Y=["3", "4"]|x-z=z
m: 1 a=b|x-y=1 a=c|x-y=1
b.headers: ALPHA=A2|Beta=b|Content-Type=application/json|X-Y=2|zeta=z
a.after: Alpha=a|X-Y=2|content-type=text/plain|zeta=z
c.headers: Empty=[]|Multi=["m1", "m2"]|Set-Cookie=["a=1; Path=/", "b=2"]|Vary=Accept
c.header multi: m1
c.header empty: null
c.header vary: Accept
c.values: ["a=1; Path=/", "b=2"]
d.headers: Empty=[]|Multi=["m1", "m2"]|Set-Cookie=["b=2", "a=3", "c=4"]|Vary=Accept
d.values: ["b=2", "a=3", "c=4"]
e.headers: Set-Cookie=only=1
bad.headers: x-bad=5|x-good=g|X-GOOD=G
bad.header good: g
bad.header bad: 5
bad.toDict: x-bad=5|x-good=g|X-GOOD=G
bad2.headers: x-new=n
f.after toDict mutate: k=v
f.header k (mutated invalid): 7
f.header new: ["x", "y"]
g.headers: Other=o
h.headers: New-One=["x", "y"]|Other=o|k=only
h.toDict: New-One=["x", "y"]|Other=o|k=only
i.headers: <http.Headers>
i.header: 1
i.toDict: X-H=["1", "2"]
j.headers: x-h=3
k: body=x|headers={"Content-Type": "application/json", "x-request-id": "r"}|status=202
k.headers: Content-Type=application/json|x-request-id=r
rd: location=/other
n.headers: null
n.header: null
n2: A=1
o.headers: {1: "x", "y": "z"}
o.header y: z
o.with: q=r
err: RuntimeError: Response.withHeader expects string name and value
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
