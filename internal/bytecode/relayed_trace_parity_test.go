package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const relayedTraceLow = `module rlow;
import errors;
import io;
export func trail(Error e): string {
    string out = e.message;
    for (f in errors.frames(e)) { out += " ${f["function"]}:${f["line"]}"; }
    return out;
}
export func seen(string at): string {
    try { throw ValueError(at); } catch (ValueError e) { return trail(e); }
}
export func fails(int n): int { throw ValueError("x${n}"); }
export func again(int n): int { try { return fails(n); } catch (ValueError e) { throw e; } }
export func renewed(int n): int { try { return fails(n); } catch (ValueError e) { throw RuntimeError("new"); } }
export func cleans(int n): int { try { return again(n); } finally { io.println("finally " + seen("f")); } }
export class Held { func __exit(): void {} }
export func withs(int n): int { with (h = Held()) { return again(n); } }
export func calls(any f): any { return f(); }
export func callsAgain(any f): any { try { return f(); } catch (Error e) { throw e; } }
export func numbers(int n): generator<int> { yield 1; yield again(n); }
export interface Named {
    func name(): string;
    func describe(): string { return seen("d") + " | " + this.name(); }
    func breaks(int n): int { return again(n); }
    func catches(int n): string { try { return "${this.breaks(n)}"; } catch (ValueError e) { return trail(e); } }
    func over(any f): string { return [1].map(func(int i): string { return f() + " | " + this.name(); })[0]; }
}
export interface Picky {
    func pick(int n): string { return seen("int"); }
    func pick(string s): string { return seen("str") + " | " + this.pick(3); }
    func named(int a, int b): string { return seen("named") + " | " + this.pick("ab"); }
}
export class Shape {
    @abstract
    func area(): string { return ""; }
    func report(): string { return seen("r") + " | " + this.area(); }
    static func make(): string { return seen("s"); }
}
export class Base {
    string text;
    string first = seen("field");
    func Base() { this.text = this.first + " | " + seen("c") + " | " + this.hook(); }
    func hook(): string { return "base"; }
}
`

const relayedTraceStart = `module rstart;
export class Hop {
    func down(int n, any last): int { if (n == 0) { return this.take(last); } return this.down(n - 1, last) + 1; }
    func take(int n): int { return n; }
    func take(string s): int { return this.down(s as any, 0); }
    func endless(int n): int { return this.endless(n + 1) + 1; }
}
`

const relayedTraceMid = `module rmid;
import rlow;
export func again(int n): int { return rlow.again(n); }
export func twice(int n): int { try { return rlow.again(n); } catch (ValueError e) { throw e; } }
export class Dog implements rlow.Named { func name(): string { return rlow.seen("n"); } }
export class Deco implements rlow.Named {
    @wrap
    func name(): string { return rlow.seen("deco"); }
}
export class Square extends rlow.Shape {
    func area(): string { return rlow.seen("a"); }
    static func make(): string { return rlow.Shape.make(); }
}
export class Mid extends rlow.Base { func hook(): string { return rlow.seen("h"); } }
export class Picks implements rlow.Picky {}
export class Plain { string own = rlow.seen("own"); }
export class Breaks { int n = rlow.again(7); }
export interface Deep extends rlow.Named { func deep(): string { return this.describe(); } }
export class Stacked {
    @wrap @wrap
    func run(int n): int { return rlow.again(n); }
}
func wrap(func f): func { return func(any ...args): any { return f(...args); }; }
`

const relayedTraceProgram = `import io;
import async;
import rlow;
import rmid;
class Pup extends rmid.Dog {} class StackedChild extends rmid.Stacked {}
class Cat extends rmid.Dog { func name(): string { return rlow.seen("cat"); } }
class Call extends rmid.Dog { func describe(): string { return "over " + parent.describe(); } }
class Own implements rlow.Named { func name(): string { return rlow.seen("o"); } }
class Far implements rmid.Deep { func name(): string { return rlow.seen("far"); } }
class Tile extends rmid.Square { func area(): string { return rlow.seen("t") + " | " + parent.area(); } }
class Last extends rmid.Mid {
    func Last() { parent(); }
    func hook(): string { return rlow.seen("l") + " | " + parent.hook(); }
}
async func task(any f): any { return f(); }
async func taskAgain(any f): any { try { return f(); } catch (Error e) { throw e; } }
func waits(any f): any { return await task(f); }
func waitsAgain(any f): any { try { return await taskAgain(f); } catch (Error e) { throw e; } }
func gen(any f): generator<any> { yield f(); }
func drains(any g): any { for (v in g) { return v; } return null; }
func show(string at, any f): void {
    try { io.println("${at}: ${f()}"); } catch (Error e) { io.println("${at} threw " + rlow.trail(e)); }
}
func each(string name, any f): void {
    show("${name} plain", f);
    show("${name} task", func(): any { return waits(f); });
    show("${name} task again", func(): any { return waitsAgain(f); });
    show("${name} generator", func(): any { return drains(gen(f)); });
    show("${name} module", func(): any { return rlow.calls(f); });
    show("${name} map", func(): any { return [1].map(func(int i): any { return f(); })[0]; });
    show("${name} module task", func(): any { return rlow.calls(func(): any { return waits(f); }); });
}
each("again", func(): any { return rlow.again(1); });
each("mid again", func(): any { return rmid.again(1); });
each("twice", func(): any { return rmid.twice(1); });
each("renewed", func(): any { return rlow.renewed(1); });
each("cleans", func(): any { return rlow.cleans(1); });
each("withs", func(): any { return rlow.withs(1); });
each("numbers", func(): any { int t = 0; for (x in rlow.numbers(1)) { t += x; } return t; });
each("calls again", func(): any { return rlow.callsAgain(func(): any { return rmid.twice(2); }); });
each("dog", func(): any { return rmid.Dog().describe(); });
each("bound", func(): any { let m = rmid.Dog().describe; return m(); });
each("pup", func(): any { return Pup().describe(); });
each("bound pup", func(): any { let m = Pup().describe; return m(); });
each("cat", func(): any { return Cat().describe(); });
each("call", func(): any { return Call().describe(); });
each("own", func(): any { return Own().describe(); });
each("deep", func(): any { return Far().deep(); });
each("deco", func(): any { return rmid.Deco().describe(); });
each("breaks", func(): any { return Pup().breaks(1); });
each("catches", func(): any { return Pup().catches(1); });
each("over", func(): any { return Pup().over(func(): any { return rlow.seen("cb"); }); });
each("picks", func(): any { return rmid.Picks().pick("abc"); });
each("picks named", func(): any { return rmid.Picks().named(b: 2, a: 1); });
each("abstract", func(): any { return rmid.Square().report(); });
each("tile", func(): any { return Tile().report(); });
each("static", func(): any { return Tile.make(); });
each("inherited constructor", func(): any { return rmid.Mid().text; });
each("constructor", func(): any { return Last().text; });
each("field default", func(): any { return rmid.Plain().own; });
each("field default throws", func(): any { return rmid.Breaks().n; });
each("stacked", func(): any { return StackedChild().run(1); });
each("bound stacked", func(): any { let m = StackedChild().run; return m(1); });
`

