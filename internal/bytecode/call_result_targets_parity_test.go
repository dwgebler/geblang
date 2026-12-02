package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const callResultTargetsSource = `import io;
class Box {
    func give(): Box { return Box(); }
    func maybe(): ?Box { return null; }
    static func make(): Box { return Box(); }
}
func mk(): Box { return Box(); }
class H {
    int slot = 0;
    static int s = 0;
    func fill(): void { this.slot = Box().give(); }
}
class K extends H {}
class C { int f = Box().give(); }
func r(): int { return Box().give(); }
func show(string label, any fn): void {
    try { fn(); io.println(label + ": accepted"); } catch (TypeError e) { io.println(label + ": " + e.message); }
}
H h = H();
show("function", func(): void { h.slot = mk(); });
show("nullable", func(): void { h.slot = Box().maybe(); });
show("this", func(): void { H().fill(); });
show("inherited", func(): void { K().slot = Box.make(); });
show("static", func(): void { H.s = Box().give(); });
show("initialiser", func(): void { C(); });
show("local", func(): void { int v = Box().give(); });
show("reassign", func(): void { int v = 0; v = Box().give(); });
show("return", func(): void { r(); });
`

func TestParityCallResultsIntoTypedTargetsRejected(t *testing.T) {
	ev, vm := parityOutputs(t, callResultTargetsSource)
	want := "function: cannot assign Box to int field H.slot\n" +
		"nullable: cannot assign null to int field H.slot\n" +
		"this: cannot assign Box to int field H.slot\n" +
		"inherited: cannot assign Box to int field K.slot\n" +
		"static: cannot assign Box to int field H.s\n" +
		"initialiser: cannot assign Box to int field C.f\n" +
		"local: type error: cannot assign Box to int\n" +
		"reassign: type error: cannot assign Box to int\n" +
		"return: r expects int return, got Box\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

const callResultTargetsDonor = `module result_targets_donor;

export class Crate {
    func open(): Crate { return Crate(); }
    static func make(): Crate { return Crate(); }
}

export class Shelf {
    int slots = 0;
    static int total = 0;
}

export func newCrate(): Crate { return Crate(); }
`

func TestParityCrossModuleCallResultsIntoTypedTargetsRejected(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "result_targets_donor.gb"), []byte(callResultTargetsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import result_targets_donor as donor;
class Local extends donor.Shelf {}
func show(string label, any fn): void {
    try { fn(); io.println(label + ": accepted"); } catch (TypeError e) { io.println(label + ": " + e.message); }
}
donor.Shelf shelf = donor.Shelf();
show("qualified", func(): void { shelf.slots = donor.newCrate(); });
show("inherited", func(): void { Local().slots = donor.Crate().open(); });
show("static", func(): void { donor.Shelf.total = donor.Crate.make(); });
show("local", func(): void { int v = donor.Crate.make(); });
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "qualified: cannot assign Crate to int field Shelf.slots\n" +
		"inherited: cannot assign Crate to int field Local.slots\n" +
		"static: cannot assign Crate to int field Shelf.total\n" +
		"local: type error: cannot assign Crate to int\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
