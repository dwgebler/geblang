package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const droppedGeneratorsDonor = `module droppedgensdonor;
let keep = null;
func numbers(): generator<int> { yield 1; yield 2; }
export func spin(int n): void { for (i in 1..n) { keep = numbers(); (keep as generator<int>).next(); } }
`

const droppedGeneratorsPrelude = `import io;
import async;
import http;
import profile;
import droppedgensdonor as donor;
let keep = null;
int factor = 1;
int most = 0;
func watch(int i): void {
    if (i % 200 == 0) { int now = profile.memStats()["goroutines"]; if (now > most) { most = now; } }
}
func inner(): generator<int> { yield factor; yield factor; }
func middle(): generator<int> { for (x in inner()) { yield x; } }
func outer(): generator<int> { for (x in middle()) { yield x; } }
class Holder { func each(): generator<int> { yield 1; yield 2; } }
class Sub extends Holder { }
func spin(int n): void { for (i in 1..n) { keep = inner(); (keep as generator<int>).next(); watch(i); } }
`

func TestDroppedGeneratorsStayBounded(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "droppedgensdonor.gb"), []byte(droppedGeneratorsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, body string }{
		{"module variable", "spin(30000);"},
		{"task", "await async.run(func(): any { spin(30000); return null; });"},
		{"generator", "func g(): generator<int> { spin(30000); yield 1; }\ng().next();"},
		{"callback", "[1].map(func(int k): int { spin(30000); return k; });"},
		{"other module", "for (i in 1..30) { donor.spin(1000); watch(200); }"},
		{"inherited method", "for (i in 1..30000) { let g = Sub().each(); g.next(); watch(i); }"},
		{"nested in tasks", "let ts = [];\nfor (t in 1..4) { ts.push(async.run(func(): any { for (i in 1..4000) { let g = outer(); g.next(); if (t == 1) { watch(i); } } return null; })); }\nfor (t in ts) { await t; }"},
	}
	for _, c := range cases {
		ev, vm := parityOutputsModulesDir(t, dir, droppedGeneratorsPrelude+c.body+"\nio.println(most < 14000 ? \"bounded\" : \"${most}\");\n")
		if ev != "bounded\n" {
			t.Fatalf("%s: evaluator reached %s", c.name, ev)
		}
		if vm != "bounded\n" {
			t.Fatalf("%s: vm reached %s", c.name, vm)
		}
	}
}

func TestManyWaitingGeneratorsKeepSeeingModuleVariables(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "droppedgensdonor.gb"), []byte(droppedGeneratorsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := droppedGeneratorsPrelude + `int total = 0;
func adding(): generator<int> { for (i in 1..3) { total += factor; yield total; } }
let waiting = [];
await async.run(func(): any { for (i in 1..200) { let g = adding(); g.next(); waiting.push(g); } return null; });
io.println(total);
factor = 10;
for (g in waiting) { (g as generator<int>).next(); }
profile.gc();
for (g in waiting) { (g as generator<int>).next(); }
io.println(total);
let server = http.listen("127.0.0.1:0", func(http.Request request): http.Response {
    factor = 100;
    let own = [];
    for (i in 1..100) { let g = inner(); g.next(); own.push(g); }
    profile.gc();
    int sum = 0;
    for (g in own) { sum += (g as generator<int>).next(); }
    return http.response("${sum}");
});
io.println(http.get("http://" + http.serverAddr(server)).text());
http.close(server);
io.println(factor);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "200\n4200\n10000\n10\n"
	if ev != want {
		t.Fatalf("evaluator got %q", ev)
	}
	if vm != want {
		t.Fatalf("vm got %q", vm)
	}
}
