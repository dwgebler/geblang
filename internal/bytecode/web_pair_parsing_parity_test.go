package bytecode_test

import "testing"

func TestWebHTTPPairParsingSplitsOnFirstSeparatorParity(t *testing.T) {
	source := `import io;
import web.http as wh;
let r = wh.Request({"method": "GET", "path": "/s?token=abc==&q=a?b", "headers": {"Cookie": "t=abc==; u=1"}});
io.println(r.cookie("t"));
io.println(r.cookies());
io.println(r.query());
io.println(wh.request("get", "/p?k=v=1")["query"]);
io.println(wh.Request({"method": "POST", "path": "/", "body": "sig=a%3Db==&n=1"}).form());
`
	ev, vm := parityOutputsStdlib(t, source)
	want := `abc==
{"t": "abc==", "u": "1"}
{"token": "abc==", "q": "a?b"}
{"k": "v=1"}
{"sig": "a=b==", "n": "1"}
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
