package main

import "testing"

func TestIsolatedRequestsCopyImportedModuleGlobals_AcrossCachedAndBuiltPaths(t *testing.T) {
	leaf := `module leaf;
let n = 0;
export func bump(): int {
    n = n + 1;
    return n;
}
export func get(): int {
    return n;
}
`
	lib := `module lib;
import leaf;
export let n = 0;
callable cb = () => 0;
export func bump(): string {
    n = n + 1;
    return "${n}:${leaf.bump()}";
}
func twice(any next): any {
    return func(): int {
        next();
        return next();
    };
}
@twice
export func twiceBump(): int {
    n = n + 1;
    return n;
}
export func setCb(callable f): void {
    cb = f;
}
export func handler(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": "${cb()} ${bump()}", "headers": {}};
}
export class Box {
    static int count = 0;
    func Box() {}
    func mbump(): int {
        n = n + 1;
        return n;
    }
    static func sbump(): int {
        Box.count = Box.count + 1;
        return Box.count;
    }
}
export interface Bumper {
    func ibump(): int {
        n = n + 1;
        return n;
    }
}
`
	late := `module late;
import io;
let n = 0;
init {
    io.println("late init");
}
export func bump(): int {
    n = n + 1;
    return n;
}
`
	app := `module app;
import io;
import http;
import lib;
import leaf;
int hits = 0;
class Mine implements lib.Bumper {
    func Mine() {}
}
let box = lib.Box();
let mine = Mine();
func handler(dict<string, any> req): dict<string, any> {
    import late;
    return {"status": 200, "body": "${lib.bump()} ${box.mbump()} ${lib.Box.sbump()} ${mine.ibump()} ${late.bump()} ${lib.twiceBump()} ${lib.n}", "headers": {}};
}
func later(): int {
    import late;
    return late.bump();
}
export func main(list<string> args): int {
    let server = http.listen("127.0.0.1:0", handler);
    let base = "http://" + http.serverAddr(server);
    io.println(http.get(base + "/").text());
    io.println(http.get(base + "/").text());
    http.close(server);
    lib.setCb(func(): int {
        hits = hits + 1;
        return hits;
    });
    let libServer = http.listen("127.0.0.1:0", lib.handler);
    let libBase = "http://" + http.serverAddr(libServer);
    io.println(http.get(libBase + "/").text());
    io.println(http.get(libBase + "/").text());
    http.close(libServer);
    io.println("${hits} ${lib.n} ${lib.Box.count} ${leaf.get()} ${later()}");
    return 0;
}
`
	want := "late init\n1:1 2 1 3 1 5 5\nlate init\n1:1 2 1 3 1 5 5\n1 1:1\n1 1:1\nlate init\n0 0 0 0 1\n"
	for _, lane := range projectLanes(t, map[string]string{"leaf.gb": leaf, "lib.gb": lib, "late.gb": late, "app.gb": app}) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}
