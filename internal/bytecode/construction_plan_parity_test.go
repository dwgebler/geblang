package bytecode_test

import (
	"strings"
	"testing"
)

const constructionPlanProgram = `import io;

int counter = 0;
func nextId(): int {
    counter = counter + 1;
    return counter;
}

func upper(string v): string { return v.upper(); }

class Animal {
    string kind = "animal";
    list<string> tags = [];
    int id = nextId();
    func Animal(string kind) { this.kind = kind; }
}

class Dog extends Animal {
    @upper
    string sound = "woof";
    func Dog() { parent("dog"); }
}

class Puppy extends Dog {}

class Gauge {
    float level;
    decimal exact;
    func Gauge(float level, decimal exact) {
        this.level = level;
        this.exact = exact;
    }
}

class Pair {
    string text;
    func Pair(int a) { this.text = "int ${a}"; }
    func Pair(string s) { this.text = "string ${s}"; }
}

class Box<T> {
    T value;
    func Box(T value) { this.value = value; }
}

class Shape {
    @abstract
    func area(): int { return 0; }
}
class Square extends Shape {}

@immutable
class Frozen {
    int v;
    func Frozen(int v) { this.v = v; }
}

class Failure extends ValueError {
    int code = 9;
    func Failure(string message) { parent(message); }
}

for (int i = 0; i < 3; i++) {
    let d = Puppy();
    d.tags.push("t${i}");
    io.println("${d.kind} ${d.sound} ${d.id} ${d.tags}");
    let g = Gauge(2, 3);
    io.println("${typeof(g.level)} ${typeof(g.exact)} ${g.level} ${g.exact}");
    io.println(Pair(i).text + " " + Pair("s${i}").text);
    io.println("${Box<int>(i).value} ${Box(i).value}");
    any bad = "x";
    try { Box<int>(bad); } catch (TypeError e) { io.println("box: " + e.message); }
    try { Gauge(bad, 1); } catch (TypeError e) { io.println("gauge: " + e.message); }
    try { Square(); } catch (RuntimeError e) { io.println("abstract: " + e.message); }
    let f = Frozen(i);
    try { f.v = 9; } catch (Error e) { io.println("frozen ${f.v}"); }
    try { throw Failure("bad"); } catch (Failure e) { io.println("failure ${e.code} " + e.message); }
}
`

func TestParityRepeatedConstructionKeepsPerInstanceRules(t *testing.T) {
	ev, vm := parityOutputs(t, constructionPlanProgram)
	if ev != vm {
		t.Fatalf("parity mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	ev2, vm2 := parityModuleOutputs(t, map[string]string{}, constructionPlanProgram)
	if ev2 != vm2 || vm2 != vm {
		t.Fatalf("loader parity mismatch\nevaluator:\n%s\nvm:\n%s", ev2, vm2)
	}
	for _, want := range []string{"dog WOOF 1 [\"t0\"]", "dog WOOF 3 [\"t2\"]", "float decimal 2 3.0", "int 1 string s1", "box: ", "gauge: ", "abstract: cannot instantiate Square", "frozen 2", "failure 9 bad"} {
		if !strings.Contains(vm, want) {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}

const constructionPlanDonor = `module cp_donor;

func stamp(): int { return 7; }

export interface Named {
    string label;
    func describe(): string { return "named " + this.label; }
}

export class Base {
    int seed = 1;
    list<int> history = [];
    int computed = stamp() * 2;
    func Base(int seed) { this.seed = seed; }
}

export class Shape {
    @abstract
    func area(): int { return 0; }
}

export func makeBase(int seed): Base { return Base(seed); }
`

func TestParityRepeatedCrossModuleConstruction(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"cp_donor.gb": constructionPlanDonor})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import cp_donor;

class Local extends cp_donor.Base {
    int extra = 3;
    func Local(int seed) { parent(seed); }
}
class Deeper extends Local {
    func Deeper() { parent(40); }
}
class Tagged implements cp_donor.Named {
    func Tagged(string label) { this.label = label; }
}
class Circle extends cp_donor.Shape {
    int r;
    func Circle(int r) { this.r = r; }
    func area(): int { return 3 * this.r * this.r; }
}
class Broken extends cp_donor.Shape {}

for (int i = 0; i < 3; i++) {
    let l = Local(i);
    l.history.push(i);
    let d = Deeper();
    io.println("${l.seed} ${l.history} ${l.computed} ${l.extra} ${d.seed} ${d.history} ${d.computed}");
    io.println(Tagged("t${i}").describe() + " " + "${cp_donor.makeBase(i).seed} ${Circle(i).area()}");
    try { Broken(); } catch (RuntimeError e) { io.println("abstract: " + e.message); }
}
`)
	if ev != vm {
		t.Fatalf("parity mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{"2 [2] 14 3 40 [] 14", "named t1 1 3", "abstract: cannot instantiate Broken"} {
		if !strings.Contains(vm, want) {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}
