package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeIsolatedGeneratorDonors(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := `module gens;
let seen = 0;
let tags = ["a"];
export func count(int n): generator<int> {
    let i = 0;
    while (i < n) {
        seen = seen + 1;
        tags.push("t${seen}");
        yield i + seen;
        i = i + 1;
    }
}
export func maker(): callable {
    return func(int n): generator<int> {
        let i = 0;
        while (i < n) {
            seen = seen + 10;
            yield seen;
            i = i + 1;
        }
    };
}
export class Bag {
    func Bag() {}
    func each(int n): generator<int> {
        let i = 0;
        while (i < n) {
            seen = seen + 100;
            yield seen;
            i = i + 1;
        }
    }
}
export func state(): string {
    return "${seen} ${tags}";
}
`
	if err := os.WriteFile(filepath.Join(dir, "gens.gb"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestParityIsolatedRequestsConsumeImportedGenerators(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeIsolatedGeneratorDonors(t), `import io;
import http;
import async;
import gens;
func handler(dict<string, any> req): dict<string, any> {
    let g = gens.count(3);
    let got = [];
    for (int v in g) {
        got.push(v);
    }
    let lazy = async.run(() => {
        let out = [];
        for (int v in gens.count(2)) {
            out.push(v);
        }
        return out;
    }).await();
    let made = gens.maker()(2);
    let fromClosure = [];
    for (int v in made) {
        fromClosure.push(v);
    }
    let fromMethod = [];
    for (int v in gens.Bag().each(2)) {
        fromMethod.push(v);
    }
    return {"status": 200, "body": "${got} ${lazy} ${fromClosure} ${fromMethod} ${gens.state()}", "headers": {}};
}
func fire(string base, string first): int {
    let tasks = [];
    for (int i in range(8)) {
        tasks.push(async.run(() => http.get(base + "/").text()));
    }
    let all = async.all(tasks).await();
    return all.filter((string s) => s == first).length();
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
let first = http.get(base + "/").text();
io.println(first);
io.println(fire(base, first));
http.close(server);
io.println("program: ${gens.state()}");
`)
	want := "[1, 3, 5] [4, 6] [15, 25] [125, 225] 225 [\"a\", \"t1\", \"t2\", \"t3\", \"t4\", \"t5\"]\n9\nprogram: 0 [\"a\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
