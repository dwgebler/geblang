package bytecode_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"geblang/internal/cdp"
	"geblang/internal/native"
)

func TestParityBrowserFollowsPageThatRedirectsItself(t *testing.T) {
	if cdp.FindChrome() == "" {
		t.Skip("no Chrome available (set GEBLANG_CHROME)")
	}
	native.SetBrowserEnabled(true)
	defer native.SetBrowserEnabled(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/replace":
			_, _ = w.Write([]byte("<script>location.replace('/end')</script>"))
		case "/chain":
			_, _ = w.Write([]byte("<script>location.replace('/replace')</script>"))
		case "/link":
			_, _ = w.Write([]byte("<title>link</title><a href='/chain'>go</a>"))
		case "/stuck.png":
			<-r.Context().Done()
		case "/never":
			_, _ = w.Write([]byte("<title>never</title><img src='/stuck.png'>"))
		default:
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte("<title>end</title>"))
		}
	}))
	defer srv.Close()
	ev, vm := parityOutputsStdlib(t, strings.ReplaceAll(`import browser;
import io;
let b = browser.launch({"args": ["--no-sandbox"]});
let p = b.newPage();
for (path in ["replace", "chain"]) {
    let r = p.goto("BASE/" + path, {"timeoutMs": 20000}) as dict<string, any>;
    io.println("${(r["url"] as string).endsWith("/end")} ${r["status"]} ${p.title()}");
}
p.goto("BASE/link");
p.click("a");
p.waitForNavigation({"timeoutMs": 20000});
io.println(p.title());
p.goBack({"timeoutMs": 20000});
io.println(p.title());
try {
    p.goto("BASE/never", {"timeoutMs": 700});
} catch (TimeoutError e) {
    io.println(e.message);
}
b.close();
`, "BASE", srv.URL))
	want := "true 202 end\ntrue 202 end\nend\nlink\npage did not reach load in time\n"
	if ev != want || vm != want {
		t.Fatalf("self-redirecting pages:\nevaluator: %q\nvm:        %q\nwant:      %q", ev, vm, want)
	}
}
