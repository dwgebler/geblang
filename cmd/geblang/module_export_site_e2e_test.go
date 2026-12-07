package main

import "testing"

func TestModuleExportSiteReads_AcrossCachedAndBuiltPaths(t *testing.T) {
	lib := `module lib;
export let limit = 3;
export let live = 0;
export let tags = [1];
export func bump(): int {
    live = live + 1;
    return live;
}
export func grow(): int {
    tags.push(tags.length() + 1);
    return tags.length();
}
init {
    live = 10;
}
`
	app := `module app;
import io;
import http;
import lib;
from lib import live;
func steps(): generator<int> {
    for (int i = 0; i < 2; i++) {
        yield lib.live;
    }
}
func handler(dict<string, any> req): dict<string, any> {
    int sum = 0;
    let seen = [];
    for (int i = 0; i < 2; i++) {
        sum = sum + lib.limit;
        lib.bump();
        lib.grow();
        seen.push(lib.live);
        seen.push(lib.tags.length());
    }
    return {"status": 200, "body": "${sum} ${seen}", "headers": {}};
}
export func main(list<string> args): int {
    int total = 0;
    for (int i = 0; i < 3; i++) {
        total = total + lib.limit;
        lib.bump();
        io.println("${lib.live} ${live}");
    }
    for (int v in steps()) {
        lib.bump();
        io.println(v);
    }
    let server = http.listen("127.0.0.1:0", handler);
    let base = "http://" + http.serverAddr(server);
    io.println(http.get(base + "/").text());
    io.println(http.get(base + "/").text());
    http.close(server);
    io.println("${total} ${lib.live} ${lib.tags}");
    return 0;
}
`
	want := "11 11\n12 12\n13 13\n13\n14\n6 [16, 2, 17, 3]\n6 [16, 2, 17, 3]\n9 15 [1]\n"
	for _, lane := range projectLanes(t, map[string]string{"lib.gb": lib, "app.gb": app}) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}
