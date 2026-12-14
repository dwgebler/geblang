package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const fieldSlotTemplateProgram = `import io;

interface Named {
    string label;
}

class Record implements Named {
    int id;
    string name = "x";
    list<string> tags = [];
    dict<string, int> counts = {};
    set<int> seen = {1};
    float score = 0.5f;
    decimal amount = 1.25;
    ?string note = null;
    int version = 1;

    func Record(int id) {
        this.id = id;
    }
}

class Base {
    string kind = "base";
    list<int> items = [1];
    int shared = 1;
}

class Derived extends Base {
    string kind = "derived";
    int extra = 7;

    func Derived() {
        parent();
    }
}

class Stamped {
    static int counter = 0;
    int stamp = Stamped.next();
    string tag = "t";

    static func next(): int {
        Stamped.counter = Stamped.counter + 1;
        return Stamped.counter;
    }
}

class Pair<T> {
    list<T> items = [];
    int size = 0;

    func Pair(T a) {
        this.items.push(a);
        this.size = 1;
    }
}

class Bad extends Error {
    string code = "E1";
}

for (int round = 0; round < 3; round++) {
    Record a = Record(1);
    Record b = Record(2);
    a.tags.push("a${round}");
    a.counts["k"] = round;
    a.seen.add(round + 5);
    io.println("${a.tags} ${b.tags} ${a.counts} ${b.counts} ${a.seen} ${b.seen}");
    io.println("${a.label} ${a.name} ${a.score} ${a.amount} ${a.note} ${a.version} ${b.id}");
    a.label = "L";
    io.println("${a.label} ${b.label}");
    Derived d = Derived();
    d.items.push(round);
    io.println("${d.kind} ${d.items} ${Derived().items} ${d.shared} ${d.extra}");
    Stamped s = Stamped();
    io.println("${s.stamp} ${s.tag}");
    Pair<string> p = Pair("q");
    io.println("${p.items} ${p.size}");
    try {
        any bogus = "nope";
        b.version = bogus;
    } catch (Error e) {
        io.println(e.getClass());
    }
    try {
        any wrong = 5;
        a.tags.push(wrong);
    } catch (Error e) {
        io.println(e.getClass());
    }
    Bad bad = Bad("boom");
    io.println("${bad.code} ${bad.message}");
}
`

const fieldSlotTemplateWant = `["a0"] [] {"k": 0} {} set{1, 5} set{1}
null x 0.5 1.25 null 1 2
L null
derived [1, 0] [1] 1 7
1 t
["q"] 1
TypeError
TypeError
E1 boom
["a1"] [] {"k": 1} {} set{1, 6} set{1}
null x 0.5 1.25 null 1 2
L null
derived [1, 1] [1] 1 7
2 t
["q"] 1
TypeError
TypeError
E1 boom
["a2"] [] {"k": 2} {} set{1, 7} set{1}
null x 0.5 1.25 null 1 2
L null
derived [1, 2] [1] 1 7
3 t
["q"] 1
TypeError
TypeError
E1 boom
`

func TestParityFieldSlotTemplate_RepeatedConstructionMatchesEvaluator(t *testing.T) {
	// Act
	ev, vm := parityOutputs(t, fieldSlotTemplateProgram)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != fieldSlotTemplateWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, fieldSlotTemplateWant)
	}
}

func TestFieldSlotTemplate_SurvivesChunkRoundTrip(t *testing.T) {
	// Arrange
	p := parser.New(lexer.New(fieldSlotTemplateProgram))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(fieldSlotTemplateProgram), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	encoded, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	// Act
	decoded, err := bytecode.Decode(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	var out bytes.Buffer
	runErr := bytecode.NewVM(decoded, &out).Run()

	// Assert
	if runErr != nil {
		t.Fatalf("vm error: %v", runErr)
	}
	if out.String() != fieldSlotTemplateWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", out.String(), fieldSlotTemplateWant)
	}
}

func TestParityFieldSlotTemplate_CrossModuleClassesAndParents(t *testing.T) {
	// Arrange
	donor := `module slot_template_donor;

export class Box {
    list<int> items = [];
    string label = "box";
    int count = 0;
}

export class Crate extends Box {
    string label = "crate";
    func Crate() { parent(); }
}

export func fill(int n): string {
    Box first = Box();
    first.items.push(n);
    return "${first.items} ${Box().items}";
}
`
	main := `import io;
import slot_template_donor;

class Local extends slot_template_donor.Box {
    dict<string, int> seen = {};
    func Local() { parent(); }
}

for (int i = 0; i < 3; i++) {
    slot_template_donor.Box b = slot_template_donor.Box();
    b.items.push(i);
    Local l = Local();
    l.items.push(i * 10);
    l.seen["r"] = i;
    io.println("${b.items} ${slot_template_donor.Box().items} ${l.items} ${l.seen} ${Local().seen} ${l.label}");
    io.println("${slot_template_donor.Crate().label} ${slot_template_donor.fill(i)}");
}
`

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"slot_template_donor.gb": donor}, main)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "[0] [] [0] {\"r\": 0} {} box\ncrate [0] []\n[1] [] [10] {\"r\": 1} {} box\ncrate [1] []\n[2] [] [20] {\"r\": 2} {} box\ncrate [2] []\n"
	if vm != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, want)
	}
}
