package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestParityReflectLocationNamesDeclaredEntryModule(t *testing.T) {
	modules := map[string]string{
		"locdonor.gb": `module locdonor;
import reflect;
export class Base { func base(): int { return 1; } }
export func moduleOf(any target): string { return reflect.location(target)["module"]; }
`,
	}
	source := `module entryprobe;
import io;
import reflect;
import locdonor;
class Box extends locdonor.Base {
    func size(): int { return 1; }
    static func make(): Box { return Box(); }
}
interface Shape { func area(): int; }
enum Color { Red }
func plain(): int { return 0; }
init {
    io.println(reflect.location(Box));
    io.println([reflect.location(Box())["module"], reflect.location(plain)["module"], reflect.location(Shape)["module"]]);
    io.println([reflect.location(Box().size)["module"], reflect.location(Box.make)["module"], reflect.location(reflect.method(Box, "size"))["module"]]);
    io.println([reflect.location(func(): int { return 1; })["module"], reflect.location(Box().base)["module"], reflect.location(locdonor.Base)["module"]]);
    io.println([locdonor.moduleOf(Box), locdonor.moduleOf(Box()), locdonor.moduleOf(plain), locdonor.moduleOf(Shape)]);
    io.println(reflect.location(Color));
}
`
	want := "{\"column\": 1, \"line\": 5, \"module\": \"entryprobe\"}\n" +
		"[\"entryprobe\", \"entryprobe\", \"entryprobe\"]\n" +
		"[\"entryprobe\", \"entryprobe\", \"entryprobe\"]\n" +
		"[\"entryprobe\", \"locdonor\", \"locdonor\"]\n" +
		"[\"entryprobe\", \"entryprobe\", \"entryprobe\", \"entryprobe\"]\n" +
		"{\"column\": 1, \"line\": 10, \"module\": \"entryprobe\"}\n"
	evalOut, vmOut := parityModuleOutputs(t, modules, source)
	if evalOut != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", evalOut, want)
	}
	if vmOut != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vmOut, want)
	}
}

func TestParityReflectLocationScriptEntryModuleIsEmpty(t *testing.T) {
	source := `import io;
import reflect;
class Box {}
func plain(): int { return 0; }
io.println([reflect.location(Box)["module"], reflect.location(plain)["module"]]);
`
	want := "[\"\", \"\"]\n"
	evalOut, vmOut := parityOutputs(t, source)
	if evalOut != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", evalOut, want)
	}
	if vmOut != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vmOut, want)
	}
}

func TestChunkDeclaredModuleSurvivesEncoding(t *testing.T) {
	p := parser.New(lexer.New("module some.entry;\nfunc f(): int { return 1; }\n"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	if chunk.DeclaredModule != "some.entry" {
		t.Fatalf("compiled DeclaredModule = %q", chunk.DeclaredModule)
	}
	data, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := bytecode.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.DeclaredModule != "some.entry" {
		t.Fatalf("decoded DeclaredModule = %q", decoded.DeclaredModule)
	}
}
