package bytecode_test

import "testing"

func TestReflectMethodsAcceptsEnumVariantParity(t *testing.T) {
	donor := `module shades;
import reflect;

export enum Shade {
    Pale;

    func toneName(): string { return "tone"; }
}

export func methodsOf(any value): list {
    return reflect.methods(value);
}
`
	source := `
import io;
import reflect;
import shades;

enum Shape {
    Circle(int),
    Dot;

    func areaHint(): string { return "a"; }
}

io.println(reflect.methods(Shape.Circle(1)));
io.println(reflect.methods(Shape.Dot));
io.println(reflect.methods(shades.Shade.Pale));
io.println(shades.methodsOf(Shape.Dot));
`
	want := "[\"areaHint\"]\n[\"areaHint\"]\n[\"toneName\"]\n[\"areaHint\"]\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"shades.gb": donor}, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
