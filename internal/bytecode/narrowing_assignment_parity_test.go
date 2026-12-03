package bytecode_test

import "testing"

func TestParityAssignmentInNarrowedBranch(t *testing.T) {
	src := `import io;

class Shape {
    string kind = "shape";
}

class Circle extends Shape {
    func radius(): int { return 2; }
}

func pick(any input): any {
    any value = input;
    if (value instanceof string) {
        value = null;
    }
    return value;
}

func follow(any v): string {
    if (v instanceof int) {
        v = "abc";
        return v.upper();
    }
    return "-";
}

func nullable(?string s): ?string {
    if (s != null) {
        s = null;
    }
    return s;
}

func guard(?string s): ?string {
    if (s == null) {
        return "none";
    }
    s = null;
    return s;
}

func compound(any v): any {
    if (v instanceof string) {
        v = 5;
        v += 1;
        v++;
    }
    return v;
}

func loop(any v): any {
    if (v instanceof string) {
        int i = 0;
        while (i < 3) {
            v = i;
            i++;
        }
    }
    return v;
}

func closure(any v): any {
    if (v instanceof string) {
        let f = func(): void { v = 9; };
        f();
    }
    return v;
}

func shape(Shape s): string {
    if (s instanceof Circle) {
        s = Shape();
    }
    return s.kind;
}

func bad(any x): string {
    string s = "a";
    try {
        if (s instanceof string) {
            s = x as any;
        }
    } catch (TypeError e) {
        return "TypeError";
    }
    return s;
}

io.println("${pick("x")} ${pick(3)} ${follow(1)} ${nullable("x")} ${guard("x")}");
io.println("${compound("x")} ${loop("x")} ${closure("x")} ${shape(Circle())} ${bad(5)}");
`
	ev, vm := parityOutputs(t, src)
	want := "null 3 ABC null null\n7 2 9 shape TypeError\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output %q, evaluator %q", vm, ev)
	}
}
