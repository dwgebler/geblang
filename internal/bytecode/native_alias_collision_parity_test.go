package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const nativeAliasCollisionModule = `module app.store;
import store as kv;

export class Store {
    kv.Store items;
    func Store() { this.items = kv.Store(); }
    func put(string key, any value): void { this.items.set(key, value); }
    func size(): int { return this.items.len(); }
}

export class Tagged extends Store {
    func tag(): string { return "tagged"; }
}
`

const nativeAliasCollisionSource = `import io;
import store as kv;
import app.store as store;
from store import Store as NativeStore;

class Local extends store.Tagged {}

let a = kv.Store();
a.set("a", 1);
io.println(a.get("a"));
a.delete("a");
io.println(a.len());
let b = NativeStore();
b.set("b", 2);
io.println(b.get("b"));
let c = store.Store();
c.put("c", 3);
io.println(c.size());
let d = Local();
d.put("d", 4);
io.println("${d.tag()} ${d.size()}");
`

func TestParityNativeAliasNextToSameNamedSourceModule(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app", "store.gb"), []byte(nativeAliasCollisionModule), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, nativeAliasCollisionSource)
	want := "1\n0\n2\n1\ntagged 1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
