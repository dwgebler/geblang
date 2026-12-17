package bytecode_test

import "testing"

const declarationInitializerScopeProgram = `import io;

func lengthOf(string s): int {
    if (true) {
        int s = s.length();
        return s;
    }
    return 0;
}

class Labeller {
    func size(string label): int {
        if (true) {
            const label = label.length();
            return label * 2;
        }
        return 0;
    }
}
class SubLabeller extends Labeller {}

let measure = func(list<int> xs): int {
    if (true) {
        let xs = xs.length();
        return xs;
    }
    return 0;
};

string text = "outer";
if (true) {
    int text = text.length();
    io.println(text);
}
io.println(text);
io.println(lengthOf("abc"));
io.println(Labeller().size("four"));
io.println(SubLabeller().size("four"));
io.println(measure([1, 2]));
`

func TestDeclarationInitializer_ReadsOuterBinding_MatchesEvaluator(t *testing.T) {
	ev, vm := parityOutputs(t, declarationInitializerScopeProgram)

	want := "5\nouter\n3\n8\n8\n2\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q vm=%q want %q", ev, vm, want)
	}
}
