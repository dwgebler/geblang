package bytecode_test

import "testing"

func TestSpecialisedOperatorFallbackParity(t *testing.T) {
	src := `import io;
class V { int x = 0; func V(int x) { this.x = x; } func __add(any o): string { return "V+" + (o as string); } }
func f(): string { return "s"; }
func n(): int { return 1; }
func vv(): string { return "v"; }
func big(): int { return 1; }
func g(): void {
  let f = func(): int { return 1; };
  let n = func(): string { return "t"; };
  let vv = func(): V { return V(1); };
  let big = func(): string { return "b"; };
  try { io.println(f() + "x"); } catch (any e) { io.println(e.message); }
  io.println(f() + f());
  io.println(n() + n());
  try { io.println(n() + 1); } catch (any e) { io.println(e.message); }
  try { io.println(n() - 1); } catch (any e) { io.println(e.message); }
  try { io.println(n() * 2); } catch (any e) { io.println(e.message); }
  try { io.println(n() % 2); } catch (any e) { io.println(e.message); }
  io.println(vv() + "x");
  io.println(vv() + vv());
  io.println(big() + big());
}
g();
`
	want := `unsupported operands for +: int and string
2
tt
unsupported operands for +: string and int
unsupported operands for -: string and int
unsupported operands for *: string and int
unsupported operands for %: string and int
V+x
V+<V>
bb
`
	ev, vm := parityOutputs(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
