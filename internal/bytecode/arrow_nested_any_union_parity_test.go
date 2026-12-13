package bytecode_test

import "testing"

func TestArrowNestedAnyAndUnionElements_MatchOnBothBackends(t *testing.T) {
	// Arrange
	dir := moduleDirFor(t, map[string]string{
		"anudonor": `module anudonor;
export func rows(): list<dict<string, any>> { return [{"name": "x", "n": 2}, {"name": "y", "n": 5}]; }
`,
	})
	source := `import io;
import anudonor as donor;
class Store {
    list<dict<string, any>> rows = [{"name": "a", "n": 1}];
    func all(): list<dict<string, any>> { return this.rows; }
}
list<dict<string, any>> imported = donor.rows();
list<int | string> mixed = [1, "b", 3];
list<?int | string> maybe = [null, 2, "c"];
list<list<any>> grid = [[1, "a"], []];
io.println(imported.map((r) => r["name"]));
io.println(imported.filter((r) => (r["n"] as int) > 3).map((r) => r["name"]));
io.println(Store().all().map((r) => r.keys()));
io.println(Store().rows.reduce((acc, r) => acc + (r["n"] as int), 10));
io.println(mixed.map((m) => "${m}!"));
io.println(mixed.sorted((p, q) => "${p}" < "${q}" ? 1 : -1));
io.println(maybe.map((m) => m ?? "none"));
io.println(grid.map((g) => g.length()));
try {
    io.println(mixed.map((m) => m.upper()));
} catch (Error e) {
    io.println(e.message);
}
`
	want := `["x", "y"]
["y"]
[["name", "n"]]
11
["1!", "b!", "3!"]
["b", 3, 1]
["none", 2, "c"]
[2, 0]
unknown method int.upper
`

	// Act
	evalOut, vmOut := parityOutputsModulesDir(t, dir, source)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q\nwant     %q", evalOut, want)
	}
}
