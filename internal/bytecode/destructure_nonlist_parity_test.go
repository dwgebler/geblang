package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const destructureNonListSource = `import io;
func show(Error e): void { io.println("${typeof(e)} ${e.message}"); }
class Box {
    func __index(any k): any { return 7; }
}
any z = 5;
any s = "ab";
any st = {1, 2};
any n = null;
any dd = {"x": 1};
any ll = [1, 2];
any bx = Box();
any bys = "ab" as bytes;
func gen(): generator<int> { yield 1; yield 2; }
int a = 0;
int b = 0;
any x3 = 0;
try { [a, b] = z; } catch (Error e) { show(e); }
try { let [p, q] = z; } catch (Error e) { show(e); }
try { const [p, q] = z; } catch (Error e) { show(e); }
try { a, b = z; } catch (Error e) { show(e); }
try { let p, q = z; } catch (Error e) { show(e); }
try { let r = ([a, b] = z); } catch (Error e) { show(e); }
try { let {x1} = z; } catch (Error e) { show(e); }
try { const {x2} = z; } catch (Error e) { show(e); }
try { {x3} = z; } catch (Error e) { show(e); }
try { let [c, d] = s; } catch (Error e) { show(e); }
try { let [c, d] = st; } catch (Error e) { show(e); }
try { let [c, d] = n; } catch (Error e) { show(e); }
try { let [c, d] = dd; } catch (Error e) { show(e); }
try { let [c, d] = bys; } catch (Error e) { show(e); }
try { let [c, d] = gen(); } catch (Error e) { show(e); }
try { let [c, d] = bx; } catch (Error e) { show(e); }
try { let {c} = n; } catch (Error e) { show(e); }
try { let {c} = ll; } catch (Error e) { show(e); }
try { let {c} = s; } catch (Error e) { show(e); }
try { let {c} = bx; } catch (Error e) { show(e); }
try { for (c, d in [1]) { } } catch (Error e) { show(e); }
try { for (c, d in [[1, 2, 3]]) { } } catch (Error e) { show(e); }
try { let r = [c for c, d in ll]; } catch (Error e) { show(e); }
try { let r = {c: d for c, d in [[1, 2, 3]]}; } catch (Error e) { show(e); }
try { let r = [c for c, d in (x for x in ll)]; } catch (Error e) { show(e); }
try { for (c in (p + q for p, q in ll)) { } } catch (Error e) { show(e); }
class Splitter {
    func split(any v): string {
        let [c, d] = v;
        return "${c}${d}";
    }
}
class SubSplitter extends Splitter {}
try { Splitter().split(z); } catch (Error e) { show(e); }
try { SubSplitter().split(s); } catch (Error e) { show(e); }
const [k1, k2] = [1, 2];
let {x} = dd;
let {missing} = dd;
io.println("${k1} ${k2} ${x} ${missing}");
`

func TestDestructuringNonListRaisesSameErrorOnBothBackends(t *testing.T) {
	ev, vm := parityOutputs(t, destructureNonListSource)
	want := "RuntimeError cannot list-destructure int\n" +
		"RuntimeError cannot list-destructure int\n" +
		"RuntimeError cannot list-destructure int\n" +
		"RuntimeError cannot list-destructure int\n" +
		"RuntimeError cannot list-destructure int\n" +
		"RuntimeError cannot list-destructure int\n" +
		"RuntimeError cannot dict-destructure int\n" +
		"RuntimeError cannot dict-destructure int\n" +
		"RuntimeError cannot dict-destructure int\n" +
		"RuntimeError cannot list-destructure string\n" +
		"RuntimeError cannot list-destructure set\n" +
		"RuntimeError cannot list-destructure null\n" +
		"RuntimeError cannot list-destructure dict\n" +
		"RuntimeError cannot list-destructure bytes\n" +
		"RuntimeError cannot list-destructure generator\n" +
		"RuntimeError cannot list-destructure Box\n" +
		"RuntimeError cannot dict-destructure null\n" +
		"RuntimeError cannot dict-destructure list\n" +
		"RuntimeError cannot dict-destructure string\n" +
		"RuntimeError cannot dict-destructure Box\n" +
		"RuntimeError cannot destructure int into 2 loop variables\n" +
		"RuntimeError cannot destructure list into 2 loop variables\n" +
		"RuntimeError cannot destructure int into 2 comprehension variables\n" +
		"RuntimeError cannot destructure list into 2 comprehension variables\n" +
		"RuntimeError cannot destructure int into 2 comprehension variables\n" +
		"RuntimeError cannot destructure int into 2 comprehension variables\n" +
		"RuntimeError cannot list-destructure int\n" +
		"RuntimeError cannot list-destructure string\n" +
		"1 2 1 null\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestDestructuringNonListAcrossModules(t *testing.T) {
	dir := t.TempDir()
	donor := `module nonlist_donor;
export func split(any v): string {
    try { let {k} = v; return "ok"; } catch (Error e) { return "${typeof(e)} ${e.message}"; }
}
export func pair(any v): string {
    try { const [x, y] = v; return "ok ${x}"; } catch (Error e) { return "${typeof(e)} ${e.message}"; }
}
export class Base {
    func take(any v): string {
        try { let p, q = v; return "ok"; } catch (Error e) { return "${typeof(e)} ${e.message}"; }
    }
}
export let [first, second] = [1, 2];
`
	if err := os.WriteFile(filepath.Join(dir, "nonlist_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import nonlist_donor as d;
class Derived extends d.Base {}
io.println(d.split(3));
io.println(d.split([1]));
io.println(d.pair("s"));
io.println(d.pair([1, 2]));
io.println(Derived().take(4));
io.println("${d.first} ${d.second}");
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "RuntimeError cannot dict-destructure int\n" +
		"RuntimeError cannot dict-destructure list\n" +
		"RuntimeError cannot list-destructure string\n" +
		"ok 1\n" +
		"RuntimeError cannot list-destructure int\n" +
		"1 2\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
