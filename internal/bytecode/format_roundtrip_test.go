package bytecode_test

import (
	"bytes"
	"reflect"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

func TestChunkFormatRoundTripsAllClassAndAnalysisMetadata(t *testing.T) {
	source := `import io;
interface Fancy {
    func pick(int a): string { return "int"; }
    func pick(string a): string { return "str"; }
}
class Box<T> {
    func put(T v): string { return "put"; }
}
class IntBox extends Box<int> implements Fancy {}
enum Shape {
    Circle(int), Rect(string, float)
}
io.println([IntBox().pick(1), IntBox().pick("a"), IntBox().put(2), Shape.Circle(3)]);
`
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "roundtrip")
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	chunk.AnalysisDeps = []bytecode.AnalysisDep{{Module: "dep", Dirs: []string{"a", "b"}, Path: "dep.gb", Hash: [32]byte{1, 2, 3}}}
	data, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := bytecode.Decode(data)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if !reflect.DeepEqual(decoded.AnalysisDeps, chunk.AnalysisDeps) {
		t.Fatalf("AnalysisDeps: got %+v, want %+v", decoded.AnalysisDeps, chunk.AnalysisDeps)
	}
	var defaults map[string][]int64
	for _, iface := range decoded.Interfaces {
		if iface.Name == "Fancy" {
			defaults = iface.Defaults
		}
	}
	if len(defaults["pick"]) != 2 {
		t.Fatalf("Fancy defaults: got %v, want two pick overloads", defaults)
	}
	for i, iface := range chunk.Interfaces {
		if !reflect.DeepEqual(decoded.Interfaces[i].Defaults, iface.Defaults) {
			t.Fatalf("interface %s Defaults: got %v, want %v", iface.Name, decoded.Interfaces[i].Defaults, iface.Defaults)
		}
	}
	parentType := ""
	for _, class := range decoded.Classes {
		if class.Name == "IntBox" {
			parentType = class.ParentType
		}
	}
	if parentType != "Box<int>" {
		t.Fatalf("IntBox ParentType: got %q, want Box<int>", parentType)
	}
	var fieldTypes [][]string
	for _, constant := range decoded.Constants {
		if enum, ok := constant.(*runtime.EnumDef); ok && enum.Name == "Shape" {
			for _, v := range enum.Variants {
				fieldTypes = append(fieldTypes, v.FieldTypes)
			}
		}
	}
	if !reflect.DeepEqual(fieldTypes, [][]string{{"int"}, {"string", "float"}}) {
		t.Fatalf("Shape variant FieldTypes: got %v", fieldTypes)
	}

	var out bytes.Buffer
	if err := bytecode.NewVM(decoded, &out).Run(); err != nil {
		t.Fatalf("run decoded chunk: %v", err)
	}
	if out.String() != "[\"int\", \"str\", \"put\", Shape.Circle(3)]\n" {
		t.Fatalf("decoded chunk output: %q", out.String())
	}
}