func TestParityTracesThroughRelayedAndRethrownCalls(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	for name, source := range map[string]string{"rlow.gb": relayedTraceLow, "rmid.gb": relayedTraceMid} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, relayedTraceProgram)

	// Assert
	evLines, vmLines := strings.Split(ev, "\n"), strings.Split(vm, "\n")
	if len(evLines) != len(vmLines) {
		t.Fatalf("evaluator printed %d lines, vm %d", len(evLines), len(vmLines))
	}
	for i, want := range evLines {
		if vmLines[i] != want {
			t.Errorf("evaluator: %s\n       vm: %s", want, vmLines[i])
		}
	}
	for _, want := range []string{
		"again task threw x1 fails:12 again:13 <closure>:33 task:15 waits:17 <closure>:26 show:22 each:26 <top level>:33\n",
		"dog plain: d seen:10 Dog.describe:23 <closure>:41 show:22 each:25 <top level>:41 | n seen:10 Dog.name:5 Dog.describe:23 <closure>:41 show:22 each:25 <top level>:41\n",
		"field default plain: own seen:10 Plain:16 <closure>:60 show:22 each:25 <top level>:60\n",
	} {
		if !strings.Contains(vm, want) {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}

func TestParityUncaughtTraceOfRethrowInTask(t *testing.T) {
	// Arrange
	modules := map[string]string{"rlow": relayedTraceLow, "rmid": relayedTraceMid}
	for name, body := range map[string]string{
		"rethrown":         "return rlow.again(n);",
		"two modules away": "return rmid.again(n);",
		"rethrown twice":   "return rmid.twice(n);",
		"finally":          "try { return rmid.twice(n); } finally { int done = 1; }",
		"callback":         "return rlow.callsAgain(func(): any { return rmid.twice(n); }) as int;",
		"interface":        "return Pup().breaks(n);",
		"new error":        "return rlow.renewed(n);",
	} {
		t.Run(name, func(t *testing.T) {
			source := "import async;\nimport rlow;\nimport rmid;\nclass Pup extends rmid.Dog {}\nasync func work(int n): int { " + body + " }\nfunc waits(): int { return await work(2); }\nwaits();\n"

			// Act
			ev, vm := uncaughtOnBothBackendsModulesDir(t, modules, source)

			// Assert
			if ev != vm {
				t.Fatalf("evaluator:\n%s\nvm:\n%s", ev, vm)
			}
			if want := "  at work (line 5)\n  at waits (line 6)\n  at <top level> (line 7)"; !strings.Contains(vm, want) {
				t.Fatalf("missing %q in:\n%s", want, vm)
			}
		})
	}
}

func TestParityUncaughtTraceOfCallThatCannotStart(t *testing.T) {
	// Arrange
	modules := map[string]string{"rstart": relayedTraceStart}
	for name, call := range map[string]string{
		"no overload":    "down(4, 1.5)",
		"wrong argument": `down(4, "x")`,
		"depth limit":    "endless(0)",
	} {
		t.Run(name, func(t *testing.T) {
			source := "import rstart;\nclass Sub extends rstart.Hop {}\nSub()." + call + ";\n"

			// Act
			ev, vm := uncaughtOnBothBackendsModulesDir(t, modules, source)

			// Assert
			if ev != vm {
				t.Fatalf("evaluator:\n%s\nvm:\n%s", ev, vm)
			}
		})
	}
}

func TestParityTraceOfCallRelayedByRunningModule(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	for name, text := range map[string]string{
		"rlow": relayedTraceLow,
		"rrun": "module rrun;\nimport rlow;\nexport class Base implements rlow.Named { func name(): string { return rlow.seen(\"n\"); } }\nexport func runs(any f): any { return f(); }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name+".gb"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	source := "import io;\nimport rrun;\nclass Sub extends rrun.Base {}\nio.println(rrun.runs(func(): any { return Sub().describe(); }));\n"
	want := "n seen:10 Base.name:3 Base.describe:23 <closure>:4 runs:4 <top level>:4"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	if ev != vm || !strings.Contains(vm, want) {
		t.Fatalf("want %q\nevaluator:\n%s\nvm:\n%s", want, ev, vm)
	}
}
