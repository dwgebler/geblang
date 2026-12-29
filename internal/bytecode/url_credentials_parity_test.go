package bytecode_test

import "testing"

func TestParityURLCredentialsAndCookieAttributes(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import url;
import http;
func show(string address): void {
    let u = url.URL(address);
    io.println("${u.username()} ${u.password()} ${u.toDict()}");
    io.println(url.stringify(url.parse(address)));
}
show("https://us%40er:p%3Aw@example.com/x?q=1");
show("https://ada@example.com/");
show("http://[::1]:8080/");
io.println(url.URL("http://a:b@h/").withHost("::1").toString());
try {
    url.URL("http://h/").username(1);
} catch (Error e) {
    io.println(e.message);
}
for (parts in [{"scheme": "https", "host": "h", "port": 81}, {"host": "h", "port": 65536}, {"host": 1}, {"host": "h", "query": 5}, {"scheme": "mailto", "path": "a b@c"}]) {
    try {
        io.println(url.stringify(parts));
    } catch (ValueError e) {
        io.println(e.message);
    }
}
io.println(url.URL("mailto:x@y.com?s=a%20b").withPath("z@y.com").normalize().toDict());
let jar = http.newCookieJar();
jar.receiveCookies("https://a.test/x/y", {"Set-Cookie": ["s=1; Secure; HttpOnly", "d=2; Domain=a.test; Path=/"]});
io.println(jar.cookies("https://a.test/x"));
`)
	want := `us@er p:w {"fragment": "", "host": "example.com", "password": "p:w", "path": "/x", "port": "", "query": {"q": "1"}, "scheme": "https", "username": "us@er"}
https://us%40er:p%3Aw@example.com/x?q=1
ada null {"fragment": "", "host": "example.com", "path": "/", "port": "", "query": {}, "scheme": "https", "username": "ada"}
https://ada@example.com/
null null {"fragment": "", "host": "::1", "path": "/", "port": "8080", "query": {}, "scheme": "http"}
http://[::1]:8080/
http://a:b@[::1]/
url.URL.username expects no arguments
https://h:81
url.stringify: port must be a string or an int from 0 to 65535
url.stringify: host must be a string
url.stringify: query must be dict
mailto:a%20b@c
{"fragment": "", "host": "", "path": "z@y.com", "port": "", "query": {"s": "a b"}, "scheme": "mailto"}
[{"domain": "", "httpOnly": true, "name": "s", "path": "/x", "secure": true, "value": "1"}, {"domain": "a.test", "httpOnly": false, "name": "d", "path": "/", "secure": false, "value": "2"}]
`
	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}
