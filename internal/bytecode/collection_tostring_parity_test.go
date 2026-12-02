package bytecode_test

import "testing"

func TestParityCollectionToString(t *testing.T) {
	source := `import io;
func render(any v): string { return v.toString(); }
class Box {
    dict<string, any> d = {"k": [1, "x"]};
    func show(): string { return this.d.toString(); }
}
class SubBox extends Box {}
any values = [[1, "a"], {"k": null}, {2} as set<int>, 1..3, 1..<3, []];
for (v in values) {
    io.println("${v.toString()} ${render(v) == (v as string)} ${v.toString() == "${v}"}");
}
io.println(SubBox().show());
any xs = [1];
try { xs.toString(2); } catch (Error e) { io.println(e.message); }
try { xs.toInt(); } catch (Error e) { io.println(e.message); }
any n = null;
try { n.toString(); } catch (Error e) { io.println(e.message); }
`
	ev, vm := parityOutputs(t, source)
	want := "[1, \"a\"] true true\n{\"k\": null} true true\nset{2} true true\n1..3 true true\n1..<3 true true\n[] true true\n{\"k\": [1, \"x\"]}\nlist.toString expects no arguments\ncannot cast list to int\ncannot call method toString on null\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
