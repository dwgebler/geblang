package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const callbackClosureFramesDonor = `module cbframesdonor;
import collections;
export func viaMap(int n): int {
    if (n == 0) { throw ValueError("bottom"); }
    return [n].map(func(int x): int { return viaMap(x - 1); })[0];
}
export func lazyEach(list<int> xs, callable f): void {
    for (x in collections.lazyMap(xs, f)) {}
}
`

func TestParityCallbackClosureFrames(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cbframesdonor.gb"), []byte(callbackClosureFramesDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import collections;
import cbframesdonor;
func viaMap(int n): int {
    if (n == 0) { throw ValueError("bottom"); }
    return [n].map(func(int x): int { return viaMap(x - 1); })[0];
}
func viaSort(int n): int {
    if (n == 0) { throw ValueError("sort"); }
    return [n].sortBy(func(int x): int { return viaSort(x - 1); })[0];
}
func lazyThrow(): void {
    for (x in collections.lazyMap([1], func(int v): int { throw ValueError("lazy"); })) {}
}
class Walker {
    func walk(int n): int {
        if (n == 0) { throw ValueError("method"); }
        return [n].map(func(int x): int { return this.walk(x - 1); })[0];
    }
}
func show(callable f): void {
    try { f(); } catch (Error e) {
        io.println(["${fr.function()}:${fr.line()}" for fr in e.stackTrace().frames()]);
    }
}
show(func(): void { viaMap(2); });
show(func(): void { viaSort(1); });
show(func(): void { lazyThrow(); });
show(func(): void { Walker().walk(1); });
show(func(): void { cbframesdonor.viaMap(1); });
show(func(): void { cbframesdonor.lazyEach([1], func(int v): int { throw ValueError("cb"); }); });
class S {
    int n;
    func S(int n) { this.n = n; }
    func __string(): string {
        if (this.n == 0) { return "x"; }
        return [1].map(func(int v): string { return "${S(this.n - 1)}"; })[0];
    }
}
io.println("${S(300)}");
`)
	want := `["viaMap:5", "<closure>:6", "viaMap:6", "<closure>:6", "viaMap:6", "<closure>:26", "show:22", "<top level>:26"]
["viaSort:9", "<closure>:10", "viaSort:10", "<closure>:27", "show:22", "<top level>:27"]
["<closure>:13", "lazyThrow:13", "<closure>:28", "show:22", "<top level>:28"]
["Walker.walk:17", "<closure>:18", "Walker.walk:18", "<closure>:29", "show:22", "<top level>:29"]
["viaMap:4", "<closure>:5", "viaMap:5", "<closure>:30", "show:22", "<top level>:30"]
["<closure>:31", "lazyEach:8", "<closure>:31", "show:22", "<top level>:31"]
x
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
