package bytecode

import (
	"io"
	"sort"
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func placeholderFields(t *testing.T, source, class string) string {
	t.Helper()
	vm, _ := runForGlobals(t, source)
	for i := range vm.curMod.Chunk.Classes {
		if vm.curMod.Chunk.Classes[i].Name != class {
			continue
		}
		var names []string
		for _, segment := range vm.constructPlanFor(int64(i)).segments {
			for _, step := range segment.steps {
				if step.placeholder {
					names = append(names, step.name)
				}
			}
		}
		sort.Strings(names)
		return strings.Join(names, ",")
	}
	t.Fatalf("class %s not found", class)
	return ""
}

func TestConstructPlan_MarksDefaultsTheConstructorOverwritesFirst(t *testing.T) {
	source := `class Item {
    int id;
    string name = "x";
    list<string> tags = [];
    dict<string, int> counts = {};
    list<int> late = [];
    func Item(int id, list<string> tags) {
        this.id = id;
        this.tags = tags;
        this.name = "item";
        this.counts = {"a": this.tags.length()};
        this.late = [];
    }
}
let it = Item(1, ["a"]);
`

	got := placeholderFields(t, source, "Item")

	if got != "name,tags" {
		t.Fatalf("placeholders %q", got)
	}
}

func TestConstructPlan_KeepsDefaultsWhenTheConstructorMayRead(t *testing.T) {
	cases := map[string]string{
		"optional parameter": `class A {
    list<int> xs = [];
    func A(list<int> xs, int n = 1) { this.xs = xs; }
}
let a = A([1]);
`,
		"overloaded": `class A {
    list<int> xs = [];
    func A(list<int> xs) { this.xs = xs; }
    func A(int n) { this.xs = [n]; }
}
let a = A([1]);
`,
		"call first": `func note(): void {}
class A {
    list<int> xs = [];
    func A(list<int> xs) { note(); this.xs = xs; }
}
let a = A([1]);
`,
		"subclass": `class Base {
    func Base() {}
}
class A extends Base {
    list<int> xs = [];
    func A(list<int> xs) { this.xs = xs; }
}
let a = A([1]);
`,
		"generic": `class A<T> {
    list<int> xs = [];
    func A(list<int> xs) { this.xs = xs; }
}
let a = A<string>([1]);
`,
		"decorated field": `func keep(any value): any { return value; }
class A {
    @keep
    list<int> xs = [];
    func A(list<int> xs) { this.xs = xs; }
}
let a = A([1]);
`,
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			got := placeholderFields(t, source, "A")

			if got != "" {
				t.Fatalf("placeholders %q", got)
			}
		})
	}
}

func TestConstructPlan_DecodedChunk_MarksTheSameDefaults(t *testing.T) {
	source := `class Item {
    list<string> tags = [];
    func Item(list<string> tags) { this.tags = tags; }
}
let it = Item(["a"]);
`
	chunk, err := Compile(parser.New(lexer.New(source)).ParseProgram(), []byte(source), "")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := Encode(chunk)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(encoded)
	if err != nil {
		t.Fatal(err)
	}
	vm := NewVM(decoded, io.Discard)
	if err := vm.Run(); err != nil {
		t.Fatal(err)
	}

	plan := vm.constructPlanFor(0)

	if len(plan.segments) != 1 || len(plan.segments[0].steps) != 1 || !plan.segments[0].steps[0].placeholder {
		t.Fatalf("tags default not marked after decoding")
	}
}
