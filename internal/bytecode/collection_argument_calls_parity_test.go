package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const collectionArgumentDonor = `module donor;
int calls = 0;
export func describe(any value): string {
    calls = calls + 1;
    if (value instanceof callable) { return "fn:" + (value() as string); }
    if (value instanceof list) {
        let parts = [] as list<string>;
        for (item in value as list<any>) { parts.push(describe(item)); }
        return "[" + parts.join(",") + "]";
    }
    if (value instanceof dict) {
        let parts = [] as list<string>;
        for (key in (value as dict<string, any>).keys()) {
            if (key != "self") { parts.push((key as string) + "=" + describe((value as dict<string, any>)[key])); }
        }
        return "{" + parts.join(",") + "}";
    }
    return value as string;
}
export func seen(): int { return calls; }
export func add(dict<string, any> target, string key, any value): dict<string, any> {
    target[key] = value;
    return target;
}
export class Base { string name; func Base(string name) { this.name = name; } }
export class Child extends Base { func Child(string name) { parent(name); } }
export func makeBase(): any { return Base("base"); }
export func makeChild(): any { return Child("child"); }
`

const collectionArgumentProgram = `import io;
import async;
import donor;
int local = 7;
func run(): void {
    io.println(donor.describe({"a": 1, "b": [1, "x", {"c": 2.5}]}));
    io.println(donor.describe({"f": func(): int { local = local + 1; return local; }}));
    io.println(donor.describe([1, [2, {"deep": [func(): int { return local; }]}]]));
    io.println(donor.describe([] as list<any>));
    let shared = {"n": 1} as dict<string, any>;
    donor.add(shared, "m", 2);
    donor.add(shared, "g", func(): string { return "late"; });
    shared["self"] = shared;
    io.println(donor.describe(shared));
    io.println(donor.seen());
}
run();
let task = async.run(func(): void { run(); });
await task;
func name(any value): string { return (value as donor.Base).name; }
for (item in [donor.makeChild(), donor.makeBase(), donor.makeChild(), donor.makeBase()]) { io.println(name(item)); }
for (item in [donor.makeBase(), 3, donor.makeChild(), "text", null]) {
    try { io.println(name(item)); } catch (Error e) { io.println(e.message); }
}
func child(any value): string { return (value as donor.Child).name; }
for (item in [donor.makeChild(), donor.makeBase(), donor.makeChild()]) {
    try { io.println(child(item)); } catch (Error e) { io.println(e.message); }
}
func ints(any value): int { return (value as list<int>).length(); }
let typed = [1, 2] as list<int>;
for (item in [typed, typed, [1, 2, 3], ["a"], typed]) {
    try { io.println(ints(item)); } catch (Error e) { io.println("refused"); }
}
`

func TestParityCollectionsPassedToOtherModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "donor.gb"), []byte(collectionArgumentDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, collectionArgumentProgram)
	if ev != vm {
		t.Fatalf("outputs differ\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
}

func TestParityNumericEqualityAcrossKinds(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
let big = 9223372036854775807 + 1;
let values = [1, 1.0, 1f, 2, 1.5, 1.5f, big, big as decimal, 0f / 0f, "1", true, null] as list<any>;
for (a in values) {
    let row = [] as list<string>;
    for (b in values) { row.push(([a] == [b]) ? "1" : "0"); row.push((a == b) ? "1" : "0"); }
    io.println(row.join(""));
}
`)
	if ev != vm {
		t.Fatalf("outputs differ\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
}
