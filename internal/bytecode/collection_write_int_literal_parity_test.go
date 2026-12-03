package bytecode_test

import "testing"

func TestCollectionWriteIntLiteralRejectedParity(t *testing.T) {
	source := `import io;
func try_(string label, func write) {
    try { write(); io.println("${label}: accepted"); } catch (TypeError e) { io.println("${label}: ${e.message}"); }
}
list<float> f = [];
try_("push", func() { f.push(2); });
try_("append", func() { f.append(2); });
try_("prepend", func() { f.prepend(2); });
try_("unshift", func() { f.unshift(2); });
try_("insert", func() { f.insert(0, 2); });
try_("fill", func() { f.fill(2, 1); });
try_("extend", func() { f.extend([1.5f, 2]); });
list<decimal> d = [];
try_("decimal", func() { d.push(2); });
list<?float> nf = [];
try_("nullable", func() { nf.push(2); });
list<string | float> su = [];
try_("union", func() { su.push(2); });
list<int | float> iu = [];
try_("int member", func() { iu.push(2); });
set<float> s = {};
try_("set", func() { s.add(2); });
dict<string, float> dv = {};
try_("dict value", func() { dv.set("a", 2); });
dict<float, int> dk = {};
try_("dict key", func() { dk.set(2, 1); });
io.println(f.length());
`
	want := `push: cannot push int to list<float>
append: cannot append int to list<float>
prepend: cannot prepend int to list<float>
unshift: cannot unshift int to list<float>
insert: cannot insert int to list<float>
fill: cannot fill list<float> with int
extend: cannot extend list<float> with int at index 1
decimal: cannot push int to list<decimal>
nullable: cannot push int to list<?float>
union: cannot push int to list<string | float>
int member: accepted
set: cannot add int to set<float>
dict value: cannot assign int to dict<string, float>
dict key: cannot use int key in dict<float, int>
0
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
