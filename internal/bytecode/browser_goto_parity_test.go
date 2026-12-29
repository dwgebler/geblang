package bytecode_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"geblang/internal/cdp"
	"geblang/internal/native"
)

func TestParityBrowserGotoReturnsFinalDocument(t *testing.T) {
	if cdp.FindChrome() == "" {
		t.Skip("no Chrome available (set GEBLANG_CHROME)")
	}
	native.SetBrowserEnabled(true)
	defer native.SetBrowserEnabled(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/from":
			http.Redirect(w, r, "/missing", http.StatusFound)
		case "/frame":
			_, _ = w.Write([]byte("<iframe src='/missing'></iframe>"))
		case "/onward":
			_, _ = w.Write([]byte("<script>onload = () => { location = '/missing' }</script>"))
		case "/many":
			_, _ = w.Write([]byte("<script>for (let i = 0; i < 1100; i++) document.write('<img src=\"/i' + i + '\">')</script>"))
		default:
			w.Header().Set("X-Page", "final")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	ev, vm := parityOutputsStdlib(t, strings.ReplaceAll(`import browser;
import io;
let b = browser.launch({"args": ["--no-sandbox"]});
let p = b.newPage();
let r = p.goto("BASE/from") as dict<string, any>;
io.println("${(r["url"] as string).endsWith("/missing")} ${r["status"]} ${(r["headers"] as dict<string, any>)["X-Page"]}");
io.println((p.goto("BASE/frame") as dict<string, any>)["status"]);
io.println(p.goto("BASE/frame#part"));
io.println((p.goto("BASE/many") as dict<string, any>)["status"]);
io.println(p.requests().length());
for (i in 1..5) { io.println((p.goto("BASE/onward") as dict<string, any>)["status"]); }
io.println(p.goto("about:blank"));
b.close();
`, "BASE", srv.URL))
	want := "true 404 final\n200\nnull\n200\n1000\n200\n200\n200\n200\n200\nnull\n"
	if ev != want || vm != want {
		t.Fatalf("goto result:\nevaluator: %q\nvm:        %q\nwant:      %q", ev, vm, want)
	}
}
