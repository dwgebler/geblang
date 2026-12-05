package bytecode_test

import "testing"

const untypedResultDonor = `module urdonor;
export func loose() { return 11; }
export func word() { return "w"; }
export func typed(int n): int { return n; }
`

const untypedResultSource = `import io;
import urdonor;

func mystery() { return 5; }
func word() { return "w"; }
func one(int n): int { return n; }
func named(int n, string s): string { return "${n}${s}"; }
func over(int n): string { return "int ${n}"; }
func over(string s): string { return "string ${s}"; }
func wrap(): int { return mystery(); }
func badWrap(): int { return word(); }

class Holder {
    int n = 0;
    func raw() { return 7; }
    static func sraw() { return 8; }
    func use(int n): int { return n; }
}

func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}

let h = Holder();
let lam = func() { return 9; };
int typed = mystery();
h.n = h.raw();
io.println(one(mystery()));
io.println(one(one(mystery())));
io.println(named(s: word(), n: mystery()));
io.println(over(mystery()) + "/" + over(word()));
io.println(wrap() + typed + h.n);
io.println(one(h.raw()) + one(Holder.sraw()) + h.use(h.raw()));
io.println(one(lam()) + one(urdonor.loose()) + urdonor.typed(urdonor.loose()));
io.println(attempt(func(): any { return one(word()); }));
io.println(attempt(func(): any { return one(n: urdonor.word()); }));
io.println(attempt(func(): any { return badWrap(); }));
`

func TestParityUntypedFunctionResultsAreDynamic(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"urdonor.gb": untypedResultDonor})
	ev, vm := parityOutputsModulesDir(t, dir, untypedResultSource)
	want := "5\n5\n5w\nint 5/string w\n17\n22\n31\n" +
		"one expects int for parameter 'n', got string\n" +
		"one expects int for parameter 'n', got string\n" +
		"badWrap expects int return, got string\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
