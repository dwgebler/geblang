package bytecode_test

import "testing"

func TestParityIsolatedHandlerNDArrayCopyOnWrite(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import async;
import ndarray as nd;
let grid = nd.array([[1.0, 2.0], [3.0, 4.0]]);
let lower = grid.slice([[1, 2]]);
let ints = nd.arange(0, 4);
func handler(dict<string, any> req): dict<string, any> {
    string path = req["path"] as string;
    if (path == "/write") {
        lower.set([0, 0], 30.0);
        let late = grid.t();
        late.set([1, 0], 20.0);
        ints.set([0], 9);
        return {"status": 200, "body": "${grid.toList()} ${lower.toList()} ${late.toList()} ${ints.toList()}", "headers": {}};
    }
    return {"status": 200, "body": "${grid.toList()} ${lower.toList()} ${ints.toList()}", "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/write").text());
io.println(http.get(base + "/read").text());
let both = async.all([async.run(() => http.get(base + "/write").text()), async.run(() => http.get(base + "/write").text())]).await();
io.println(both[0] == both[1]);
http.close(server);
io.println("${grid.toList()} ${lower.toList()} ${ints.toList()}");
`)
	want := "[[1, 20], [30, 4]] [[30, 4]] [[1, 30], [20, 4]] [9, 1, 2, 3]\n" +
		"[[1, 2], [3, 4]] [[3, 4]] [0, 1, 2, 3]\n" +
		"true\n" +
		"[[1, 2], [3, 4]] [[3, 4]] [0, 1, 2, 3]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
