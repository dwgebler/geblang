package bytecode_test

import "testing"

func TestParityTypeParamCollectionBinding_BareListDictSetRaiseLikeParameterised(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"lib.gb": `module lib;
export func name<T>(T x): string {
    try { return "${T.type}"; } catch (TypeError e) { return e.message; }
}
export func give<T>(): any { return T; }
`,
	}
	main := `import io;
import lib;
func name<T>(T x): string {
    try { return "${T.type}"; } catch (TypeError e) { return e.message; }
}
func value<T>(T x): string {
    try { let v = T; return "${v}"; } catch (TypeError e) { return e.message; }
}
func make<T>(): string {
    try { return "${T()}"; } catch (TypeError e) { return e.message; }
}
func same<T>(T x): string {
    try { return "${T == list}"; } catch (TypeError e) { return e.message; }
}
func attempt(func(): any f): string {
    try { return "${f()}"; } catch (TypeError e) { return e.message; }
}
func isa<T>(T x, any y): bool { return y instanceof T; }
class Box<T> { func kind(): string { try { return "${T.type}"; } catch (TypeError e) { return e.message; } } }
type L = list;
io.println(name([1]));
io.println(name<list>([1]));
io.println(name({"a": 1}));
io.println(name<dict>({"a": 1}));
io.println(name({1, 2}));
io.println(name<set>({1}));
io.println(name<list<int>>([1]));
io.println(value([1]));
io.println(value({"a": 1}));
io.println(make<list>());
io.println(make<set>());
io.println(same([1]));
io.println(lib.name([1]));
io.println(attempt(func(): any { return lib.give<dict>(); }));
io.println(Box<list>().kind());
io.println([isa([1], [2]), isa({"a": 1}, [2])]);
io.println([name(7), value("s"), make<int>()]);
io.println("${L.type}");
`
	want := "type parameter T is bound to list, which is not a class\n" +
		"type parameter T is bound to list, which is not a class\n" +
		"type parameter T is bound to dict, which is not a class\n" +
		"type parameter T is bound to dict, which is not a class\n" +
		"type parameter T is bound to set, which is not a class\n" +
		"type parameter T is bound to set, which is not a class\n" +
		"type parameter T is bound to list<int>, which is not a class\n" +
		"type parameter T is bound to list, which is not a class\n" +
		"type parameter T is bound to dict, which is not a class\n" +
		"type parameter T is bound to list, which is not a class\n" +
		"type parameter T is bound to set, which is not a class\n" +
		"type parameter T is bound to list, which is not a class\n" +
		"type parameter T is bound to list, which is not a class\n" +
		"type parameter T is bound to dict, which is not a class\n" +
		"type parameter T is bound to list, which is not a class\n" +
		"[true, false]\n" +
		"[\"int\", \"string\", \"type parameter T is bound to int, which cannot be constructed\"]\n" +
		"list\n"

	// Act
	eval, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
