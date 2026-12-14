package bytecode_test

import "testing"

const scalarCollectionDonor = `module scalar_donor;
export func grow(list<int> xs): int { xs.push(99); return xs.length(); }
export func tag(dict<string, int> d): int { d["seen"] = 1; return d.length(); }
export func sum(list<int> xs): int { int t = 0; for (x in xs) { t = t + x; } return t; }
export func callAll(list<any> fs): string { string out = ""; for (f in fs) { out = out + ((f as callable)() as string); } return out; }
export func callIn(dict<string, any> d): string { return ((d["f"] as callable)()) as string; }
export func untyped(list xs): string { return ((xs[0] as callable)()) as string; }
`

func TestParityImportedCallsShareScalarCollectionsAndBridgeCallables(t *testing.T) {
	// Arrange
	dir := writeParityModules(t, map[string]string{"scalar_donor.gb": scalarCollectionDonor})
	source := `import io;
import scalar_donor as donor;

int counter = 0;
func bump(): int { counter = counter + 1; return counter; }
list<int> xs = [1, 2, 3];
dict<string, int> d = {"a": 1};
for (int i = 0; i < 3; i++) {
    io.println("${donor.grow(xs)} ${donor.tag(d)} ${donor.sum(xs)}");
}
io.println("${xs} ${d}");
io.println(donor.callAll([bump, func(): string { return "c${counter}"; }]));
io.println(donor.callIn({"f": bump}));
io.println(donor.untyped([bump]));
io.println(counter);
`

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	want := "4 2 105\n5 2 204\n6 2 303\n[1, 2, 3, 99, 99, 99] {\"a\": 1, \"seen\": 1}\n1c1\n2\n3\n3\n"
	if ev != want || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
