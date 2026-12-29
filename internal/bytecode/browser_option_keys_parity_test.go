package bytecode_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/cdp"
	"geblang/internal/native"
)

const reportOptions = `
func report(list<any> calls): void {
    for (f in calls) {
        try { f(); io.println("accepted"); }
        catch (ValueError e) { io.println(e.message); }
        catch (Error e) { io.println("other: " + e.message.split("\n")[0]); }
    }
}
`

func TestParityBrowser_RejectsUnknownOptionKeysBeforeStartingChrome(t *testing.T) {
	native.SetBrowserEnabled(true)
	defer native.SetBrowserEnabled(false)
	want := `browser.launch: unknown option "nope"
browser.launch: unknown option "headles"
browser.launch: unknown option 1
browser.launch viewport: unknown option "scale"
browser.compareImages: unknown option "treshold"
`
	ev, vm := parityOutputsStdlib(t, `import browser;
import bytes;
import io;
`+reportOptions+`
let none = bytes.fromString("");
report([
    func(): any { return browser.launch({"nope": 1}); },
    func(): any { return browser.launch({"headles": true, "executable": "/nowhere"}); },
    func(): any { return browser.launch({1: true}); },
    func(): any { return browser.launch({"viewport": {"width": 1, "height": 1, "scale": 2}}); },
    func(): any { return browser.compareImages(none, none, {"treshold": 1}); }
]);
`)
	if ev != want || vm != want {
		t.Fatalf("\nevaluator: %s\nvm:        %s\nwant:      %s", ev, vm, want)
	}
}

func TestParityBrowserLive_RejectsUnknownOptionKeysEverywhere(t *testing.T) {
	if cdp.FindChrome() == "" {
		t.Skip("no Chrome available (set GEBLANG_CHROME)")
	}
	native.SetBrowserEnabled(true)
	defer native.SetBrowserEnabled(false)
	want := `Browser.newContext: unknown option "nope"
Browser.newContext viewport: unknown option "nope"
Page.goto: unknown option "nope"
Page.reload: unknown option "nope"
Page.goBack: unknown option "nope"
Page.goForward: unknown option "nope"
Page.waitForNavigation: unknown option "nope"
Page.waitFor: unknown option "nope"
Page.waitForFunction: unknown option "nope"
Page.waitForRequest: unknown option "nope"
Page.waitForResponse: unknown option "nope"
Page.waitForDownload: unknown option "nope"
Page.click: unknown option "nope"
Page.click position: unknown option "z"
Page.mouseMove: unknown option "nope"
Page.mouseDown: unknown option "nope"
Page.mouseUp: unknown option "nope"
Page.mouseClick: unknown option "nope"
Page.drag: unknown option "nope"
Page.setViewport: unknown option "nope"
Page.emulateMedia: unknown option "nope"
Page.screenshot: unknown option "nope"
Page.screenshotBytes: unknown option "nope"
Page.screenshotBytes clip: unknown option "w"
Page.matchScreenshot: unknown option "nope"
Page.matchScreenshot: unknown option "format"
Page.pdf: unknown option "nope"
Page.pdf margins: unknown option "topp"
Page.startScreencast: unknown option "nope"
`
	ev, vm := parityOutputsStdlib(t, `import browser;
import io;
`+reportOptions+`
let b = browser.launch({"args": ["--no-sandbox"]});
let p = b.newPage();
p.setContent("<p id='x'>x</p>");
let bad = {"nope": 1};
report([
    func(): any { return b.newContext(bad); },
    func(): any { return b.newContext({"viewport": bad}); },
    func(): any { return p.goto("about:blank", bad); },
    func(): any { return p.reload(bad); },
    func(): any { return p.goBack(bad); },
    func(): any { return p.goForward(bad); },
    func(): any { return p.waitForNavigation(bad); },
    func(): any { return p.waitFor("#x", bad); },
    func(): any { return p.waitForFunction("1", bad); },
    func(): any { return p.waitForRequest("*", bad); },
    func(): any { return p.waitForResponse("*", bad); },
    func(): any { return p.waitForDownload(bad); },
    func(): any { return p.click("#x", bad); },
    func(): any { return p.click("#x", {"position": {"x": 1, "z": 1}}); },
    func(): any { return p.mouseMove(1, 1, bad); },
    func(): any { return p.mouseDown(bad); },
    func(): any { return p.mouseUp(bad); },
    func(): any { return p.mouseClick(1, 1, bad); },
    func(): any { return p.drag(1, 1, 2, 2, bad); },
    func(): any { return p.setViewport(100, 100, bad); },
    func(): any { return p.emulateMedia(bad); },
    func(): any { return p.screenshot("/nowhere/x.png", bad); },
    func(): any { return p.screenshotBytes(bad); },
    func(): any { return p.screenshotBytes({"clip": {"x": 0, "y": 0, "w": 1, "h": 1}}); },
    func(): any { return p.matchScreenshot("/nowhere/x.png", bad); },
    func(): any { return p.matchScreenshot("/nowhere/x.png", {"format": "jpeg"}); },
    func(): any { return p.pdf("/nowhere/x.pdf", bad); },
    func(): any { return p.pdf("/nowhere/x.pdf", {"margins": {"topp": 1}}); },
    func(): any { return p.startScreencast("/nowhere", bad); }
]);
b.close();
`)
	if ev != want || vm != want {
		t.Fatalf("\nevaluator: %s\nvm:        %s\nwant:      %s", ev, vm, want)
	}
}

