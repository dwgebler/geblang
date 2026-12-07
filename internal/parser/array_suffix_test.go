package parser

import (
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
)

// listDepth counts list levels, reading T[] as list<T>, and returns the innermost element.
func listDepth(ref *ast.TypeRef) (int, *ast.TypeRef) {
	depth := 0
	for ref != nil {
		if ref.ListAlias {
			depth++
			elem := *ref
			elem.ListAlias, elem.Nullable = false, false
			ref = &elem
			continue
		}
		if ref.Name == "list" && len(ref.Arguments) == 1 {
			depth++
			ref = ref.Arguments[0]
			continue
		}
		break
	}
	return depth, ref
}

func TestArraySuffixAddsOneListLevelEach(t *testing.T) {
	cases := []struct {
		src      string
		depth    int
		elem     string
		nullable bool
	}{
		{"int[]", 1, "int", false},
		{"int[][]", 2, "int", false},
		{"int[][][]", 3, "int", false},
		{"?int[][]", 2, "int", true},
		{"lib.Part[][]", 2, "lib.Part", false},
		{"Box<int>[][]", 2, "Box<int>", false},
	}
	for _, c := range cases {
		ref, err := ParseTypeRef(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		depth, elem := listDepth(ref)
		if depth != c.depth || elem.String() != c.elem || ref.Nullable != c.nullable {
			t.Fatalf("%s: depth %d elem %q nullable %v, want %d %q %v", c.src, depth, elem.String(), ref.Nullable, c.depth, c.elem, c.nullable)
		}
		if got := ref.String(); got != c.src {
			t.Fatalf("%s renders as %q", c.src, got)
		}
	}
}

func TestArraySuffixInEveryTypePosition(t *testing.T) {
	src := `type Grid = int[][];
class C { Part[][] cells; }
func f(int[][] a, Box<string[][]> b): int[][][] | string { int[][] x = a; return x; }
any y = z as Part[][];
any w = f<int[][]>(y);
`
	p := New(lexer.New(src))
	program := p.ParseProgram()
	if errs := p.Errors(); len(errs) != 0 {
		t.Fatalf("parse errors: %v", errs)
	}
	alias := program.Statements[0].(*ast.TypeAliasStatement).Type
	field := program.Statements[1].(*ast.ClassStatement).Members[0].(*ast.DeclarationStatement).Type
	fn := program.Statements[2].(*ast.FunctionStatement)
	got := []string{alias.String(), field.String(), fn.Parameters[0].Type.String(), fn.Parameters[1].Type.String(), fn.ReturnType.String()}
	want := []string{"int[][]", "Part[][]", "int[][]", "Box<string[][]>", "int[][][] | string"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("type %d: got %q, want %q", i, got[i], want[i])
		}
	}
	if depth, _ := listDepth(fn.Parameters[1].Type.Arguments[0]); depth != 2 {
		t.Fatalf("generic argument depth %d, want 2", depth)
	}
	if rest := program.String(); !strings.Contains(rest, "as Part[][]") || !strings.Contains(rest, "f<int[][]>") {
		t.Fatalf("cast or call type arguments lost a level: %q", rest)
	}
}
