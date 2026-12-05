package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckKeepsNativeAliasOverSameNamedSourceModule(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "appstore.gb", `module appstore;
import store as kv;
export class Store {
    kv.Store items;
    func Store() { this.items = kv.Store(); }
    func put(string key, any value): void { this.items.set(key, value); }
    func size(): int { return this.items.len(); }
}
`)
	main := `import store as kv;
import appstore as store;
from store import Store as NativeStore;
let a = kv.Store();
a.set("a", 1);
a.get("a");
a.delete("a");
let b = NativeStore();
b.set("b", 2);
let c = store.Store();
c.put("c", 3);
c.missing();
`
	_, diags := Source(filepath.Join(dir, "main.gb"), main, classCheckOpts(dir))
	var got []string
	for _, d := range diags {
		if !strings.Contains(d.String(), "unused-import") {
			got = append(got, d.String())
		}
	}
	want := "12:3: error[semantic]: store.Store has no method missing"
	if len(got) != 1 || !strings.Contains(got[0], want) {
		t.Fatalf("want only %q, got:\n%s", want, strings.Join(got, "\n"))
	}
	modPath := filepath.Join(dir, "appstore.gb")
	src, err := os.ReadFile(modPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, diags = Source(modPath, string(src), classCheckOpts(dir)); len(diags) != 0 {
		t.Fatalf("module diagnostics: %v", diags)
	}
}
