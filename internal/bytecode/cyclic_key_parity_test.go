package bytecode_test

import "testing"

const cyclicKeyDonor = `module cyclic_key_donor;

export func looped(): list<any> {
    list<any> l = [1];
    l.push(l);
    return l;
}

export func indexed(any key): int {
    dict<any, int> m = {};
    m[key] = 1;
    return m.length();
}
`

func TestCyclicKeyParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"cyclic_key_donor.gb": cyclicKeyDonor}, `import io;
import store;
import cyclic_key_donor as donor;

enum Wrap {
    Of(any)
}

@immutable
class Frozen {
    list<any> items;
    func Frozen(list<any> items) { this.items = items; }
}

func attempt(string label, any f): void {
    try {
        io.println("${label}: ${f()}");
    } catch (ValueError e) {
        io.println("${label}: ${e.message}");
    }
}

list<any> l = [1];
l.push(l);
list<any> wide = [1];
wide.push(wide);
wide.push(wide);
wide.push(wide);
dict<string, any> d = {"a": 1};
d["self"] = d;
list<any> holder = [];
let w = Wrap.Of(holder);
holder.push(w);
list<any> inner = [];
let fz = Frozen(inner);
inner.push(fz);
list<any> shared = [1, 2];

attempt("index", func(): any { dict<any, int> m = {}; m[l] = 1; return m.length(); });
attempt("wide", func(): any { dict<any, int> m = {}; m[wide] = 1; return m.length(); });
attempt("dict", func(): any { dict<any, int> m = {}; m[d] = 1; return m.length(); });
attempt("enum", func(): any { dict<any, int> m = {}; m[w] = 1; return m.length(); });
attempt("frozen", func(): any { dict<any, int> m = {}; m[fz] = 1; return m.length(); });
attempt("dict literal", func(): any { dict<any, int> m = {l: 1}; return m.length(); });
attempt("set literal", func(): any { set<any> s = {l}; return s.length(); });
attempt("set spread", func(): any { list<any> src = [l]; set<any> s = {0, ...src}; return s.length(); });
attempt("set add", func(): any { set<any> s = {}; s.add(l); return s.length(); });
attempt("dict set", func(): any { dict<any, int> m = {}; m.set(l, 1); return m.length(); });
attempt("dict insert", func(): any { dict<any, int> m = {}; m.insert(l, 1); return m.length(); });
attempt("set comp", func(): any { list<any> src = [l]; let s = {x for x in src}; return s.length(); });
attempt("dict comp", func(): any { list<any> src = [l]; let m = {x: 1 for x in src}; return m.length(); });
attempt("as set", func(): any { list<any> src = [l]; return (src as set<any>).length(); });
attempt("groupBy", func(): any { list<any> src = [1]; return src.groupBy(func(any x): any { return l; }).length(); });
attempt("frequencies", func(): any { list<any> src = [l]; return src.frequencies().length(); });
attempt("set map", func(): any { set<any> s = {1}; return s.map(func(any x): any { return l; }).length(); });
attempt("invert", func(): any { dict<string, any> m = {"a": l}; return m.invert().length(); });
attempt("store", func(): any { let h = store.new(); store.set(h, l, 1); return 1; });
attempt("donor key", func(): any { return donor.indexed(l); });
attempt("donor value", func(): any { dict<any, int> m = {}; m[donor.looped()] = 1; return m.length(); });
attempt("get", func(): any { dict<any, int> m = {"x": 1}; return m.get(l); });
attempt("contains", func(): any { set<any> s = {1}; return s.contains(l); });
attempt("in", func(): any { set<any> s = {1}; return l in s; });
attempt("delete", func(): any { dict<any, int> m = {"x": 1}; m.delete(l); return m.length(); });
attempt("shared", func(): any { dict<any, int> m = {}; m[[shared, shared]] = 1; return m.contains([[1, 2], [1, 2]]); });
attempt("unique", func(): any { list<any> src = [l, l]; return src.unique().length(); });
`)
	if ev != vm {
		t.Fatalf("cyclic keys diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	const msg = "cannot use a value that contains itself as a dict key or set element"
	want := "index: " + msg + "\nwide: " + msg + "\ndict: " + msg + "\nenum: " + msg + "\nfrozen: " + msg +
		"\ndict literal: " + msg + "\nset literal: " + msg + "\nset spread: " + msg + "\nset add: " + msg +
		"\ndict set: " + msg + "\ndict insert: " + msg + "\nset comp: " + msg + "\ndict comp: " + msg +
		"\nas set: " + msg + "\ngroupBy: " + msg + "\nfrequencies: " + msg + "\nset map: " + msg +
		"\ninvert: " + msg + "\nstore: " + msg + "\ndonor key: " + msg + "\ndonor value: " + msg +
		"\nget: null\ncontains: false\nin: false\ndelete: 1\nshared: true\nunique: 1\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestCyclicKeyUncaughtParity(t *testing.T) {
	_, _, evErr, vmErr := parityModulesDirWithErrors(t, t.TempDir(), `import io;

func inner(list<any> l): void {
    set<any> s = {};
    s.add(l);
}

func outer(): void {
    list<any> l = [1];
    l.push(l);
    inner(l);
}

outer();
`)
	if evErr == nil || vmErr == nil {
		t.Fatalf("expected both backends to fail: evaluator %v, vm %v", evErr, vmErr)
	}
	want := "uncaught ValueError: cannot use a value that contains itself as a dict key or set element\n  at inner (line 5)\n  at outer (line 11)\n  at <top level> (line 14)"
	if evErr.Error() != want || vmErr.Error() != want {
		t.Fatalf("uncaught cyclic key:\nevaluator:\n%s\nvm:\n%s\nwant:\n%s", evErr, vmErr, want)
	}
}
