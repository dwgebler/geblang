package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const entryNamingApp = `module app;

import io;
import reflect;
import entryhelper;

class Q {
    int v;
    list<Q> peers = [];
    func Q(int v) { this.v = v; }
}

enum Color { Red, Green }

class Box<T> {
    T item;
    func Box(T item) { this.item = item; }
}

func show(any action): void {
    try {
        io.println("ok ${action()}");
    } catch (Error e) {
        io.println(e.message);
    }
}

func takesQ(Q q): int { return q.v; }

export func main(list<string> args): int {
    any q = Q(1);
    any h = entryhelper.H();
    show(func(): any { return typeof(q); });
    show(func(): any { return [q, Color.Red]; });
    show(func(): any { return reflect.typeBindings(Box<Q>(q)); });
    show(func(): any { return reflect.typeBindings(Box<list<Color>>([Color.Red])); });
    show(func(): any { return reflect.className(q); });
    show(func(): any { return reflect.fields(q)[0]["type"]; });
    show(func(): any { return dump(q); });
    show(func(): any { return dump(Box<Q>(q)); });
    show(func(): any { return entryhelper.describe(Box<Q>(q)); });
    show(func(): any { return entryhelper.bindings(Box<Q>(q)); });
    show(func(): any { return takesQ(h); });
    show(func(): any { q.peers.push(h); return 0; });
    show(func(): any { return h as Q; });
    show(func(): any { return entryhelper.take(q); });
    show(func(): any { any b = Box<list<Q>>([q]); b.item.push(h); return 0; });
    show(func(): any { return entryhelper.Pair<Q>(q).first.v; });
    show(func(): any { return entryhelper.Pair<Q>(h); });
    show(func(): any { return entryhelper.alias(); });
    return 0;
}
`

const entryNamingHelper = `module entryhelper;

import reflect;

export type Label = string;

export class H {
    func H() {}
}

export class Pair<T> {
    T first;
    func Pair(T first) { this.first = first; }
}

export func describe(any v): string {
    return "${typeof(v)}";
}

export func bindings(any v): string {
    return "${reflect.typeBindings(v)}";
}

export func take(H h): int {
    return 1;
}

export func alias(): Label {
    return "label";
}
`

// TestEntryModuleNamingAcrossRunCacheAndBuild pins one spelling for entry-module types on every path, and that build and run sharing a cache dir leave each other's results intact.
func TestEntryModuleNamingAcrossRunCacheAndBuild(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml":   "name: entrynaming\nversion: 0.0.1\n",
		"app.gb":         entryNamingApp,
		"entryhelper.gb": entryNamingHelper,
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	want := `ok Q
ok [<Q>, Color.Red]
ok {"T": "Q"}
ok {"T": "list<Color>"}
ok Q
ok list<Q>
ok Q{peers: list[], v: int(1)}
ok Box{item: Q{peers: list[], v: int(1)}}
ok Box
ok {"T": "Q"}
takesQ expects Q for parameter 'q', got H
cannot push H to list<Q>
cannot cast H to Q
take expects H for parameter 'h', got Q
cannot push H to list<Q>
ok 1
Pair expects Q for parameter 'first', got H
ok label
`
	check := func(name, got string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: got\n%s\nwant\n%s", name, got, want)
		}
	}
	check("evaluator before any cache", run(bin, "--disable-vm", "app.gb"))
	check("cold VM", run(bin, "app.gb"))
	check("cached VM", run(bin, "app.gb"))
	if err := os.WriteFile(filepath.Join(dir, "script.gb"), []byte("import entryhelper;\nimport io;\nio.println(entryhelper.alias());\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run(bin, "entryhelper.gb"); got != "" {
		t.Fatalf("entryhelper as the program: %q", got)
	}
	if got := run(bin, "script.gb"); got != "label\n" {
		t.Fatalf("module after the same file ran as the program: %q", got)
	}
	out := filepath.Join(dir, "entrynaming")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", run(out))
	check("built binary, warm extraction", run(out))
	check("cached VM after build", run(bin, "app.gb"))
	check("evaluator after build", run(bin, "--disable-vm", "app.gb"))
}
