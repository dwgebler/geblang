package bytecode_test

import (
	"path/filepath"
	"testing"
)

func TestParityCallbackAndReturnTraceFrames(t *testing.T) {
	stdlib, err := filepath.Abs("../../stdlib")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, stdlib, `import io;
import http;
import web;
func raw(any x): any { return x; }
func names(Error e): list<string> {
    list<string> out = [];
    for (f in e.stackTrace().toList()) { out.push(((f as dict<string, any>)["function"] as string) + ":" + (((f as dict<string, any>)["line"]) as string)); }
    return out;
}
func dispatch(any app): void { web.handle(app, {"method": "GET", "path": "/"}); }
func badReturn(): int { return raw("s"); }
let app = web.new();
web.get(app, "/", func(dict<string, any> r): dict<string, any> { throw RuntimeError("boom"); });
try { dispatch(app); } catch (Error e) { io.println(names(e)); }
try { badReturn(); } catch (Error e) { io.println(names(e)); }
`)
	want := "[\"<closure>:13\", \"dispatch:10\", \"<top level>:14\"]\n[\"badReturn:11\", \"<top level>:15\"]\n"
	if ev != want || vm != want {
		t.Fatalf("trace frames:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
