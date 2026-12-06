package main

import "testing"

func TestCloneDeepClosuresShareModuleGlobals_AcrossCachedAndBuiltPaths(t *testing.T) {
	donor := `module donor;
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
import clone;
import donor;
int hits = 0;
func makeLocal(): callable {
    list<int> mine = [];
    return func(): string {
        hits = hits + 1;
        mine.push(hits);
        return "${mine}";
    };
}
export func main(list<string> args): int {
    let f = makeLocal();
    f();
    let g = clone.deep(f);
    io.println("${g()} ${f()} ${hits}");
    let c = donor.makeCounter();
    c();
    let d = clone.deep(c);
    io.println("${d()} ${c()} ${donor.total()}");
    return 0;
}
`
	want := "[1, 2] [1, 3] 3\n[1, 2] [1, 3] 3\n"
	for _, lane := range projectLanes(t, map[string]string{"donor.gb": donor, "app.gb": app}) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}
