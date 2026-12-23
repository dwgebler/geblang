package bytecode_test

import "testing"

func TestParityTypeParamValue_GenericInterfaceGivesPlainInterface(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"lib.gb": `module lib;
export interface Holder<V> { func get(): V; }
export class Box<V> { V v; func Box(V v) { this.v = v; } }
export func give<T>(): any { return T; }
`,
	}
	main := `import io;
import lib;
from lib import Holder, Box;
interface LocalH<V> { func get(): V; }
class IntH implements LocalH<int> { func get(): int { return 1; } }
func attempt(func(): any f): string {
    try { return "${f()}"; } catch (TypeError e) { return e.message; }
}
func give<T>(): any { return T; }
func name<T>(): string { return "${T.type}"; }
func make<T>(): any { return T(); }
func outer<U>(): any { return give<U>(); }
class Kind<T> { func kind(): any { return T; } }
io.println("${give<lib.Holder<int>>()} ${give<Holder<string>>()} ${give<LocalH<int>>()} ${lib.give<LocalH<int>>()}");
io.println([give<LocalH<int>>() == LocalH, give<Holder<int>>() == lib.Holder, give<LocalH<int>>() == give<LocalH<string>>()]);
io.println("${outer<LocalH<int>>()} ${Kind<Holder<int>>().kind()} ${name<LocalH<int>>()} ${name<lib.Holder<int>>()}");
io.println(attempt(func(): any { return make<LocalH<int>>(); }));
io.println("${give<Box<int>>()} ${name<Box<int>>()} ${give<Box<int>>() == Box}");
`
	want := "<interface Holder> <interface Holder> <interface LocalH> <interface LocalH>\n" +
		"[true, true, true]\n" +
		"<interface LocalH> <interface Holder> LocalH Holder\n" +
		"type parameter T is bound to LocalH<int>, which is not a class\n" +
		"<class Box<int>> Box false\n"

	// Act
	eval, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
