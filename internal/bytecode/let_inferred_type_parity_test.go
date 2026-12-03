package bytecode_test

import "testing"

func TestLetInferredTypeAfterUncheckedWriteParity(t *testing.T) {
	src := `import io;
func anyOf(any v): any { return v; }
class A { func m(): string { return "A"; } }
class B { func m(): string { return "B"; } }
class Holder { string v = ""; }
class Base { func who(): string { return "base"; } }
class Sub extends Base { func who(): string { return "sub"; } }
func takesString(string x): string { return x; }
func pick(string s): string { return "pick-string"; }
func pick(int s): string { return "pick-int"; }
func ret(): string {
  let c = "y";
  c = anyOf(5);
  return c;
}
func closureWrite(): void {
  let c = "y";
  let set = func(): void { c = anyOf(9); };
  set();
  try { string s = c; io.println("closure " + s); } catch (any e) { io.println("closure " + e.message); }
}
func loopWrite(): void {
  let c = "y";
  for (int i in 0..1) {
    try { string s = c; io.println("loop " + s); } catch (any e) { io.println("loop " + e.message); }
    c = anyOf(i);
  }
}
func shadowedArg(any v): void {
  let c = "y";
  if (true) {
    let v2 = v;
    c = v2;
  }
  try { string s = c; io.println("shadow " + s); } catch (any e) { io.println("shadow " + e.message); }
}
func stable(): void {
  let n = 0;
  let acc = "";
  let obj = Base();
  for (int i in 0..4) {
    n = n + i;
    n += 1;
    n++;
    acc += "x";
    acc = acc + "y";
    obj = Sub();
  }
  int k = n;
  string s = acc;
  io.println("stable ${k} ${s} ${obj.who()}");
}
let g = "y";
func setG(): void { g = anyOf(3); }
try { io.println(ret()); } catch (any e) { io.println("ret " + e.message); }
closureWrite();
loopWrite();
shadowedArg(4);
stable();
setG();
try { string s = g; io.println("global " + s); } catch (any e) { io.println("global " + e.message); }
let b = "y";
b = anyOf(6);
try { string s = b; io.println("decl " + s); } catch (any e) { io.println("decl " + e.message); }
let o = A();
o = anyOf(B());
io.println(o.m());
let p = "x";
p = anyOf(5);
io.println(pick(p));
try { io.println(takesString(p)); } catch (any e) { io.println("arg " + e.message); }
let h = Holder();
try { h.v = p; io.println("field ok"); } catch (any e) { io.println("field " + e.message); }
let q = "z";
q = anyOf(8);
try { q += "x"; io.println(q); } catch (any e) { io.println("compound " + e.message); }
let r1 = 1;
let r2 = 2;
r1 = anyOf("a");
r2 = anyOf("b");
io.println(r1 + r2);
let d = 1;
d = anyOf("s");
try { d++; io.println(d); } catch (any e) { io.println("inc " + e.message); }
`
	want := `ret ret expects string return, got int
closure type error: cannot assign int to string
loop y
loop type error: cannot assign int to string
shadow type error: cannot assign int to string
stable 20 xyxyxyxyxy sub
global type error: cannot assign int to string
decl type error: cannot assign int to string
B
pick-int
arg takesString expects string for parameter 'x', got int
field cannot assign int to string field Holder.v
compound unsupported operands for +: int and string
ab
inc unsupported operands for +: string and int
`
	ev, vm := parityOutputs(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestLetInferredTypeProofSurvivesTypedWrites(t *testing.T) {
	stable := `let n = 0; let s = "a"; for (int i in 0..3) { n = n + i; n += 2; n++; s += "b"; s = s + "c"; } int k = n; string t = s;`
	if got := typeAssertCount(t, stable); got != 0 {
		t.Errorf("stable lets: %d OpTypeAssert emitted", got)
	}
	unstable := map[string]string{
		"anyWrite":     `func raw(any v): any { return v; } let s = "a"; s = raw(1); string t = s;`,
		"closureWrite": `func raw(any v): any { return v; } func f(): void { let s = "a"; let w = func(): void { s = raw(1); }; w(); string t = s; }`,
		"laterLocal":   `func f(any v): void { let s = "a"; let w = v; s = w; string t = s; }`,
		"destructure":  `func f(list<any> xs): void { let s = "a"; let n = 0; [s, n] = xs; string t = s; }`,
	}
	for name, src := range unstable {
		if got := typeAssertCount(t, src); got == 0 {
			t.Errorf("%s: no OpTypeAssert for a let whose type a write may change", name)
		}
	}
}
