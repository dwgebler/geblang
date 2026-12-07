package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const collectionCastSiteSource = `import io;
import castdonor as cd;

class C {
    int v = 0;
    func C(int v) { this.v = v; }
}

class D extends C {
    func D(int v) { parent(v); }
}

enum Color { Red, Green }

func attempt(string label, callable f): void {
    try {
        io.println("${label}: ${f()}");
    } catch (TypeError e) {
        io.println("${label}: ${e.message}");
    }
}

any a1 = {"id": 1, "n": 2};
attempt("dsi", () => a1 as dict<string, int>);
any a2 = {"id": 1, "n": "x"};
attempt("dsi-bad", () => a2 as dict<string, int>);
any a3 = {1: 1};
attempt("dsa-badkey", () => a3 as dict<string, any>);
attempt("dsa", () => ({"x": 1, "y": [1]} as dict<string, any>));
any l1 = [C(1), D(2)];
attempt("lc", () => (l1 as list<C>).length());
attempt("ld-bad", () => l1 as list<D>);
any l2 = [1, null, 3];
attempt("lni", () => l2 as list<?int>);
attempt("li-bad", () => l2 as list<int>);
any l3 = [1, "a", 2];
attempt("lu", () => l3 as list<int | string>);
attempt("lu-bad", () => l3 as list<int | bool>);
any l4 = [Color.Red, Color.Green];
attempt("le", () => l4 as list<Color>);
attempt("le-bad", () => l4 as list<C>);
any n1 = {"a": [1, 2], "b": [3]};
attempt("nested", () => n1 as dict<string, list<int>>);
any n2 = {"a": [1, 2], "b": ["z"]};
attempt("nested-bad", () => n2 as dict<string, list<int>>);
any n3 = [{"k": 1}, {"k": "v"}];
attempt("nested-list-bad", () => n3 as list<dict<string, int>>);
list<int> tagged = [1, 2];
any t1 = tagged;
attempt("tagged", () => t1 as list<int>);
attempt("tagged-any", () => t1 as list<any>);
attempt("tagged-bad", () => t1 as list<string>);
any rc = [cd.Remote(1)];
attempt("remote", () => (rc as list<cd.Remote>).length());
attempt("remote-local-bad", () => rc as list<C>);
any lc = [C(5)];
attempt("local-remote-bad", () => lc as list<cd.Remote>);
any nu = null;
attempt("null-nullable", () => nu as ?list<int>);
attempt("null-bad", () => nu as list<int>);

any shared = [1, 2];
list<int> viewed = shared as list<int>;
viewed.push(3);
io.println(shared);
try {
    (shared as list<any>).push("s");
    io.println(shared);
} catch (TypeError e) {
    io.println(e.message);
}
any sd = {"a": 1};
dict<string, int> dv = sd as dict<string, int>;
try {
    (sd as dict<string, any>)["b"] = "x";
    io.println(sd);
} catch (TypeError e) {
    io.println(e.message);
}
any fresh = {"a": 1};
dict<string, any> fa = fresh as dict<string, any>;
fa["b"] = "x";
io.println(fresh);
try {
    (fresh as dict<string, int>)["c"] = 3;
    io.println(fresh);
} catch (TypeError e) {
    io.println(e.message);
}
any fl = [1];
list<any> la = fl as list<any>;
la.push("s");
io.println(fl);
for (int i = 0; i < 3; i++) {
    any raw = {"id": i, "name": "x", "tags": [1, 2], "meta": {"a": 1}};
    dict<string, any> d = raw as dict<string, any>;
    d["extra"] = [i];
    io.println(d.length());
    any rl = [i, i + 1];
    list<int> li = rl as list<int>;
    try {
        (rl as list<any>).push("q");
        io.println(rl);
    } catch (TypeError e) {
        io.println(e.message);
    }
}
`

const collectionCastSiteWant = `dsi: {"id": 1, "n": 2}
dsi-bad: cannot cast dict to dict<string, int>: ["n"] is string, not int
dsa-badkey: cannot cast dict to dict<string, any>: key 1 is int, not string
dsa: {"x": 1, "y": [1]}
lc: 2
ld-bad: cannot cast list to list<D>: [0] is C, not D
lni: [1, null, 3]
li-bad: cannot cast list to list<int>: [1] is null, not int
lu: [1, "a", 2]
lu-bad: cannot cast list to list<int | bool>: [1] is string, not int | bool
le: [Color.Red, Color.Green]
le-bad: cannot cast list to list<C>: [0] is Color, not C
nested: {"a": [1, 2], "b": [3]}
nested-bad: cannot cast dict to dict<string, list<int>>: ["b"][0] is string, not int
nested-list-bad: cannot cast list to list<dict<string, int>>: [1]["k"] is string, not int
tagged: [1, 2]
tagged-any: [1, 2]
tagged-bad: cannot cast list to list<string>: [0] is int, not string
remote: 1
remote-local-bad: cannot cast list to list<C>: [0] is Remote, not C
local-remote-bad: cannot cast list to list<castdonor.Remote>: [0] is C, not castdonor.Remote
null-nullable: null
null-bad: cannot cast null to list
[1, 2, 3]
cannot push string to list<int>
cannot assign string to dict<string, int>
{"a": 1, "b": "x"}
cannot cast dict to dict<string, int>: ["b"] is string, not int
[1, "s"]
5
cannot push string to list<int>
5
cannot push string to list<int>
5
cannot push string to list<int>
`

