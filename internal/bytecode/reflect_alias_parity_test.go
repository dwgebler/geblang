package bytecode_test

import "testing"

func TestParityReflectLookups_ThroughImportAlias_MatchPlainImport(t *testing.T) {
	// Arrange
	source := `import io;
import reflect;
import reflect as rr;

class Foo {}
interface Shape {}
func helper(): int { return 1; }

any text = "abc";
io.println("${rr.class("Foo")} ${rr.interface("Shape")} ${rr.function("helper") != null} ${rr.module("io") != null}");
io.println("${rr.classes().length() == reflect.classes().length()} ${rr.class(text)}");
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "<class Foo> <interface Shape> true true\ntrue null\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityReflectLookups_AsFunctionValues_ResolveNames(t *testing.T) {
	// Arrange
	source := `import io;
import reflect;
import reflect as rr;

class Foo {}
interface Shape {}

func apply(func f, string name): any {
    return f(name);
}

let findClass = reflect.class;
let findAliased = rr.class;
let listClasses = rr.classes;
io.println("${findClass("Foo")} ${findAliased("Foo")} ${apply(rr.interface, "Shape")}");
io.println("${listClasses().length() == reflect.classes().length()}");
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "<class Foo> <class Foo> <interface Shape>\ntrue\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
