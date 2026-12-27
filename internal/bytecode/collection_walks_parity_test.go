package bytecode_test

import "testing"

// Every way to read a whole collection runs here while two tasks change the same collections; a value read half way shows as a type error.
func TestCollectionWalks_TasksChangingTheCollection_ReadWholeValues(t *testing.T) {
	// Arrange
	source := `import io; import async; import async.atomic as at; import json; import yaml; import toml; import csv; 
class O { any v = 1; int n = 0; string s = "q"; }
set<string> s = {"a", "b"}; set<string> s2 = {"a", "c"}; list<string> l = ["a", "b", "c", "d"]; dict<string, any> d = {"a": "1", "b": "2"}; let o = O();
let stop = at.AtomicBool(false);
list<any> ts = [];
for (int w = 0; w < 2; w++) { ts.push(async.run(func(): void { int i = w * 3; while (!stop.load()) { let k = "k${i % 13}";
  s.add(k); s2.add(k); d[k] = k; l.push(k); s.remove("k${(i + 5) % 13}"); s2.remove("k${(i + 7) % 13}"); d.remove("k${(i + 5) % 13}"); if (l.length() > 20) { l.pop(); l.pop(); l.pop(); }
  if (i % 100 == 0) { l.sort(); l.reverse(); } o.v = i % 2 == 0 ? k : 5; o.s = k; i++; } })); }
set<any> failed = {};
func t(string n, callable f): void { if (failed.contains(n)) { return; } try { f(); } catch (any e) { failed.add(n); io.println("${n}: ${e}"); } }
func var(string ...a): int { return a.length(); }
int round = 0;
while (round < 150) { round++;
t("set for", func(): void { for (v in s) { string w = v; } });
t("set comp", func(): void { let x = [v.length() for v in s if v != "z"]; });
t("set comp set", func(): void { let x = {v for v in s}; });
t("set spread set", func(): void { set<string> x = {"q", ...s}; });
t("set map", func(): void { s.map(func(string v): string { return v + "x"; }); });
t("set filter", func(): void { s.filter(func(string v): bool { return v != "a"; }); });
t("set any", func(): void { s.any(func(string v): bool { return v == "zz"; }); });
t("set toList", func(): void { for (q in s.toList()) { string w = q; } });
t("set eq", func(): void { bool b = s == s2; });
t("set text", func(): void { string x = "${s}"; });
t("set ops", func(): void { s.union(s2); s2.union(s); s.intersection(s2); s2.difference(s); s.symmetricDifference(s2); s2.isSubsetOf(s); s.isDisjointFrom(s2); s.isSupersetOf(s2); });
t("set copy", func(): void { s.copy(); s.deepCopy(); });
t("set json", func(): void { json.stringify(s.toList()); });
t("set dump", func(): void { dump(s); });
t("set cast", func(): void { any q = s; let x = q as set<string>; bool b = q instanceof set<string>; });
t("set dictkey", func(): void { dict<any, int> x = {}; x[s.copy()] = 1; });
t("set iterable", func(): void { iterable<string> x = s; });
t("dict for", func(): void { for (k, v in d) { string w = k; string z = v as string; } });
t("dict comp", func(): void { let x = {k: v for k, v in d}; });
t("dict spread", func(): void { dict<string, any> x = {...d, "q": 1}; });
t("dict mapValues", func(): void { d.mapValues(func(any v): string { return v as string; }); });
t("dict filter", func(): void { d.filter(func(string k, any v): bool { return k == v; }); });
t("dict invert", func(): void { d.any(func(string k, any v): bool { return false; }); d.pick(["a"]); d.omit(["a"]); });
t("dict eq", func(): void { bool b = d == {...d}; b = d == d.copy(); });
t("dict text", func(): void { string x = "${d}"; });
t("dict json", func(): void { json.stringify(d); });
t("dict yaml", func(): void { yaml.stringify(d); });
t("dict toml", func(): void { toml.stringify(d); });
t("dict csv", func(): void { csv.stringify([d]); });
t("dict merge", func(): void { d.merge(d); d.keys(); d.values(); d.entries(); d.deepCopy(); });
t("dict destruct", func(): void { let {a} = d; string q = a as string; });
t("dict dump", func(): void { dump(d); });
t("dict cast", func(): void { any q = d; let x = q as dict<string, any>; });
t("list for", func(): void { for (v in l) { string w = v; } });
t("list comp", func(): void { let x = [v.length() for v in l]; });
t("list spread", func(): void { list<string> x = [...l]; var(...l); });
t("list map", func(): void { l.map(func(string v): string { return v + "x"; }); l.filter(func(string v): bool { return v != "a"; }); l.reduce(func(int a, string b): int { return a + b.length(); }, 0); });
t("list by", func(): void { l.sortBy(func(string v): string { return v; }); l.groupBy(func(string v): string { return v; }); l.maxBy(func(string v): string { return v; }); l.findLast(func(string v): bool { return v == "zz"; }); l.partition(func(string v): bool { return v == "a"; }); });
t("list sort", func(): void { l.sorted(); l.reversed(); l.slice(0, 2); l.join(","); l.unique(); l.zip(l); l.contains("zz"); l.indexOf("zz"); });
t("list eq", func(): void { bool b = l == l.copy(); });
t("list text", func(): void { string x = "${l}"; json.stringify(l); yaml.stringify({"a": l}); });
t("list destruct", func(): void { let [x, y] = l; string w = x; string z = y; });
t("obj text", func(): void { string x = "${o}"; json.stringify(o); O c = o; bool b = o == c; o.n = o.n + 1; });
}
stop.store(true); for (x in ts) { await x; }
io.println("done");`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != "done\n" || vm != "done\n" {
		t.Fatalf("evaluator:\n%s\nvm:\n%s", ev, vm)
	}
}

