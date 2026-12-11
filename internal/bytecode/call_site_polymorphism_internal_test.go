package bytecode

import (
	"io"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func compileForPolymorphism(t *testing.T, source string) Chunk {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := Compile(program, []byte(source), "poly")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	return chunk
}

func TestCallSitePolymorphism_UndecoratedMethods_StaysOff(t *testing.T) {
	cases := map[string]struct {
		source string
		want   bool
	}{
		"plain class with methods": {`class Box {
    int v = 1;
    func Box(int v) { this.v = v; }
    func get(): int { return this.v; }
    static func make(): Box { return Box(1); }
}`, false},
		"decorated method": {`func mark(any target): any { return target; }
class Box {
    @mark
    func get(): int { return 1; }
}`, true},
		"decorated class": {`func mark(any target): any { return target; }
@mark
class Box {
    func get(): int { return 1; }
}`, true},
		"async function": {`async func load(): int { return 1; }`, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			chunk := compileForPolymorphism(t, tc.source)
			encoded, err := Encode(chunk)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			decoded, err := Decode(encoded)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}

			compiled := NewVM(chunk, io.Discard).requiresCallSitePolymorphism
			cached := NewVM(decoded, io.Discard).requiresCallSitePolymorphism

			if compiled != tc.want || cached != tc.want {
				t.Fatalf("requiresCallSitePolymorphism compiled=%v cached=%v, want %v", compiled, cached, tc.want)
			}
		})
	}
}
