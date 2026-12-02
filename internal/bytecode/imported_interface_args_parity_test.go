package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const importedInterfaceArgsDonor = `module holders;
export interface Holder<T> { func get(): T; }
export interface Titled<A> extends Holder<A> {}
export type TextHolder = Holder<string>;
`

const importedInterfaceArgsSource = `import io;
import holders as hs;
from holders import Holder;
interface Labelled<B> extends hs.Titled<B> {}
class FromInt implements Holder<int> { func get(): int { return 1; } }
class LText implements Labelled<string> { func get(): string { return "l"; } }
class LInt implements Labelled<int> { func get(): int { return 3; } }
func dyn(any v): any { return v; }
func text(): hs.TextHolder { return LText(); }
func show(string label, any fn): void {
    try { fn(); io.println(label + ": accepted"); } catch (Error e) { io.println(label + ": " + e.message); }
}
show("from", func(): void { Holder<string> h = dyn(FromInt()); });
show("fromok", func(): void { Holder<int> h = dyn(FromInt()); });
show("extends", func(): void { hs.TextHolder h = dyn(LInt()); });
show("extendsok", func(): void { hs.Holder<int> h = dyn(LInt()); });
io.println(text().get());
io.println(LText() instanceof hs.TextHolder);
io.println(LInt() instanceof hs.TextHolder);
`

func TestParityImportedInterfaceArgumentsFromLocalDeclarations(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "holders.gb"), []byte(importedInterfaceArgsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, importedInterfaceArgsSource)
	want := "from: type error: cannot assign FromInt to Holder<string>\n" +
		"fromok: accepted\n" +
		"extends: type error: cannot assign LInt to holders.Holder<string>\n" +
		"extendsok: accepted\n" +
		"l\n" +
		"true\n" +
		"false\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
