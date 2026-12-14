package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

const immutableDonorSource = `module immdonor;

export func Tag(any target): any {
    return target;
}

@immutable
export class Point {
    int x;
    func Point(int x) {
        this.x = x;
    }
}

@immutable
@Tag
export class Tagged {
    int z = 0;
}

@Tag
export class Plain {
}
`

func TestParityReflectImmutable_ImportedClass_KeepsDecorator(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "immdonor.gb"), []byte(immutableDonorSource), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import reflect;
import immdonor;
from immdonor import Point;

class Sub extends immdonor.Point {
    func Sub() {
        parent(1);
    }
}

func names(any cls): string {
    list<string> out = [];
    for (any d in reflect.decorators(cls)) {
        out.push(d["name"] as string);
    }
    return out.join(",");
}

io.println("${reflect.hasDecorator(immdonor.Point, "immutable")} ${reflect.hasDecorator(Point, "immutable")}");
io.println("${reflect.hasDecorator(immdonor.Plain, "immutable")} ${reflect.hasDecorator(Sub, "immutable")}");
io.println("${names(immdonor.Tagged)}|${names(immdonor.Point)}|${names(immdonor.Plain)}");
`

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "true true\nfalse false\nimmutable,Tag|immutable|Tag\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestReflectDecorators_ImmutableClass_SurviveEncodeDecode(t *testing.T) {
	// Arrange
	p := parser.New(lexer.New(immutableDonorSource))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(immutableDonorSource), "test")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}

	// Act
	data, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode error: %v", err)
	}
	decoded, err := bytecode.Decode(data)
	if err != nil {
		t.Fatalf("decode error: %v", err)
	}

	// Assert
	got := map[string]string{}
	for _, class := range decoded.Classes {
		got[class.Name] = decoratorNames(class.ReflectionDecorators())
	}
	want := map[string]string{"Point": "immutable", "Tagged": "immutable,Tag", "Plain": "Tag"}
	for name, names := range want {
		if got[name] != names {
			t.Fatalf("class %s decorators after decode = %q, want %q", name, got[name], names)
		}
	}
}

func decoratorNames(decorators []runtime.DecoratorMetadata) string {
	out := ""
	for i, d := range decorators {
		if i > 0 {
			out += ","
		}
		out += d.Name
	}
	return out
}
