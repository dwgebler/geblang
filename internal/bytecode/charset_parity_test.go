package bytecode_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParityResponseTextFollowsDeclaredCharset(t *testing.T) {
	bodies := map[string]struct{ contentType, body string }{
		"/latin":   {"text/html; charset=iso-8859-1", "\x93caf\xe9\x94"},
		"/quoted":  {`text/html; Charset="ISO-8859-1"`, "caf\xe9"},
		"/broken":  {`text/html; charset=latin1; =`, "caf\xe9"},
		"/sjis":    {"text/plain; charset=shift_jis", "\x8a\xbf\x8e\x9a"},
		"/gbk":     {"text/plain; charset=gbk", "\xba\xba\xd7\xd6"},
		"/utf16":   {"text/plain; charset=iso-8859-1", "\xff\xfea\x00\xe9\x00"},
		"/bom":     {"text/plain; charset=iso-8859-1", "\xef\xbb\xbfcaf\xc3\xa9"},
		"/unknown": {"text/plain; charset=klingon", "caf\xc3\xa9"},
		"/none":    {"text/plain", "caf\xc3\xa9"},
		"/invalid": {"text/plain; charset=utf-8", "a\xffb"},
		"/empty":   {"text/plain; charset=iso-8859-1", ""},
		"/json":    {"application/json; charset=iso-8859-1", "\"caf\xc3\xa9\""},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/split" {
			w.Header().Set("Content-Type", "text/plain; charset=shift_jis")
			for _, part := range []string{"\x8a", "\xbf\x8e\x9a\n", "b\n"} {
				_, _ = w.Write([]byte(part))
				w.(http.Flusher).Flush()
				time.Sleep(20 * time.Millisecond)
			}
			return
		}
		w.Header().Set("Content-Type", bodies[r.URL.Path].contentType)
		_, _ = w.Write([]byte(bodies[r.URL.Path].body))
	}))
	defer srv.Close()

	ev, vm := parityOutputsStdlib(t, strings.ReplaceAll(`import http;
import io;
let base = "BASE";
for (path in ["latin", "quoted", "broken", "sjis", "gbk", "utf16", "bom", "unknown", "none", "invalid", "empty"]) {
	let r = http.get("${base}/${path}");
	let s = http.requestStream({"url": "${base}/${path}"});
	let all = await http.fetchAll([{"url": "${base}/${path}"}]);
	let made = http.build("${base}/${path}").send();
	let line = s.read() ?? "";
	io.println("${path} ${r.text()} ${r.text().length()} ${r.bytes().length()} ${line == r.text()} ${all[0].text() == r.text()} ${made.text() == r.text()}");
}
let r = http.get(base + "/latin");
io.println(r.withStatus(201).withHeader("X-A", "b").text());
io.println(r.withBody("é").text());
io.println(http.Response("é", 200, {"Content-Type": "text/plain; charset=iso-8859-1"}).text());
io.println(http.get(base + "/json").json());
let s = http.requestStream({"url": base + "/split"});
io.println("${s.read()} ${s.read()} ${s.read()}");
`, "BASE", srv.URL))
	want := "latin “café” 6 6 true true true\n" +
		"quoted café 4 4 true true true\n" +
		"broken café 4 4 true true true\n" +
		"sjis 漢字 2 4 true true true\n" +
		"gbk 汉字 2 4 true true true\n" +
		"utf16 aé 2 6 true true true\n" +
		"bom café 4 8 true true true\n" +
		"unknown café 4 5 true true true\n" +
		"none café 4 5 true true true\n" +
		"invalid a\uFFFDb 3 3 true true true\n" +
		"empty  0 0 true true true\n" +
		"“café”\né\né\ncafé\n漢字 b null\n"
	if ev != want || vm != want {
		t.Fatalf("response text:\nevaluator: %q\nvm:        %q\nwant:      %q", ev, vm, want)
	}
}

func TestParityHtmlNodesAndCharsets(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import encoding;
import html;
import io;
func describe(?html.Node n): string { return n == null ? "null" : n.kind() + ":" + n.data(); }
let d = html.parse("<p id='a'>one<br>two</p><!--n--> t <p>x</p>");
let p = d.selectFirst("p") as html.Node;
for (n in p.childNodes()) { io.println("${describe(n)} ${describe(n.previousNode())} ${describe(n.nextNode())} ${describe(n.nextSibling())}"); }
io.println(p.outerHtml());
io.println("${p == d.selectFirst("#a")} ${p == d.select("p")[1]} ${{p, d.selectFirst("#a")}.length()} ${{p: 1}[d.selectFirst("p")]}");
io.println("${p.matches("body > p")} ${(p.childNodes()[0].closest("body") as html.Node).tag()} ${p.closest("ul")}");
io.println((html.parse("<div><script>a<b && c</script></div>").selectFirst("script") as html.Node).html());
io.println("${dir(p).contains("outerHtml")} ${dir(p).contains("nextNode")}");
let latin = encoding.encodeText("<meta charset='windows-1252'><h1>café</h1>", "latin1");
let fromMeta = html.parse(latin);
let fromHeader = html.parse(latin, {"contentType": "text/html; charset=utf-8"});
io.println("${fromMeta.charset()} ${(fromMeta.selectFirst("h1") as html.Node).text()} ${fromHeader.charset()} ${d.charset()}");
`)
	want := "text:one null element: element:\n" +
		"element: text:one text:two null\n" +
		"text:two element: null null\n" +
		"<p id=\"a\">one<br/>two</p>\n" +
		"true false 1 1\ntrue body null\na<b && c\ntrue true\n" +
		"windows-1252 café utf-8 null\n"
	if ev != want || vm != want {
		t.Fatalf("html nodes:\nevaluator: %q\nvm:        %q\nwant:      %q", ev, vm, want)
	}
}

func TestParityUrlInternationalHosts(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import url;
io.println(url.URL("http://É.com:80/ü").toString());
io.println(url.parse("http://%C3%89.com/")["host"] as string);
io.println(url.URL("http://a.com/x").resolve("//bü.de/y").toString());
io.println(url.URL("http://a.com/x").withHost("bü.de:81").toString());
io.println(url.stringify({"scheme": "http", "host": "bü.de", "port": "8"}));
try { url.URL("http://a.com").resolve("http://a_b.é/"); } catch (ValueError e) { io.println("ValueError"); }
`)
	want := "http://xn--9ca.com:80/%C3%BC\nxn--9ca.com\nhttp://xn--b-eha.de/y\nhttp://xn--b-eha.de:81/x\nhttp://xn--b-eha.de:8\nValueError\n"
	if ev != want || vm != want {
		t.Fatalf("international hosts:\nevaluator: %q\nvm:        %q\nwant:      %q", ev, vm, want)
	}
}
