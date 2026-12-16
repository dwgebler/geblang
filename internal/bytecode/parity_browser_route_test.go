package bytecode_test

import (
	"testing"

	"geblang/internal/cdp"
	"geblang/internal/native"
)

func TestParityBrowserRouteHandlerSharesProgramState(t *testing.T) {
	if cdp.FindChrome() == "" {
		t.Skip("no Chrome available (set GEBLANG_CHROME)")
	}
	native.SetBrowserEnabled(true)
	defer native.SetBrowserEnabled(false)
	prog := `
import browser;
import io;

class Tally {
    list<string> seen = [];
}

let tally = Tally();
let b = browser.launch({"args": ["--no-sandbox"]});
let p = b.newPage();
p.route("*/api/*", func(dict<string, any> req): ?dict<string, any> {
    tally.seen.push(req["method"] as string);
    return {"status": 200, "headers": {"Content-Type": "text/plain"}, "body": "stubbed"};
});
p.goto("http://example.invalid/api/users");
io.println(p.evaluate("document.body.innerText") as string);
b.close();
io.println(tally.seen);
`
	want := "stubbed\n[\"GET\"]\n"
	ev, vm := parityOutputsStdlib(t, prog)
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q\nVM=%q\nwant %q", ev, vm, want)
	}
}
