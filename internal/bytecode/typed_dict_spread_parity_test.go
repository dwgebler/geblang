package bytecode_test

import "testing"

func TestTypedDictLiteralSpread_MatchOnBothBackends(t *testing.T) {
	// Arrange
	dir := moduleDirFor(t, map[string]string{
		"tdsdonor": `module tdsdonor;
export dict<string, int> SHARED = {"s": 7};
export func make(): dict<string, int> { return {"m": 8}; }
`,
	})
	source := `import io;
import tdsdonor as donor;
dict<string, int> base = {"a": 1};
dict<string, string> words = {"w": "x"};
dict<string, int> copy = {...base};
dict<string, int> more = {...base, "b": 2, ...donor.SHARED, ...donor.make()};
dict<string, int | string> mixed = {...base, ...words};
const dict<string, int> FIXED = {...base, "c": 3};
list<dict<string, int>> nested = [{...base}, {...donor.SHARED}];
dict<string, dict<string, int>> deep = {"k": {...base}};
func local(): dict<string, int> {
    dict<string, int> inner = {...donor.make(), "z": 0};
    return inner;
}
copy["a"] = 9;
io.println("${base} ${copy} ${more} ${mixed} ${FIXED} ${nested} ${deep} ${local()}");
any loose = {"k": "v"};
try {
    dict<string, int> bad = {...loose};
    io.println("${bad}");
} catch (TypeError e) {
    io.println(e.message);
}
`
	want := `{"a": 1} {"a": 9} {"a": 1, "b": 2, "s": 7, "m": 8} {"a": 1, "w": "x"} {"a": 1, "c": 3} [{"a": 1}, {"s": 7}] {"k": {"a": 1}} {"m": 8, "z": 0}
type error: cannot assign dict to dict<string, int> (value for key k is string)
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
