package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestParityReflectComputedNames(t *testing.T) {
	donor := `module rcndonor;
import reflect;
func hidden(int n): int { return n + 100; }
export func pub(int n): int { return n + 1; }
export class DC {}
export func callByName(string name, int n): int { return reflect.function(name)(n); }
export func kindOf(string name): string { try { return "${typeof(reflect.class(name))}"; } catch (Error e) { return e.message; } }
`
	main := `import io;
import reflect;
import rcndonor;
from rcndonor import pub, DC;
func plain(int n): int { return n; }
func over(int n): int { return n; }
func over(string s): string { return "s:" + s; }
func tag(any f): any { return f; }
@tag
func decorated(int n): int { return n * 3; }
class Box {}
enum Color { Red }
interface Shape { func area(): int; }
any gv = Box;
func show(any v): string { return v == null ? "null" : "${typeof(v)}"; }
func fnOf(string name): string { try { return show(reflect.function(name)); } catch (Error e) { return e.message; } }
func classOf(string name): string { try { return show(reflect.class(name)); } catch (Error e) { return e.message; } }
for (string n in ["plain", "over", "decorated", "Box", "Color", "Shape", "gv", "pub", "DC", "rcndonor", "io", "nope", "rcndonor.pub", "rcndonor.DC", "Box.make", "plain.x"]) {
    io.println("${n}: ${fnOf(n)} | ${classOf(n)}");
}
string dp = "plain";
string dov = "over";
string dd = "decorated";
io.println([reflect.function(dp)(3), reflect.function(dov)("x"), reflect.function(dd)(2), reflect.function(dp) == plain]);
class Holder {
    func run(string name): string {
        any local = Box;
        try { return show(reflect.class(name)); } catch (Error e) { return e.message; }
    }
}
Holder h = Holder();
io.println([h.run("local"), h.run("this"), h.run("name")]);
func outer(string name): list<any> {
    any captured = Box;
    func plain(int n): int { return n * 1000; }
    func nested(): string { return show(reflect.class(name)); }
    let lambda = () => {
        let deeper = () => show(reflect.class(name));
        return deeper();
    };
    let literal = () => show(reflect.class("captured"));
    return [nested(), lambda(), literal(), reflect.function("plain")(2)];
}
io.println(outer("captured"));
for (int i in [1]) {
    any loopLocal = Color;
    string ln = "loopLocal";
    try { reflect.class(ln); } catch (Error e) { io.println(e.message); }
}
io.println([rcndonor.callByName("hidden", 1), rcndonor.callByName("pub", 1), rcndonor.kindOf("DC"), rcndonor.kindOf("hidden")]);
`
	want := "plain: func | reflect.class \"plain\" is func, not class\n" +
		"over: func | reflect.class \"over\" is func, not class\n" +
		"decorated: func | reflect.class \"decorated\" is func, not class\n" +
		"Box: reflect.function \"Box\" is class, not function | Box\n" +
		"Color: reflect.function \"Color\" is Color, not function | reflect.class \"Color\" is Color, not class\n" +
		"Shape: reflect.function \"Shape\" is interface, not function | reflect.class \"Shape\" is interface, not class\n" +
		"gv: reflect.function \"gv\" is class, not function | Box\n" +
		"pub: func | reflect.class \"pub\" is func, not class\n" +
		"DC: reflect.function \"DC\" is class, not function | DC\n" +
		"rcndonor: reflect.function \"rcndonor\" is module, not function | reflect.class \"rcndonor\" is module, not class\n" +
		"io: reflect.function \"io\" is module, not function | reflect.class \"io\" is module, not class\n" +
		"nope: null | null\n" +
		"rcndonor.pub: func | reflect.class \"rcndonor.pub\" is func, not class\n" +
		"rcndonor.DC: reflect.function \"rcndonor.DC\" is class, not function | DC\n" +
		"Box.make: reflect lookup \"Box.make\": Box is not a module | reflect lookup \"Box.make\": Box is not a module\n" +
		"plain.x: reflect lookup \"plain.x\": plain is not a module | reflect lookup \"plain.x\": plain is not a module\n" +
		"[3, \"s:x\", 6, true]\n" +
		"[\"Box\", \"reflect.class \\\"this\\\" is Holder, not class\", \"reflect.class \\\"name\\\" is string, not class\"]\n" +
		"[\"Box\", \"Box\", \"Box\", 2000]\n" +
		"reflect.class \"loopLocal\" is Color, not class\n" +
		"[101, 2, \"DC\", \"reflect.class \\\"hidden\\\" is func, not class\"]\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"rcndonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestReflectComputedNamesSurviveChunkRoundTrip(t *testing.T) {
	source := `import io;
import reflect;
func plain(int n): int { return n; }
func over(int n): int { return n; }
func over(string s): string { return s; }
string dp = "plain";
string dov = "over";
io.println([reflect.function(dp)(4), reflect.function(dov)("y")]);
`
	got := computedNamesRoundTrip(t, source)
	if want := "[4, \"y\"]\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func computedNamesRoundTrip(t *testing.T, source string) string {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "roundtrip")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	encoded, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := bytecode.Decode(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(decoded.FunctionNames["over"]) != 2 {
		t.Fatalf("decoded function names %v", decoded.FunctionNames)
	}
	var out bytes.Buffer
	if err := bytecode.NewVM(decoded, &out).Run(); err != nil {
		t.Fatalf("vm error: %v", err)
	}
	return out.String()
}
