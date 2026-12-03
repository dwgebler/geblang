package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func specialisedOpCount(t *testing.T, src string) int {
	t.Helper()
	p := parser.New(lexer.New(src))
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(prog, []byte(src), "inference")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	count := 0
	for _, instruction := range chunk.Instructions {
		switch instruction.Op {
		case bytecode.OpAddInt, bytecode.OpSubInt, bytecode.OpMulInt, bytecode.OpModInt,
			bytecode.OpAddString, bytecode.OpAddStringConst,
			bytecode.OpLessInt, bytecode.OpGreaterInt, bytecode.OpLessEqualInt, bytecode.OpGreaterEqualInt, bytecode.OpEqualInt,
			bytecode.OpJumpIfNotLessInt, bytecode.OpJumpIfNotLessEqualInt, bytecode.OpJumpIfNotGreaterInt,
			bytecode.OpJumpIfNotGreaterEqualInt, bytecode.OpJumpIfNotEqualInt, bytecode.OpJumpIfEqualInt:
			count++
		}
	}
	return count
}

func TestCalleeReturnInferenceHonoursShadowing(t *testing.T) {
	const decls = `import io;
func n(): int { return 1; }
func s(): string { return "s"; }
async func an(): int { return 1; }
func gen(): int { yield 1; }
func deco(callable f): callable { return f; }
@deco
func dn(): int { return 1; }
class C {
  func m(): int { return 1; }
  async func am(): int { return 1; }
  @deco
  func dm(): int { return 1; }
}
`
	cases := []struct {
		name string
		body string
		want int
	}{
		{"unshadowedInt", `func g(): void { io.println(n() + n()); }`, 1},
		{"unshadowedString", `func g(): void { io.println(s() + "x"); }`, 1},
		{"unshadowedCompare", `func g(): void { if (n() < n()) { io.println(1); } }`, 1},
		{"unshadowedMethod", `func g(C c): void { io.println(c.m() + c.m()); }`, 1},
		{"typedLocalMethod", `func g(): void { C c = C(); try { io.println(c.m() + 1); } catch (TypeError e) { io.println(e.message); } }`, 1},
		{"local", `func g(): void { let n = func(): string { return "t"; }; io.println(n() + n()); }`, 0},
		{"localString", `func g(): void { let s = func(): int { return 1; }; io.println(s() + "x"); }`, 0},
		{"param", `func g(callable n): void { io.println(n() + n()); }`, 0},
		{"loopVar", `func g(): void { for (n in [func(): string { return "t"; }]) { io.println(n() + n()); } }`, 0},
		{"catchBinding", `func g(): void { try { io.println(1); } catch (any n) { io.println(n() + n()); } }`, 0},
		{"upvalue", `func g(): void { let n = func(): string { return "t"; }; let h = func(): string { return n() + n(); }; io.println(h()); }`, 0},
		{"lambdaParam", `func g(): void { let h = func(callable n): any { return n() - 1; }; io.println(h(func(): int { return 2; })); }`, 0},
		{"topLevelLocalBlock", `if (true) { let n = func(): string { return "t"; }; io.println(n() + n()); }`, 0},
		{"async", `func g(): void { let t = an() + an(); }`, 0},
		{"generator", `func g(): void { let t = gen() + gen(); }`, 0},
		{"decorated", `func g(): void { io.println(dn() + dn()); }`, 0},
		{"asyncMethod", `func g(C c): void { let t = c.am() + c.am(); }`, 0},
		{"decoratedMethod", `func g(C c): void { io.println(c.dm() + c.dm()); }`, 0},
		{"wrongCase", `func g(callable N): void { io.println(N() + N()); }`, 0},
	}
	for _, tc := range cases {
		if got := specialisedOpCount(t, decls+tc.body+"\n"); got != tc.want {
			t.Errorf("%s: %d specialised instructions, want %d", tc.name, got, tc.want)
		}
	}
}

func TestShadowedClassCallIsNotTypedAsInstance(t *testing.T) {
	src := `import io;
class C { func m(): string { return "C.m"; } }
func g(): void {
  let C = func(): any { return 1; };
  let v = C();
  io.println(v.m());
}
`
	p := parser.New(lexer.New(src))
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(prog, []byte(src), "inference")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	for _, instruction := range chunk.Instructions {
		if instruction.Op == bytecode.OpCallResolvedMethod {
			t.Fatalf("v.m() was devirtualised to C.m although the local C shadows the class")
		}
	}
}
