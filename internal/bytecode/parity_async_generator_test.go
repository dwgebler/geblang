package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const asyncGeneratorDonor = `module asyncgendonor;
export async func items(): generator<int> { yield 1; yield 2; }
export class Src {
    async func each(): generator<string> { yield "p"; yield "q"; }
    static async func all(): generator<string> { yield "s"; }
}
`

func TestParityAsyncFunctionWithYieldIsGenerator(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "asyncgendonor.gb"), []byte(asyncGeneratorDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import asyncgendonor;
async func later(int v): int { return v * 10; }
async func nums(int n): generator<int> {
    for (i in [1, 2, 3]) { if (i > n) { return; } yield await later(i); }
}
func deco(any f): any { return f; }
@deco
async func decorated(): generator<int> { yield 5; }
enum E { A; async func vals(): generator<int> { yield 3; } }
class Sub extends asyncgendonor.Src {}
func outer(): list<int> {
    async func inner(): generator<int> { yield 4; }
    return [x for x in inner()];
}
async func consume(): int {
    int s = 0;
    for (x in nums(3)) { s += x; }
    return s;
}
let lit = async func(): generator<int> { yield 9; };
io.println(typeof(nums(2)));
io.println([x for x in nums(2)]);
io.println(typeof(decorated()));
io.println([x for x in decorated()]);
io.println([x for x in E.A.vals()]);
io.println([x for x in asyncgendonor.items()]);
io.println([x for x in Sub().each()]);
let bound = Sub().each;
io.println([x for x in bound()]);
io.println([x for x in asyncgendonor.Src.all()]);
io.println(outer());
io.println([x for x in lit()]);
io.println(await consume());
let g = nums(3);
io.println(g.next());
g.close();
io.println(g.done());
`)
	want := "generator\n[10, 20]\ngenerator\n[5]\n[3]\n[1, 2]\n[\"p\", \"q\"]\n[\"p\", \"q\"]\n[\"s\"]\n[4]\n[9]\n60\n10\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
