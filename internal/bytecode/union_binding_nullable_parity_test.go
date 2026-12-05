package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const unionSlotClasses = `class Slot<T> {
    ?T value = null;
    list<?T> history = [null];
    dict<string, ?T> named = {"none": null};
    func Slot() {}
    func put(T value): void { this.value = value; this.history.push(value); }
    func clear(?T value): void { this.value = value; this.named["cleared"] = value; }
    func current(): ?T { return this.value; }
    func empty(): ?T { ?T none = null; return none; }
    func gaps(): list<?T> { list<?T> out = [null]; return out; }
}
class SubSlot<V> extends Slot<V> { func SubSlot() { parent(); } }
class TextOrNumberSlot extends Slot<int|string> { func TextOrNumberSlot() { parent(); } }
`

const unionSlotUse = `
func exercise(string label, any s): void {
    s.put("x");
    s.put(2);
    s.clear(null);
    io.println("${label} ${s.current()} ${s.empty()} ${s.gaps()} ${s.history} ${s.named}");
}
exercise("base", P.Slot<int|string>());
exercise("sub", P.SubSlot<int|string>());
exercise("fixed", P.TextOrNumberSlot());
P.Slot<?int|string> n = P.Slot<?int|string>();
n.put(null);
io.println("nullable ${n.history}");
any bad = 1.5;
try { P.Slot<int|string>().clear(bad); } catch (TypeError e) { io.println(e.getMessage()); }
`

const unionSlotWant = `base null null [null] [null, "x", 2] {"none": null, "cleared": null}
sub null null [null] [null, "x", 2] {"none": null, "cleared": null}
fixed null null [null] [null, "x", 2] {"none": null, "cleared": null}
nullable [null, null]
Slot.clear expects ?int | ?string for parameter 'value', got decimal
`

func TestParityNullableTypeParamBoundToUnion(t *testing.T) {
	source := "import io;\n" + unionSlotClasses + strings.ReplaceAll(unionSlotUse, "P.", "")
	ev, vm := parityOutputs(t, source)
	if ev != unionSlotWant || vm != unionSlotWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, unionSlotWant)
	}
}

func TestParityNullableTypeParamBoundToUnionCrossModule(t *testing.T) {
	dir := t.TempDir()
	donor := "module unionslot;\n" + strings.ReplaceAll(unionSlotClasses, "class ", "export class ")
	if err := os.WriteFile(filepath.Join(dir, "unionslot.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "import io;\nimport unionslot as P;\n" + unionSlotUse
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != unionSlotWant || vm != unionSlotWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, unionSlotWant)
	}
}
