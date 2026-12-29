package bytecode_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"geblang/internal/cdp"
	"geblang/internal/native"
)

func TestParityBrowserWaitsAndErrorStatusesAcrossDocuments(t *testing.T) {
	if cdp.FindChrome() == "" {
		t.Skip("no Chrome available (set GEBLANG_CHROME)")
	}
	native.SetBrowserEnabled(true)
	defer native.SetBrowserEnabled(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/one":
			_, _ = w.Write([]byte("<script>window.first = true; setTimeout(() => { location = '/two' }, 150)</script>"))
		case "/two":
			_, _ = w.Write([]byte("<p>two</p>"))
		case "/broken":
			w.Header().Set("X-Page", "broken")
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	refused := httptest.NewServer(http.NotFoundHandler())
	refused.Close()
	defer srv.Close()
	ev, vm := parityOutputsStdlib(t, strings.NewReplacer("BASE", srv.URL, "DEADHOST", refused.URL).Replace(`import browser;
import io;
let b = browser.launch({"args": ["--no-sandbox"]});
let p = b.newPage();
p.goto("BASE/one");
io.println(p.waitForFunction("new Promise(r => setTimeout(() => r(!window.first && location.pathname), 500))"));
for (event in ["load", "domcontentloaded", "networkidle"]) {
    let r = p.goto("BASE/broken", {"waitUntil": event}) as dict<string, any>;
    io.println("${r["status"]} ${(r["headers"] as dict<string, any>)["X-Page"]} ${(r["url"] as string).endsWith("/broken")}");
}
try {
    p.goto("DEADHOST/");
} catch (Error e) {
    io.println(e.message.contains("ERR_CONNECTION_REFUSED"));
}
p.goto("BASE/two");
try {
    p.waitForFunction("missingName", {"timeoutMs": 5000});
} catch (Error e) {
    io.println(e.message.contains("missingName is not defined"));
}
p.close();
try {
    p.waitForFunction("false", {"timeoutMs": 5000});
} catch (Error e) {
    io.println(e instanceof TimeoutError);
}
b.close();
`))
	want := "/two\n500 broken true\n500 broken true\n500 broken true\ntrue\ntrue\nfalse\n"
	if ev != want || vm != want {
		t.Fatalf("output:\nevaluator: %q\nvm:        %q\nwant:      %q", ev, vm, want)
	}
}
