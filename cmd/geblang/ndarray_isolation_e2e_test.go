package main

import "testing"

func TestIsolatedHandlerNDArrayCopyOnWrite_AcrossCachedAndBuiltPaths(t *testing.T) {
	donor := `module donor;
import ndarray as nd;
let grid = nd.array([[1.0, 2.0], [3.0, 4.0]]);
let lower = grid.slice([[1, 2]]);
export func handler(dict<string, any> req): dict<string, any> {
    if ((req["path"] as string) == "/write") {
        lower.set([0, 0], 30.0);
        let late = grid.t();
        late.set([1, 0], 20.0);
        return {"status": 200, "body": "${grid.toList()} ${late.toList()}", "headers": {}};
    }
    return {"status": 200, "body": "${grid.toList()}", "headers": {}};
}
export func snapshot(): string {
    return "${grid.toList()} ${lower.toList()}";
}
`
	app := `module app;
import io;
import http;
import donor;
export func main(list<string> args): int {
    let server = http.listen("127.0.0.1:0", donor.handler);
    let base = "http://" + http.serverAddr(server);
    io.println(http.get(base + "/write").text());
    io.println(http.get(base + "/read").text());
    http.close(server);
    io.println(donor.snapshot());
    return 0;
}
`
	want := "[[1, 20], [30, 4]] [[1, 30], [20, 4]]\n[[1, 2], [3, 4]]\n[[1, 2], [3, 4]] [[3, 4]]\n"
	for _, lane := range projectLanes(t, map[string]string{"donor.gb": donor, "app.gb": app}) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}
