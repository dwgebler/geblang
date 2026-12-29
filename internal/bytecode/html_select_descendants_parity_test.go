package bytecode_test

import "testing"

func TestParityHTMLSelectLeavesOutTheElementItself(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import html;
import io;
let outer = html.parse("<div id='a'><div id='b'></div></div>").selectFirst("#a");
io.println(outer.select("div").map((html.Node n) => n.attr("id")));
io.println(outer.selectFirst("div").attr("id"));
io.println(outer.selectFirst("#b").select("div"));
io.println(outer.selectFirst("#b").selectFirst("div"));
io.println(outer.select("div > div").length());
`)
	want := "[\"b\"]\nb\n[]\nnull\n1\n"
	if ev != want || vm != want {
		t.Fatalf("select:\nevaluator: %q\nvm:        %q\nwant:      %q", ev, vm, want)
	}
}

func TestParityRequestBuilderKeepsExistingQuery(t *testing.T) {
	addr := serveRequestLines(t)
	ev, vm := parityOutputsStdlib(t, `import http;
import io;
let base = "http://`+addr+`/s";
for (query in ["?z=100%&b=1&a=%20", "?flag", "?k=0&", "?", ""]) {
    let request = http.request(base + query).withQuery("k", "v");
    io.println(request.send().text());
    io.println((await http.fetchAll([request]))[0].text());
}
`)
	want := ""
	for _, query := range []string{"z=100%&b=1&a=%20&k=v", "flag&k=v", "k=0&k=v", "k=v", "k=v"} {
		line := "GET /s?" + query + " HTTP/1.1\n"
		want += line + line
	}
	if ev != want || vm != want {
		t.Fatalf("builder queries:\nevaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
