package bytecode_test

import "testing"

const forwardAliasExtendsSource = `import io;
class Item {}
type Base = Root;
type Iface = LateIface;
class Mid extends Base {}
class Impl implements Iface {}
interface Wide extends Iface {}
class WideImpl implements Wide {}
class IntBox extends IntBoxAlias {}
type IntBoxAlias = Box<int>;
type Chain = Chain2;
type Chain2 = Root;
class Chained extends Chain {}
class Root {
    func root(): string { return "root"; }
}
interface LateIface {
    func hello(): string { return "hello"; }
}
class Box<T> {
    func get(any v): T { return v as T; }
}
func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}
io.println([Mid().root(), Impl().hello(), WideImpl().hello(), Chained().root()]);
io.println([Mid() instanceof Root, Impl() instanceof LateIface, WideImpl() instanceof LateIface]);
io.println(attempt(func(): any { return IntBox().get(Item()); }));
`

func TestParityForwardLinkingThroughTypeAliases(t *testing.T) {
	ev, vm := parityOutputs(t, forwardAliasExtendsSource)
	want := "[\"root\", \"hello\", \"hello\", \"root\"]\n[true, true, true]\ncannot cast Item to int\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityImportedModuleForwardLinksThroughAliases(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"fadonor.gb": `module fadonor;
type Base = Root;
export class Mid extends Base {}
export class Root {
    func root(): string { return "root"; }
}
`})
	source := `import io;
import fadonor;
class Local extends fadonor.Mid {}
io.println([Local().root(), fadonor.Mid().root()]);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "[\"root\", \"root\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
