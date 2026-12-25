package bytecode_test

import "testing"

func TestNestedOverloads_SelectByTheSameRulesAsTopLevelOnes(t *testing.T) {
	// Arrange
	modules := map[string]string{"shapes.gb": `module shapes;
import datetime;
export interface Named { func name(): string; }
export class Base implements Named { func name(): string { return "base"; } }
export class Child extends Base {}
export enum Level { Low, High }
export func picker(): any {
    func f(Named v): string { return "Named"; }
    func f(Level v): string { return "Level"; }
    func f(datetime.Instant v): string { return "Instant"; }
    func f(Error v): string { return "Error"; }
    func f(func(int): int v): string { return "func(int)"; }
    func f(func(string): string v): string { return "func(string)"; }
    func f(list<int> v): string { return "list<int>"; }
    func f(list<string> v): string { return "list<string>"; }
    func f(dict<string, Base> v): string { return "dict of Base"; }
    func f(int v): string { return "int"; }
    func f(float v): string { return "float"; }
    func f(int a, int b = 2): string { return "two ints"; }
    return f;
}
`}
	main := `import io;
import datetime;
import shapes;
let here = shapes.picker();
func local(): any {
    func f(shapes.Base v): string { return "Base"; }
    func f(Error v): string { return "Error"; }
    func f(decimal v): string { return "decimal"; }
    func f(string v, any... rest): string { return "string+${rest.length}"; }
    return f;
}
func show(any f, any v): void { try { io.println(f(v)); } catch (Error e) { io.println(e.message); } }
class Mine extends shapes.Child {}
for (v in [shapes.Child(), Mine(), shapes.Level.Low, datetime.Instant(2024, 1, 31, 9, 0, 0), TypeError("t"), (int n) => n + 1, (string s) => s, [1], ["a"], {"k": Mine()}, 1.5f, true]) {
    show(here, v);
}
io.println(here(1, 2));
io.println([shapes.Child(), Mine()].map(here));
for (v in [Mine(), TypeError("t"), 3, 1.5, "s", null]) { show(local(), v); }
io.println(local()("s", 1, 2));
`
	want := `Named
Named
Level
Instant
Error
func(int)
func(string)
list<int>
list<string>
dict of Base
float
no matching overload for f
two ints
["Named", "Named"]
Base
Error
decimal
decimal
string+0
no matching overload for f
string+2
`

	// Act
	ev, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
