package main

import "testing"

func TestCollectionCastSites_AcrossCachedAndBuiltPaths(t *testing.T) {
	lib := `module lib;
export class Part {
    func Part() {}
}
export func parts(): any {
    return [Part(), Part()];
}
`
	app := `module app;
import io;
import lib;
func size(dict<string,any> d): int {
    return d.length();
}
func attempt(callable f): string {
    try {
        return "${f()}";
    } catch (TypeError e) {
        return e.message;
    }
}
export func main(list<string> args): int {
    for (int i = 0; i < 2; i++) {
        any row = {"id": i, "tags": [1]};
        dict<string, any> d = row as dict<string, any>;
        io.println(size(d));
        any bad = {"id": "x"};
        io.println(attempt(() => bad as dict<string, int>));
        io.println(attempt(() => (lib.parts() as list<lib.Part>).length()));
        any shared = [1];
        list<int> view = shared as list<int>;
        io.println(attempt(() => (shared as list<any>).push("s")));
    }
    return 0;
}
`
	round := "2\ncannot cast dict to dict<string, int>: [\"id\"] is string, not int\n2\ncannot push string to list<int>\n"
	want := round + round
	for _, lane := range projectLanes(t, map[string]string{"lib.gb": lib, "app.gb": app}) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}