func TestParityBrowserLive_AcceptsEveryDocumentedOption(t *testing.T) {
	chrome := cdp.FindChrome()
	if chrome == "" {
		t.Skip("no Chrome available (set GEBLANG_CHROME)")
	}
	native.SetBrowserEnabled(true)
	defer native.SetBrowserEnabled(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			w.Header().Set("Content-Disposition", "attachment; filename=f.txt")
		}
		_, _ = w.Write([]byte("<p id='x'>x</p><a id='d' href='/file'>d</a>"))
	}))
	defer srv.Close()
	source := strings.NewReplacer("BASE", srv.URL, "DIR", filepath.ToSlash(t.TempDir()), "CHROME", chrome).Replace(`import browser;
import io;
` + reportOptions + `
let view = {"width": 300, "height": 200, "deviceScaleFactor": 1, "mobile": false};
let b = browser.launch({"executable": "CHROME", "headless": true, "args": ["--no-sandbox"], "timeoutMs": 20000, "viewport": view});
let c = b.newContext({"viewport": view, "userAgent": "UA", "locale": "de-DE", "timezone": "UTC"});
let p = c.newPage();
let nav = {"waitUntil": "load", "timeoutMs": 20000};
let time = {"timeoutMs": 20000};
let button = {"button": "left", "clickCount": 1};
let clip = {"x": 0, "y": 0, "width": 5, "height": 5};
report([
    func(): any { return p.goto("BASE/", nav); },
    func(): any { return p.waitForRequest("*", time); },
    func(): any { return p.waitForResponse("*", time); },
    func(): any { p.evaluate("setTimeout(() => { location = '/two' }, 0); null"); return p.waitForNavigation(nav); },
    func(): any { return p.reload(nav); },
    func(): any { return p.goBack(nav); },
    func(): any { return p.goForward(nav); },
    func(): any { return p.waitFor("#x", {"state": "visible", "timeoutMs": 20000}); },
    func(): any { return p.waitForFunction("1", {"timeoutMs": 20000, "pollMs": 5}); },
    func(): any { return p.click("#x", {"button": "left", "clickCount": 1, "position": {"x": 1, "y": 1}}); },
    func(): any { return p.mouseMove(1, 1, {"steps": 2}); },
    func(): any { return p.mouseDown(button); },
    func(): any { return p.mouseUp(button); },
    func(): any { return p.mouseClick(1, 1, button); },
    func(): any { return p.drag(1, 1, 2, 2, {"steps": 2}); },
    func(): any { return p.setViewport(300, 200, {"deviceScaleFactor": 1, "mobile": false}); },
    func(): any { return p.emulateMedia({"media": "screen", "colorScheme": "dark", "reducedMotion": "reduce"}); },
    func(): any { return p.screenshot("DIR/a.jpg", {"selector": "#x", "format": "jpeg", "quality": 50, "omitBackground": false}); },
    func(): any { return p.screenshotBytes({"fullPage": true}); },
    func(): any { return p.screenshotBytes({"clip": clip}); },
    func(): any { return p.matchScreenshot("DIR/b.png", {"clip": clip, "omitBackground": true, "maxDiffRatio": 0.5, "threshold": 0.1, "update": true, "diffPath": "DIR/d.png", "actualPath": "DIR/e.png"}); },
    func(): any { return p.matchScreenshot("DIR/b.png", {"fullPage": true}); },
    func(): any { return browser.compareImages("DIR/a.jpg", "DIR/b.png", {"threshold": 0.1, "diffPath": "DIR/f.png"}); },
    func(): any { return p.pdf("DIR/a.pdf", {"landscape": true, "printBackground": true, "preferCSSPageSize": false, "scale": 1, "paperWidth": 5, "paperHeight": 5, "margins": {"top": 0, "bottom": 0, "left": 0, "right": 0}, "pageRanges": "1"}); },
    func(): any { return p.startScreencast("DIR/cast", {"format": "png", "quality": 50, "everyNthFrame": 1}); },
    func(): any { return p.stopScreencast(); },
    func(): any { p.setDownloadPath("DIR"); p.click("#d"); return p.waitForDownload(time); }
]);
b.close();
`)
	want := strings.Repeat("accepted\n", 27)
	ev, vm := parityOutputsStdlib(t, source)
	if ev != want || vm != want {
		t.Fatalf("\nevaluator: %s\nvm:        %s\nwant:      %s", ev, vm, want)
	}
}

