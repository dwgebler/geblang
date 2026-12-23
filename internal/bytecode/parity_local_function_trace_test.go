package bytecode_test

import "testing"

func TestParityLocalFunctionRecursion_TraceListsEachFrameOnce(t *testing.T) {
	// Arrange
	source := `import io;
func frames(Error e): string {
    list<string> out = [];
    for (fr in e.stackTrace().frames()) { out.push("${fr.function()}:${fr.line()}"); }
    return out.join(" ");
}
func single(): string {
    func f(int n): int {
        if (n == 3) { throw ValueError("boom"); }
        return f(n + 1);
    }
    try { f(0); } catch (ValueError e) { return frames(e); }
    return "";
}
func overloaded(): string {
    func f(int n): int {
        if (n == 3) { throw ValueError("boom"); }
        return f(n + 1);
    }
    func f(string s): int { return 0; }
    try { f(0); } catch (ValueError e) { return frames(e); }
    return "";
}
class Walker {
    func walk(): string {
        func f(int n): int {
            if (n == 3) { throw ValueError("boom"); }
            return [n + 1].map(f)[0];
        }
        try { f(0); } catch (ValueError e) { return frames(e); }
        return "";
    }
}
io.println(single());
io.println(overloaded());
io.println(Walker().walk());
`
	want := "f:9 f:10 f:10 f:10 single:12 <top level>:34\n" +
		"f:17 f:18 f:18 f:18 overloaded:21 <top level>:35\n" +
		"f:27 f:28 f:28 f:28 Walker.walk:30 <top level>:36\n"

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}

func TestParityLocalFunctionRecursion_DepthLimitFailsOnlyTheRequest(t *testing.T) {
	// Arrange
	source := `import io;
import http;
func handler(dict<string, any> r): dict<string, any> {
    if (r["path"] == "/deep") {
        func f(int n): int { return f(n + 1); }
        return {"status": 200, "body": "${f(0)}"};
    }
    return {"status": 200, "body": "ok"};
}
let server = http.listen("127.0.0.1:0", handler);
string url = "http://" + http.serverAddr(server);
io.println(http.get(url + "/deep").status);
io.println(http.get(url + "/").body);
http.close(server);
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if want := "500\nok\n"; eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
