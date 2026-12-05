package bytecode_test

import "testing"

func TestUnorderedNativeDictChecksOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;

func f(int a, string b = "x"): int { return a; }
func takesAny(dict<string, any> d): int { return d.length(); }
func takesInts(dict<string, int> d): int { return d.length(); }
func takesAnyKeys(dict<any, any> d): int { return d.length(); }
func takesList(list<any> xs): int { return xs.length(); }
func takesSet(set<any> xs): int { return xs.length(); }

let p = reflect.parameters(f)[0] as dict<string, any>;
io.println(p.keys());
p["aaa"] = 1;
p["zzz"] = 2;
io.println(p.keys());
p.remove("name");
io.println(p.keys());
for (k, v in p) { io.println("${k}=${v}"); }
io.println(takesAny(p));
io.println(takesAnyKeys(p));
try {
    io.println(takesInts(p));
} catch (TypeError e) {
    io.println(e.message);
}
dict<any, any> mixed = {1: "a", "b": 2};
try {
    io.println(takesAny(mixed));
} catch (TypeError e) {
    io.println(e.message);
}
io.println(takesAnyKeys(mixed));
io.println(takesList([1, "x", null]));
io.println(takesSet([1, "x"] as set));
let q = reflect.parameters(f)[1];
dict<string, any> typed = q as dict<string, any>;
io.println(typed);
try {
    let bad = q as dict<string, string>;
    io.println(bad);
} catch (TypeError e) {
    io.println(e.message);
}
`
	want := "[\"class\", \"elementClass\", \"hasDefault\", \"name\", \"type\", \"valueClass\", \"variadic\"]\n" +
		"[\"aaa\", \"class\", \"elementClass\", \"hasDefault\", \"name\", \"type\", \"valueClass\", \"variadic\", \"zzz\"]\n" +
		"[\"aaa\", \"class\", \"elementClass\", \"hasDefault\", \"type\", \"valueClass\", \"variadic\", \"zzz\"]\n" +
		"aaa=1\nclass=null\nelementClass=null\nhasDefault=false\ntype=int\nvalueClass=null\nvariadic=false\nzzz=2\n8\n8\n" +
		"takesInts expects dict<string, int> for parameter 'd', got dict (value for key class is null)\n" +
		"takesAny expects dict<string, any> for parameter 'd', got dict<int,string>\n" +
		"2\n3\n2\n" +
		"{\"class\": null, \"elementClass\": null, \"hasDefault\": true, \"name\": \"b\", \"type\": \"string\", \"valueClass\": null, \"variadic\": false}\n" +
		"cannot cast dict to dict<string, string>: [\"class\"] is null, not string\n"
	ev, vm := parityOutputs(t, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestSharedCollectionBindingsOnBothBackends(t *testing.T) {
	source := `import io;

func both(list<any> a, list<int> b): int { return a.length() + b.length(); }
func anyList(list<any> a): int { return a.length(); }
func maybe(?list<int> a): int { return a == null ? 0 : a.length(); }
func t(string what, func f): void {
    try { io.println("${what}: ${f()}"); } catch (Error e) { io.println("${what}: ${e.message}"); }
}

any inner = [1, 2];
t("both", func(): any { return both(inner, inner); });
t("push string", func(): any { (inner as list<any>).push("x"); return inner; });
t("any again", func(): any { return anyList(["s", 1]); });
t("both fresh", func(): any { any fresh = ["s"]; return both(fresh, [1]); });
any shared = [3];
t("maybe", func(): any { return maybe(shared); });
t("maybe push", func(): any { (shared as list<any>).push("y"); return shared; });
t("maybe null", func(): any { return maybe(null); });
any nested = [inner, [4]];
t("nested", func(): any { return (nested as list<list<int>>).length(); });
any mixed = [[1], ["a"]];
t("union", func(): any { return (mixed as list<list<int>|list<string>>).length(); });
t("union bad", func(): any { return (mixed as list<list<int>|list<bool>>).length(); });
any sameTwice = [1];
any pair = [sameTwice, sameTwice];
t("alias union", func(): any { return (pair as list<list<string>|list<int>>).length(); });
t("alias push", func(): any { (sameTwice as list<any>).push("z"); return sameTwice; });
`
	want := "both: 4\npush string: cannot push string to list<int>\nany again: 2\nboth fresh: 2\n" +
		"maybe: 1\nmaybe push: cannot push string to list<int>\nmaybe null: 0\nnested: 2\nunion: 2\n" +
		"union bad: cannot cast list to list<list<int> | list<bool>>: [1] is list, not list<int> | list<bool>\n" +
		"alias union: 2\nalias push: cannot push string to list<int>\n"
	ev, vm := parityOutputs(t, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
