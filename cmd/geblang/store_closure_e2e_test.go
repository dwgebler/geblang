package main

import "testing"

func TestStoreCopiesClosureCaptures_AcrossCachedAndBuiltPaths(t *testing.T) {
	counters := `module counters;
int count = 0;
export func total(): int { return count; }
export func makeCounter(): callable {
    list<int> seen = [];
    return func(): string {
        count = count + 1;
        seen.push(count);
        return "${seen}";
    };
}
`
	app := `module app;
import io;
import store;
import counters;
export func main(list<string> args): int {
    let c = counters.makeCounter();
    c();
    let s = store.Store();
    s.set("c", c);
    let d = s.get("c");
    io.println("${d()} ${c()} ${counters.total()}");
    let e = s.get("c");
    io.println(e());
    return 0;
}
`
	want := "[1, 2] [1, 3] 3\n[1, 4]\n"
	for _, lane := range projectLanes(t, map[string]string{"counters.gb": counters, "app.gb": app}) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}
