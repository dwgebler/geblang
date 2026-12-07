package bytecode_test

import "testing"

var castMessageModules = map[string]string{
	"lib.gb": `module lib;
export class Part { func Part() {} }
export enum Tone { Red }
export class Box<T> {
    T item;
    func Box(T item) { this.item = item; }
}
export func part(): any { return Part(); }
export func tone(): any { return Tone.Red; }
`,
	"other.gb": `module other;
import lib;
class Part { func Part() {} }
func message(any action): string {
    try { action(); } catch (TypeError e) { return e.message; }
    return "ok";
}
export func run(): list<string> {
    any p = lib.part();
    any xs = [p];
    any mine = [Part()];
    any b = lib.Box<Part>(Part());
    return [
        message(() => xs as list<Part>),
        message(() => p as Part),
        message(() => mine as list<lib.Part>),
        message(func(): void { b.item = p; }),
    ];
}
`,
}

const castMessageModulesPrelude = `import io;
import lib;
class Part { func Part() {} }
enum Tone { Red }
class Box<T> {
    T item;
    func Box(T item) { this.item = item; }
}
func message(any action): string {
    try { action(); } catch (TypeError e) { return e.message; }
    return "ok";
}
any p = lib.part();
any xs = [p];
`

func TestParityCastMessageNamesOtherModuleElement(t *testing.T) {
	ev, vm := parityModuleOutputs(t, castMessageModules, castMessageModulesPrelude+`
any d = {"a": p};
any s = {p};
io.println(message(() => xs as list<Part>));
io.println(message(() => xs as Part[]));
io.println(message(() => [xs] as list<list<Part>>));
io.println(message(() => xs as list<Part | int>));
io.println(message(() => d as dict<string, Part>));
io.println(message(() => s as set<Part>));
io.println(message(() => [lib.tone()] as list<Tone>));
`)
	want := `cannot cast list to list<Part>: [0] is lib.Part, not Part
cannot cast list to list<Part>: [0] is lib.Part, not Part
cannot cast list to list<list<Part>>: [0][0] is lib.Part, not Part
cannot cast list to list<Part | int>: [0] is lib.Part, not Part | int
cannot cast dict to dict<string, Part>: ["a"] is lib.Part, not Part
cannot cast set to set<Part>: member <Part> is lib.Part, not Part
cannot cast list to list<Tone>: [0] is lib.Tone, not Tone
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParityCastMessageNamesOtherModuleValue(t *testing.T) {
	ev, vm := parityModuleOutputs(t, castMessageModules, castMessageModulesPrelude+`
any t = lib.tone();
any b = lib.Box<Part>(Part());
any mine = Part();
io.println(message(() => p as Part));
io.println(message(() => p as ?Part));
io.println(message(() => p as Part | int));
io.println(message(() => t as Tone));
io.println(message(() => b as Box<Part>));
io.println(message(() => [mine] as list<lib.Part>));
io.println(message(() => mine as lib.Part));
`)
	want := `cannot cast lib.Part to Part
cannot cast lib.Part to ?Part
cannot cast lib.Part to Part | int
cannot cast lib.Tone to Tone
cannot cast lib.Box to Box<Part>
cannot cast list to list<lib.Part>: [0] is Part, not lib.Part
cannot cast Part to lib.Part
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParityCastMessageInsideImportedModule(t *testing.T) {
	ev, vm := parityModuleOutputs(t, castMessageModules, `import io;
import other;
for (m in other.run()) { io.println(m); }
`)
	want := `cannot cast list to list<other.Part>: [0] is lib.Part, not other.Part
cannot cast lib.Part to other.Part
cannot cast list to list<lib.Part>: [0] is other.Part, not lib.Part
cannot assign lib.Part to T (other.Part) field Box.item
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParityTypedWritesNameOtherModuleValue(t *testing.T) {
	ev, vm := parityModuleOutputs(t, castMessageModules, castMessageModulesPrelude+`
list<Part> parts = [Part()];
any l = parts;
dict<string, Part> byName = {};
any d = byName;
any local = Box<Part>(Part());
any remote = lib.Box<Part>(Part());
io.println(message(func(): void { Part v = p; }));
io.println(message(() => l.push(p)));
io.println(message(func(): void { d["k"] = p; }));
io.println(message(func(): void { local.item = p; }));
io.println(message(func(): void { remote.item = p; }));
io.println(message(() => Box<Part>(p)));
`)
	want := `type error: cannot assign lib.Part to Part
cannot push lib.Part to list<Part>
cannot assign lib.Part to dict<string, Part>
cannot assign lib.Part to T (Part) field Box.item
cannot assign lib.Part to T (Part) field Box.item
Box expects Part for parameter 'item', got lib.Part
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
