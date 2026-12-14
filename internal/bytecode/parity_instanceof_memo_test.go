package bytecode_test

import (
	"testing"
)

const instanceofMemoProgram = `import io;

interface Drawable {
    func draw(): string;
}

class Shape {}

class Square extends Shape implements Drawable {
    func draw(): string { return "sq"; }
}

class Circle extends Shape {}

class Other {}

class Real {}

func swap(any cls): any {
    return func(any ... args): any {
        return Real();
    };
}

@swap
class Fake {}

class Box<T> {
    T item;
    func Box(T item) { this.item = item; }
}

func isShape(any v): bool {
    return v instanceof Shape;
}

func isDrawable(any v): bool {
    return v instanceof Drawable;
}

func isFake(any v): bool {
    return v instanceof Fake;
}

func isMaybeShape(any v): bool {
    return v instanceof ?Shape;
}

list<any> values = [Square(), Circle(), Other(), Square(), null, 5, "s", Circle(), Box(1)];
for (int round = 0; round < 2; round++) {
    list<bool> shapes = [];
    list<bool> drawables = [];
    list<bool> maybe = [];
    for (v in values) {
        shapes.push(isShape(v));
        drawables.push(isDrawable(v));
        maybe.push(isMaybeShape(v));
    }
    io.println(shapes);
    io.println(drawables);
    io.println(maybe);
}
list<bool> fakes = [];
for (int i = 0; i < 3; i++) {
    fakes.push(isFake(Real()));
    fakes.push(isFake(Fake()));
}
io.println(fakes);
int hits = 0;
any s = Square();
for (int i = 0; i < 100; i++) {
    if (s instanceof Shape) {
        hits = hits + 1;
    }
    if (s instanceof Circle) {
        hits = hits + 1000;
    }
}
io.println(hits);
Box<int> b = Box(1);
io.println("${b instanceof Box} ${b instanceof Box<int>} ${b instanceof Box<string>}");
`

const instanceofMemoWant = `[true, true, false, true, false, false, false, true, false]
[true, false, false, true, false, false, false, false, false]
[true, true, false, true, true, false, false, true, false]
[true, true, false, true, false, false, false, true, false]
[true, false, false, true, false, false, false, false, false]
[true, true, false, true, true, false, false, true, false]
[false, true, false, true, false, true]
100
true true false
`

func TestParityInstanceofMemo_RepeatedChecksMatchEvaluator(t *testing.T) {
	// Act
	ev, vm := parityOutputs(t, instanceofMemoProgram)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != instanceofMemoWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, instanceofMemoWant)
	}
}

func TestParityInstanceofMemo_SameClassNameInTwoModules(t *testing.T) {
	// Arrange
	donor := `module memo_donor;

export class Shape {}

export class Square extends Shape {}

export func isShape(any v): bool {
    return v instanceof Shape;
}
`
	main := `import io;
import memo_donor;

class Shape {}

class Square extends Shape {}

func isShape(any v): bool {
    return v instanceof Shape;
}

list<any> values = [Square(), memo_donor.Square(), Square(), memo_donor.Square()];
for (int round = 0; round < 2; round++) {
    list<bool> here = [];
    list<bool> there = [];
    for (v in values) {
        here.push(isShape(v));
        there.push(memo_donor.isShape(v));
    }
    io.println("${here} ${there}");
}
`

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"memo_donor.gb": donor}, main)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "[true, false, true, false] [false, true, false, true]\n[true, false, true, false] [false, true, false, true]\n"
	if vm != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, want)
	}
}