func TestParityBrowserLive_WaitForReportsABrokenSelectorButRidesOutNavigation(t *testing.T) {
	if cdp.FindChrome() == "" {
		t.Skip("no Chrome available (set GEBLANG_CHROME)")
	}
	native.SetBrowserEnabled(true)
	defer native.SetBrowserEnabled(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/9" {
			_, _ = w.Write([]byte("<p id='end'>end</p>"))
			return
		}
		next := string(rune(r.URL.Path[1]) + 1)
		_, _ = w.Write([]byte("<script>setTimeout(() => { location = '/" + next + "' }, 10)</script>"))
	}))
	defer srv.Close()
	want := strings.Repeat("other: Page.waitFor: SyntaxError: Failed to execute 'querySelector' on 'Document': 'p[[' is not a valid selector.\n", 4) +
		"other: Page.waitFor: SyntaxError: Failed to execute 'querySelector' on 'Document': The provided selector is empty.\nend\n"
	ev, vm := parityOutputsStdlib(t, strings.ReplaceAll(`import browser;
import io;
`+reportOptions+`
let b = browser.launch({"args": ["--no-sandbox"]});
let p = b.newPage();
report([
    func(): any { return p.waitFor("p[["); },
    func(): any { return p.waitFor("p[[", 600000); },
    func(): any { return p.waitFor("p[[", {"state": "detached"}); },
    func(): any { return p.waitFor("p[[", {"state": "hidden"}); },
    func(): any { return p.waitFor(""); }
]);
p.goto("BASE/0", {"waitUntil": "domcontentloaded"});
p.waitFor("#end", 20000);
io.println(p.text("#end"));
b.close();
`, "BASE", srv.URL))
	if ev != want || vm != want {
		t.Fatalf("\nevaluator: %s\nvm:        %s\nwant:      %s", ev, vm, want)
	}
}
