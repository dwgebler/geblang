package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const requestHandlerProbe = `
func probe(string label, callable handler): void {
    let server = http.listen("127.0.0.1:0", handler);
    let r = http.get("http://" + http.serverAddr(server) + "/p");
    io.println("${label}: ${r.status()} ${r.text()}");
    http.close(server);
}
`

func TestParityHTTPHandler_MethodValuesWithRequestParameterGetRequest(t *testing.T) {
	// Arrange
	source := `import io;
import http;
func deco(callable f): callable {
    return f;
}
class H {
    func ok(Request req): any { return "H.ok ${typeof(req)} ${req.path}"; }
    func nul(?Request req): any { return "H.nul ${typeof(req)}"; }
    @deco
    func decorated(Request req): any { return "H.decorated ${typeof(req)}"; }
    static func st(Request req): any { return "H.st ${typeof(req)}"; }
    func viaThis(): callable { return this.ok; }
}
class Sub extends H {}
class Box<T> {
    func ok(Request req): any { return "Box.ok ${typeof(req)}"; }
}
` + requestHandlerProbe + `
probe("this", H().viaThis());
probe("bound", H().ok);
probe("inherited", Sub().ok);
probe("nullable method", H().nul);
probe("decorated method", H().decorated);
probe("static", H.st);
probe("generic", Box<int>().ok);
probe("nullable closure", func(?Request req): any { return "closure ${typeof(req)}"; });
probe("dict", func(dict<string, any> req): any { return "dict ${typeof(req)}"; });
`
	want := "this: 200 H.ok Request /p\n" +
		"bound: 200 H.ok Request /p\n" +
		"inherited: 200 H.ok Request /p\n" +
		"nullable method: 200 H.nul Request\n" +
		"decorated method: 200 H.decorated Request\n" +
		"static: 200 H.st Request\n" +
		"generic: 200 Box.ok Request\n" +
		"nullable closure: 200 closure Request\n" +
		"dict: 200 dict dict\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}

func TestParityHTTPHandler_CrossModuleMethodValuesGetRequest(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	module := `module handlers;
export func remoteFn(Request req): any { return "remoteFn ${typeof(req)}"; }
export class RemoteH {
    func ok(Request req): any { return "RemoteH.ok ${typeof(req)}"; }
    static func st(Request req): any { return "RemoteH.st ${typeof(req)}"; }
}
export class RemoteSub extends RemoteH {}
`
	if err := os.WriteFile(filepath.Join(dir, "handlers.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import http;
import handlers;
class LocalSub extends handlers.RemoteH {}
` + requestHandlerProbe + `
probe("function", handlers.remoteFn);
probe("bound", handlers.RemoteH().ok);
probe("inherited", handlers.RemoteSub().ok);
probe("local subclass", LocalSub().ok);
probe("static", handlers.RemoteH.st);
`
	want := "function: 200 remoteFn Request\n" +
		"bound: 200 RemoteH.ok Request\n" +
		"inherited: 200 RemoteH.ok Request\n" +
		"local subclass: 200 RemoteH.ok Request\n" +
		"static: 200 RemoteH.st Request\n"

	// Act
	eval, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