func TestSetOperations_TwoTasksInOppositeOrder_DoNotDeadlock(t *testing.T) {
	// Arrange
	source := `import async; import io;
set<int> a = {1, 2, 3}; set<int> b = {3, 4, 5};
func cross(set<int> x, set<int> y): int {
    int n = 0;
    for (int i = 0; i < 3000; i++) {
        n += x.union(y).length() + x.intersection(y).length() + x.difference(y).length() + x.symmetricDifference(y).length();
        if (x.isSubsetOf(y) || x.isSupersetOf(y) || x.isDisjointFrom(y) || x == y) { n += 1000; }
    }
    return n;
}
let one = async.run(func(): int { return cross(a, b); }); let two = async.run(func(): int { return cross(b, a); });
io.println("${await one} ${await two}");
`
	want := "36000 36000\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestCollectionCallbacks_TaskStartedByTheCallback_KeepWalkingSafely(t *testing.T) {
	// Arrange
	source := `import async; import async.atomic as at; import io;
class Churn {
    any task = null; at.AtomicBool stop = at.AtomicBool(false);
    func start(func change): void { if (this.task == null) { let stop = this.stop; this.task = async.run(func(): void { int i = 0; while (!stop.load()) { change(i % 5000); i++; } }); } }
    func end(): void { this.stop.store(true); await this.task; }
}
dict<int, any> d = {}; list<any> l = []; set<int> s = {0};
for (int i = 0; i < 5000; i++) { d[i] = 7; l.push(7); s.add(i); }
let c = Churn(); int bad = 0;
let values = d.mapValues(func(any v): any { c.start(func(int i): void { d[i + 9000] = 7; d.remove(i + 9000); }); if (v != 7) { bad++; } return v; });
c.end();
io.println("dict ${bad} ${values.length() >= 5000}");
c = Churn();
let items = l.map(func(any v): any { c.start(func(int i): void { l[i] = i % 2 == 0 ? 7 : "abc"; }); if (v != 7 && v != "abc") { bad++; } return v; });
c.end();
io.println("list ${bad} ${items.length()}");
c = Churn();
let kept = s.filter(func(int v): bool { c.start(func(int i): void { s.remove(i); s.add(i); }); return v >= 0; });
c.end();
io.println("set ${kept.length()}");
`
	want := "dict 0 true\nlist 0 5000\nset 5000\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
