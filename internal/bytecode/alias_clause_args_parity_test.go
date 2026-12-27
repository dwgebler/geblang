package bytecode_test

import "testing"

func TestAliasClauseArguments_StandForTheirType(t *testing.T) {
	const program = `
import io;
type Num = int;
type Words = list<string>;
interface Named<A> { func shows(any v): string { return "${A} ${v instanceof A}"; } }
interface Loud<B> extends Named<Num> { }
class Base<T> implements Named<Num> {
    T held;
    func Base(T first) { this.held = first; }
    func put(T next): void { this.held = next; }
    func set(any next): void { this.held = next; }
    func kind(): string { return "${T}"; }
}
class Number extends Base<Num> { func Number(any v) { parent(v); } func up(any v): void { parent.put(v); } }
class Text extends Base<Words> { func Text(any v) { parent(v); } }
class Low extends Number { func Low() { parent(1); } }
class Shout implements Loud<string> { }
enum Mode implements Named<Num> { On; }
func attempt(callable step): string { try { return "${step()}"; } catch (Error e) { return e.message; } }
let number = Number(5);
any four = 4;
any word = "w";
number.put(four);
number.up(four);
number.set(four);
io.println("${number.held} ${number.kind()} ${number.shows(1)} ${Low().kind()}");
io.println(attempt(func(): any { return Number(word).held; }));
io.println(attempt(func(): any { return number.up(word); }));
io.println(attempt(func(): any { return number.set(word); }));
io.println("${Text(["a"]).held}");
io.println("${Shout().shows(1)} ${Mode.On.shows("s")}");
any object = number;
io.println("${object instanceof Base<int>} ${object instanceof Base<Num>} ${object instanceof Base<string>}");
`
	const want = `4 int int true int
Base expects int for parameter 'first', got string
Base.put expects int for parameter 'next', got string
cannot assign string to T (int) field Number.held
["a"]
int true int false
true true false
`

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
	}
}
