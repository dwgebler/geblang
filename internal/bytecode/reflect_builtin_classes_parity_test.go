package bytecode_test

import "testing"

func TestParityReflectReportsBuiltinClasses(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import reflect;
import http as web;
import test;
class Local {}
class Holder { web.Request req; }
func handle(web.Request req, Local local): web.Response { return null as web.Response; }
let ps = reflect.parameters(handle);
io.println(["${ps[0]["class"]}", "${ps[1]["class"]}", "${reflect.returnClass(handle)["class"]}", "${reflect.fields(Holder)[0]["class"]}"]);
io.println([reflect.isBuiltin(ps[0]["class"]), reflect.isBuiltin(Local), reflect.isBuiltin(test.Test), "${reflect.parentClass(Local)}"]);
`)
	want := "[\"<class Request>\", \"<class Local>\", \"<class Response>\", \"<class Request>\"]\n[true, false, true, \"null\"]\n"
	if ev != want || vm != want {
		t.Fatalf("reflect built-in classes:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