func TestParityCollectionCastsKeepResultsErrorsAndTags(t *testing.T) {
	dir := t.TempDir()
	donor := "module castdonor;\n\nexport class Remote {\n    int v = 0;\n    func Remote(int v) { this.v = v; }\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "castdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, collectionCastSiteSource)
	if ev != collectionCastSiteWant {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, collectionCastSiteWant)
	}
	if vm != collectionCastSiteWant {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, collectionCastSiteWant)
	}
}

const collectionCastBindingsSource = `import io;

type Ints = list<int>;

class Box<T> {
    func Box() {}
    func asList(any v): list<T> {
        return v as list<T>;
    }
}

func attempt(string label, callable f): void {
    try {
        io.println("${label}: ${f()}");
    } catch (TypeError e) {
        io.println("${label}: ${e.message}");
    }
}

func size(dict<string,any> d): int {
    return d.length();
}

let ib = Box<int>();
let sb = Box<string>();
let raw = Box();
for (int i = 0; i < 2; i++) {
    attempt("int-box", () => ib.asList([1, 2]));
    attempt("int-box-bad", () => ib.asList(["a"]));
    attempt("str-box", () => sb.asList(["a"]));
    attempt("str-box-bad", () => sb.asList([1]));
    attempt("raw-box", () => raw.asList([1, "a"]));
}
let inputs = [[1, 2], ["x"], {"a": 1}, null, [3]];
for (any v in inputs) {
    attempt("site", () => v as Ints);
}
for (int i = 0; i < 3; i++) {
    any d = {"id": i, "name": "x"};
    io.println(size(d as dict<string, any>));
    dict<string, any> typed = d as dict<string, any>;
    typed["more"] = [i];
    io.println(typed);
    any bad = {i: "k"};
    attempt("site-key", () => bad as dict<string, any>);
}
any nested = {"a": [{"x": 1}], "b": []};
dict<string, list<dict<string, int>>> nd = nested as dict<string, list<dict<string, int>>>;
try {
    any sv = "s";
    nd["a"][0]["y"] = sv;
} catch (TypeError e) {
    io.println(e.message);
}
try {
    any dv = {"z": "q"};
    nd["b"].push(dv);
} catch (TypeError e) {
    io.println(e.message);
}
any mixed = [1, "a", null];
list<?int | string> mx = mixed as list<?int | string>;
io.println(mx);
`

const collectionCastBindingsWant = `int-box: [1, 2]
int-box-bad: cannot cast list to list<int>: [0] is string, not int
str-box: ["a"]
str-box-bad: cannot cast list to list<string>: [0] is int, not string
raw-box: [1, "a"]
int-box: [1, 2]
int-box-bad: cannot cast list to list<int>: [0] is string, not int
str-box: ["a"]
str-box-bad: cannot cast list to list<string>: [0] is int, not string
raw-box: [1, "a"]
site: [1, 2]
site: cannot cast list to list<int>: [0] is string, not int
site: cannot cast dict to list
site: cannot cast null to list
site: [3]
2
{"id": 0, "name": "x", "more": [0]}
site-key: cannot cast dict to dict<string, any>: key 0 is int, not string
2
{"id": 1, "name": "x", "more": [1]}
site-key: cannot cast dict to dict<string, any>: key 1 is int, not string
2
{"id": 2, "name": "x", "more": [2]}
site-key: cannot cast dict to dict<string, any>: key 2 is int, not string
cannot assign string to dict<string, int>
cannot push dict to list<dict<string, int>>
[1, "a", null]
`

func TestParityCollectionCastsAcrossBindingsAliasesAndSites(t *testing.T) {
	ev, vm := parityOutputs(t, collectionCastBindingsSource)
	if ev != collectionCastBindingsWant {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, collectionCastBindingsWant)
	}
	if vm != collectionCastBindingsWant {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, collectionCastBindingsWant)
	}
}
