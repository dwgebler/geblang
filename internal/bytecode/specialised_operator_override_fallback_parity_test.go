package bytecode_test

import "testing"

// A subclass override returning any defeats the base method's declared type, so these sums compile to specialised ops and must take their fallbacks.
const overrideFallbackSource = `import io;
class V { int x = 0; func V(int x) { this.x = x; } func __add(any o): string { return "V+" + (o as string); } }
class Base {
  func f(): string { return "s"; }
  func n(): int { return 1; }
  func vv(): string { return "v"; }
}
class Odd extends Base {
  func f(): any { return 1; }
  func n(): any { return "t"; }
  func vv(): any { return V(1); }
}
func g(Base b): void {
  try { io.println(b.f() + "x"); } catch (any e) { io.println(e.message); }
  io.println(b.f() + b.f());
  io.println(b.n() + b.n());
  try { io.println(b.n() + 1); } catch (any e) { io.println(e.message); }
  try { io.println(b.n() - 1); } catch (any e) { io.println(e.message); }
  try { io.println(b.n() * 2); } catch (any e) { io.println(e.message); }
  try { io.println(b.n() % 2); } catch (any e) { io.println(e.message); }
  io.println(b.vv() + "x");
  io.println(b.vv() + b.vv());
}
g(Base());
g(Odd());
`

func TestSpecialisedOperatorOverrideFallbackParity(t *testing.T) {
	if got := specialisedOpCount(t, overrideFallbackSource); got != 10 {
		t.Fatalf("%d specialised instructions, want 10 (nine call-site sums plus V.__add)", got)
	}
	want := `sx
ss
2
2
0
2
1
vx
vv
unsupported operands for +: int and string
2
tt
unsupported operands for +: string and int
unsupported operands for -: string and int
unsupported operands for *: string and int
unsupported operands for %: string and int
V+x
V+<V>
`
	ev, vm := parityOutputs(t, overrideFallbackSource)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
