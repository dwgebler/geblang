package bytecode_test

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// Generative parity fuzzing (D2). Emits random *valid, type-directed*
// Geblang programs whose every result (and every caught error class) is
// printed, runs each on both the evaluator and the bytecode VM, and
// fails on any stdout or success/failure divergence. This is the
// semantic-drift guard the surface guards (R-series) cannot provide: it
// would have auto-caught this session's catchability / instanceof /
// errors.is divergences.
//
// Determinism (no-flaky rule): a fixed seed runs the same program set
// every time. Override GEBLANG_FUZZ_SEED / GEBLANG_FUZZ_ITERS to hunt
// for new divergences; a failure prints the seed + program to reproduce.

type fuzzType int

const (
	fzInt fuzzType = iota
	fzDecimal
	fzString
	fzBool
)

var fuzzScalarTypes = []fuzzType{fzInt, fzDecimal, fzString, fzBool}

type fuzzGen struct {
	rng *rand.Rand
}

func (g *fuzzGen) intLit() string {
	return strconv.Itoa(g.rng.Intn(199) - 99)
}

func (g *fuzzGen) decimalLit() string {
	return fmt.Sprintf("%d.%02d", g.rng.Intn(40)-20, g.rng.Intn(100))
}

func (g *fuzzGen) stringLit() string {
	words := []string{"", "a", "Ada", "  pad  ", "Hello", "x9", "MiXeD", "z"}
	return strconv.Quote(words[g.rng.Intn(len(words))])
}

// expr returns a valid expression of type t. depth bounds recursion.
func (g *fuzzGen) expr(t fuzzType, depth int) string {
	if depth <= 0 {
		return g.leaf(t)
	}
	switch t {
	case fzInt:
		switch g.rng.Intn(10) {
		case 0:
			return g.leaf(t)
		case 1:
			return "(" + g.expr(fzInt, depth-1) + " + " + g.expr(fzInt, depth-1) + ")"
		case 2:
			return "(" + g.expr(fzInt, depth-1) + " - " + g.expr(fzInt, depth-1) + ")"
		case 3:
			return "(" + g.expr(fzInt, depth-1) + " * " + g.expr(fzInt, depth-1) + ")"
		case 4:
			return "(" + g.expr(fzInt, depth-1) + ").abs()"
		case 5:
			return "(" + g.expr(fzString, depth-1) + ").length()"
		case 6:
			return "(" + g.expr(fzInt, depth-1) + ").sign()"
		case 7: // decimal -> int cast (truncation)
			return "((" + g.expr(fzDecimal, depth-1) + ") as int)"
		case 8: // literal-literal fold across the int64 boundary
			bounds := []string{"9223372036854775807", "4611686018427387904", "3037000500"}
			ops := []string{" + ", " * ", " - "}
			return "(" + bounds[g.rng.Intn(len(bounds))] + ops[g.rng.Intn(len(ops))] + bounds[g.rng.Intn(len(bounds))] + ")"
		default: // ternary
			return "(" + g.expr(fzBool, depth-1) + " ? " + g.expr(fzInt, depth-1) + " : " + g.expr(fzInt, depth-1) + ")"
		}
	case fzDecimal:
		switch g.rng.Intn(6) {
		case 0:
			return g.leaf(t)
		case 1:
			return "(" + g.expr(fzDecimal, depth-1) + " + " + g.expr(fzDecimal, depth-1) + ")"
		case 2:
			return "(" + g.expr(fzDecimal, depth-1) + " * " + g.expr(fzDecimal, depth-1) + ")"
		case 3:
			return "(" + g.expr(fzDecimal, depth-1) + ").round(" + strconv.Itoa(g.rng.Intn(4)) + ")"
		case 4:
			return "(" + g.expr(fzDecimal, depth-1) + ").abs()"
		default: // int -> decimal cast
			return "((" + g.expr(fzInt, depth-1) + ") as decimal)"
		}
	case fzString:
		switch g.rng.Intn(7) {
		case 0:
			return g.leaf(t)
		case 1:
			return "(" + g.expr(fzString, depth-1) + " + " + g.expr(fzString, depth-1) + ")"
		case 2:
			return "(" + g.expr(fzString, depth-1) + ").upper()"
		case 3:
			return "(" + g.expr(fzString, depth-1) + ").trim()"
		case 4:
			return "(" + g.expr(fzInt, depth-1) + ").toString()"
		case 5: // plain f-string interpolation
			return "(\"${" + g.expr(fzInt, depth-1) + "}\")"
		default: // f-string with fixed-point format spec on a decimal
			return "(\"${(" + g.expr(fzDecimal, depth-1) + "):.2f}\")"
		}
	default: // fzBool
		switch g.rng.Intn(7) {
		case 0:
			return g.leaf(t)
		case 1:
			return "(" + g.expr(fzInt, depth-1) + " < " + g.expr(fzInt, depth-1) + ")"
		case 2:
			return "(" + g.expr(fzInt, depth-1) + " == " + g.expr(fzInt, depth-1) + ")"
		case 3:
			return "(" + g.expr(fzBool, depth-1) + " && " + g.expr(fzBool, depth-1) + ")"
		case 4:
			return "(" + g.expr(fzBool, depth-1) + " || " + g.expr(fzBool, depth-1) + ")"
		case 5:
			return "(!" + g.expr(fzBool, depth-1) + ")"
		default:
			return "(" + g.expr(fzInt, depth-1) + ").isEven()"
		}
	}
}

func (g *fuzzGen) leaf(t fuzzType) string {
	switch t {
	case fzInt:
		return g.intLit()
	case fzDecimal:
		return "(" + g.decimalLit() + ")"
	case fzString:
		return g.stringLit()
	default:
		if g.rng.Intn(2) == 0 {
			return "true"
		}
		return "false"
	}
}

// faultStmt emits a try/catch around a fault-prone operation, printing
// "ok" on success or the caught class AND message on failure - error
// class dispatch and message text are both guarded parity surfaces.
func (g *fuzzGen) faultStmt() string {
	// Operands come from `.toInt()` of a string literal so the bytecode
	// compiler cannot constant-fold (and thus reject at compile time) a
	// literal `x / 0`; the fault must occur at runtime on both backends
	// for the comparison to be valid. The VM's compile-time strictness
	// for constant faults is a known, accepted difference.
	rt := func(n int) string { return "(\"" + strconv.Itoa(n) + "\".toInt())" }
	var body string
	switch g.rng.Intn(7) {
	case 6:
		values := []string{g.intLit(), g.stringLit(), "null", "[1]", "{\"k\": 1}", "int"}
		body = "any nc = " + values[g.rng.Intn(len(values))] + "; let c = nc();"
	case 0:
		body = "let q = " + g.intLit() + " / " + rt(g.rng.Intn(3)) + ";"
	case 1:
		body = "let r = " + g.intLit() + " % " + rt(g.rng.Intn(3)) + ";"
	case 2:
		body = "let xs = [1, 2, 3]; let v = xs[" + rt(g.rng.Intn(6)) + "];"
	case 3:
		receivers := []string{"[1, 2]", "{1, 2}", "{\"k\": 1}", g.stringLit(), g.intLit()}
		body = "let m = (" + receivers[g.rng.Intn(len(receivers))] + ").bogusMethod();"
	case 4:
		lefts := []string{g.stringLit(), "[1]", "true"}
		ops := []string{"-", "*", "%"}
		body = "let o = " + lefts[g.rng.Intn(len(lefts))] + " " + ops[g.rng.Intn(len(ops))] + " " + rt(1+g.rng.Intn(3)) + ";"
	default:
		body = "let n = " + g.stringLit() + ".toInt();"
	}
	return "try { " + body + " io.println(\"ok\"); } catch (Error e) { io.println(e.class); io.println(e.message); }"
}

// classBlock emits a valid random class hierarchy: a base class with a
// typed int field + two methods (one calling this.other() so override
// dispatch is exercised), one or two subclasses overriding a method and
// calling parent.method()/parent(...), plus a generic Box<int>. Method
// bodies print nothing and return ints/bools/strings the caller prints,
// so output is value-only with no type-formatting ambiguity. Dispatch is
// the recurring eval/VM bug source, so this is the high-value path.
func (g *fuzzGen) classBlock() (decls string, calls []string) {
	base := g.intLit()
	bump := g.intLit()
	var d strings.Builder
	d.WriteString("import reflect;\n")
	// Base: field, value(), labeled() that calls this.value() (override-dispatched).
	d.WriteString("class Base {\n")
	d.WriteString("  int n;\n")
	d.WriteString("  string tag;\n")
	d.WriteString("  func Base(int n) { this.n = n; this.tag = \"base\"; }\n")
	d.WriteString("  func value(): int { return (this.n + " + base + "); }\n")
	d.WriteString("  func labeled(): int { return (this.value() * 2); }\n")
	d.WriteString("  func name(): string { return this.tag; }\n")
	d.WriteString("  func scaled(float x): string { return \"base ${x}\"; }\n")
	d.WriteString("}\n")
	// A function compiled before the subclasses that override what it calls.
	d.WriteString("func viaBase(Base b): string { return \"${b.value()} ${b.name()} ${b.scaled(" + g.intLit() + ")}\"; }\n")
	// Sub: overrides value() via parent.value(), overrides name(), adds an int overload of scaled().
	d.WriteString("class Sub extends Base {\n")
	d.WriteString("  func Sub(int n) { parent(n); this.tag = \"sub\"; }\n")
	d.WriteString("  func value(): int { return (parent.value() + " + bump + "); }\n")
	d.WriteString("  func name(): string { return (parent.name() + \"!\"); }\n")
	d.WriteString("  func scaled(int x): string { return \"sub ${x}\"; }\n")
	d.WriteString("}\n")
	// Leaf: two levels deep; overrides value() chaining parent.value().
	d.WriteString("class Leaf extends Sub {\n")
	d.WriteString("  func Leaf(int n) { parent(n); }\n")
	d.WriteString("  func value(): int { return (parent.value() - 3); }\n")
	d.WriteString("}\n")
	// Generic box.
	d.WriteString("class Box<T> {\n")
	d.WriteString("  T item;\n")
	d.WriteString("  func echo = (T x) => x;\n")
	d.WriteString("  bool seeded = 5 instanceof T;\n")
	d.WriteString("  func Box(T v) { this.item = v; }\n")
	d.WriteString("  func get(): T { return this.item; }\n")
	d.WriteString("  func put(T v): void { this.item = v; }\n")
	d.WriteString("  func ident<T>(T x): string { return typeof(x) as string; }\n")
	d.WriteString("}\n")
	// Nullable field and params whose T binds a union or intersection (evaluator dropped the ? until 1.49.0).
	d.WriteString("class NBox<T> {\n")
	d.WriteString("  ?T item = null;\n")
	d.WriteString("  list<?T> seen = [null];\n")
	d.WriteString("  func NBox() {}\n")
	d.WriteString("  func put(?T v): ?T { this.item = v; this.seen.push(v); return this.item; }\n")
	d.WriteString("}\n")
	// Extends-clause binding, parent calls into a bound T, and float literal args (1.37.1).
	d.WriteString("class Wrap<U> extends Box<U> {\n")
	d.WriteString("  func Wrap(U v) { parent(v); }\n")
	d.WriteString("  func again(U v): void { parent.put(v); }\n")
	d.WriteString("}\n")
	d.WriteString("class FloatWrap extends Box<float> {\n")
	d.WriteString("  func FloatWrap() { parent(1); }\n")
	d.WriteString("  func reset(): float { parent.put(2); return this.item; }\n")
	d.WriteString("}\n")
	d.WriteString("class Scale {\n")
	d.WriteString("  float f;\n")
	d.WriteString("  func Scale() { this.f = 0.0f; }\n")
	d.WriteString("  func set(float x, int k = 1): float { this.f = x; return this.f * 2.0f; }\n")
	d.WriteString("}\n")
	// Destructuring into existing variables once leaked VM stack slots that corrupted a later method receiver.
	destr := []string{
		"[a, b] = [" + g.intLit() + ", " + g.intLit() + "];",
		"a, b = " + g.intLit() + ", " + g.intLit() + ";",
		"a, b = b, a;",
		"{a, b} = {\"a\": " + g.intLit() + ", \"b\": " + g.intLit() + "};",
		"for (int i = 0; i < 3; i++) { [a, b] = [b, a + i]; }",
		"let f = func(): void { a, b = b, " + g.intLit() + "; }; f();",
	}[g.rng.Intn(6)]
	d.WriteString("func destrF(int a): int { int b = " + g.intLit() + "; " + destr + " return a * 3 + b; }\n")
	d.WriteString("class Dest {\n")
	d.WriteString("  func pair(int x, int y): string { return \"${x},${y}\"; }\n")
	d.WriteString("  func run(): string { return this.pair(destrF(" + g.intLit() + "), destrF(" + g.intLit() + ")); }\n")
	d.WriteString("}\n")
	ctors := []string{"Base", "Sub", "Leaf"}
	c := ctors[g.rng.Intn(len(ctors))]
	inst := "let inst = " + c + "(" + g.intLit() + ");"
	calls = append(calls,
		inst,
		"io.println(inst.value());",   // override dispatch
		"io.println(inst.labeled());", // base method calling overridden this.value()
		"io.println(inst.name());",
		"io.println(inst.n);", // field read (inherited)
		"io.println(inst instanceof Base);",
		"let bx = Box("+g.intLit()+"); io.println(bx.get());",
		"let same = inst; let ids = [inst.n]; let ids2 = ids; io.println(\"${inst is same} ${inst is "+c+"("+g.intLit()+")} ${ids is ids2} ${ids is [inst.n]} ${inst.value is inst.value}\");",
		// One warm call site seeing several receiver classes in turn.
		"for (poly in [Base(1), Sub(2), Leaf(3), Base(4), inst]) { io.println(\"${poly.value()} ${poly.labeled()} ${poly.name()}\"); }",
		"io.println(viaBase(inst)); io.println(viaBase(Base("+g.intLit()+")));",
		"io.println(Dest().run());",
		"let nb = NBox<int|string>(); nb.put(\"s\"); nb.put(1); io.println(\"${nb.put(null)} ${nb.seen}\"); let ni = NBox<Base&Base>(); io.println(ni.put(null));",
		// reflect.classes() order once differed (evaluator sorted by name).
		`list<string> rcn = []; for (rc in reflect.classes()) { string rn = reflect.className(rc) as string; if (["Base", "Sub", "Leaf", "Box", "Wrap", "FloatWrap", "Scale", "Dest"].contains(rn)) { rcn.push(rn); } } io.println("${rcn}");`,
	)
	// Explicit type-arg enforcement + binding-aware instanceof (1.20.0):
	// matching constructions succeed, mismatching constructor and method
	// args throw - class AND message must agree across backends.
	wrap := func(body string) string {
		return "try { " + body + " io.println(\"ok\"); } catch (Error e) { io.println(e.class); io.println(e.message); }"
	}
	if g.rng.Intn(2) == 0 {
		calls = append(calls,
			"let gb = Box<int>("+g.intLit()+"); io.println(gb.get()); io.println(gb instanceof Box<int>); io.println(gb instanceof Box<string>);",
			wrap("let gbad = Box<string>("+g.intLit()+");"),
			wrap("let gm = Box<int>("+g.intLit()+"); gm.put("+g.stringLit()+");"),
			"let gs = Box<string>("+g.stringLit()+"); io.println(\"${gs.seeded} ${Box<int>("+g.intLit()+").seeded}\");",
			wrap("let ge = Box<int>("+g.intLit()+"); let echo = ge.echo; io.println(echo("+g.intLit()+")); echo("+g.stringLit()+");"),
		)
	}
	if g.rng.Intn(2) == 0 {
		calls = append(calls,
			"let wr = Wrap<int>("+g.intLit()+"); wr.again("+g.intLit()+"); io.println(wr.get());",
			wrap("let wb = Wrap<int>("+g.intLit()+"); wb.put("+g.stringLit()+");"),
			wrap("any wrong = "+g.stringLit()+"; let bad = "+c+"(wrong);"),
			"io.println(Box<string>("+g.stringLit()+").ident("+g.intLit()+"));",
			"io.println(Scale().set(k: 2, x: "+g.intLit()+")); io.println(FloatWrap().reset());",
		)
	}
	return d.String(), calls
}

// signatureBlock emits a function (and method/static/constructor
// carriers of the same signature) mixing required, defaulted, and
// variadic parameters, plus calls in every binding shape: positional
// subsets, named args for defaulted params, and list spread. Argument
// binding across dispatch contexts is a proven divergence source
// (the default+variadic cluster fixed in 1.17.0).
func (g *fuzzGen) signatureBlock() (decls string, calls []string) {
	// Computed defaults run in the callee and may read earlier parameters, globals and calls.
	defB := []string{
		strconv.Itoa(g.rng.Intn(99)),
		"a + " + strconv.Itoa(g.rng.Intn(9)),
		"sigBase * a - " + strconv.Itoa(g.rng.Intn(9)),
		"sigTick() + a",
	}[g.rng.Intn(4)]
	hasVariadic := g.rng.Intn(2) == 0
	sig := "int a, int b = " + defB
	body := "\"${a}|${b}\""
	if hasVariadic {
		sig += ", int ...rest"
		body = "\"${a}|${b}|${rest}\""
	}
	var d strings.Builder
	d.WriteString("int sigBase = " + strconv.Itoa(1+g.rng.Intn(5)) + ";\nint sigTicks = 0;\nfunc sigTick(): int { sigTicks = sigTicks + 1; return sigTicks; }\n")
	d.WriteString("func sigf(" + sig + "): string { return " + body + "; }\n")
	d.WriteString("class Sig {\n")
	d.WriteString("  string s;\n")
	d.WriteString("  int seeded = sigBase + sigTick();\n")
	d.WriteString("  func Sig(" + sig + ") { this.s = " + body + "; }\n")
	d.WriteString("  func m(" + sig + "): string { return " + body + "; }\n")
	d.WriteString("  static func sm(" + sig + "): string { return " + body + "; }\n")
	d.WriteString("}\n")
	d.WriteString("let sigl = func(" + sig + "): string { return " + body + "; };\n")

	argShapes := []string{
		"(" + g.intLit() + ")",
		"(" + g.intLit() + ", " + g.intLit() + ")",
		"(" + g.intLit() + ", b: " + g.intLit() + ")",
		"(a: " + g.intLit() + ", b: " + g.intLit() + ")",
		"(b: " + g.intLit() + ", a: " + g.intLit() + ")",
		"(...{\"a\": " + g.intLit() + ", \"b\": " + g.intLit() + "})",
		"(...{\"a\": " + g.intLit() + "})",
	}
	if hasVariadic {
		argShapes = append(argShapes,
			"("+g.intLit()+", "+g.intLit()+", "+g.intLit()+", "+g.intLit()+")",
			"(...["+g.intLit()+", "+g.intLit()+", "+g.intLit()+"])",
		)
	} else {
		argShapes = append(argShapes, "(...["+g.intLit()+", "+g.intLit()+"])")
	}
	shape := func() string { return argShapes[g.rng.Intn(len(argShapes))] }
	calls = append(calls,
		"io.println(sigf"+shape()+");",
		"io.println(Sig"+shape()+".s);",
		"io.println(Sig(0).seeded);",
		"io.println(Sig(0).m"+shape()+");",
		"io.println(Sig.sm"+shape()+");",
		"io.println(sigl"+shape()+");",
	)
	return d.String(), calls
}

// generatorBlock emits a generator that yields a few values and then
// either finishes or throws a typed error, consumed by a for-in inside
// try/catch that prints every value and any caught class+message.
// Generator fault routing is a proven divergence source (class loss
// fixed in 1.17.0).
func (g *fuzzGen) generatorBlock() (decls string, calls []string) {
	yields := 1 + g.rng.Intn(3)
	var d strings.Builder
	d.WriteString("class GenErr extends ValueError { func GenErr(string m) { parent(m); } }\n")
	d.WriteString("func gen(): generator<int> {\n")
	if g.rng.Intn(2) == 0 {
		for i := 0; i < yields; i++ {
			d.WriteString("  yield " + g.intLit() + ";\n")
		}
	} else {
		// Loop-driven yields: resumption interleaves with loop state.
		d.WriteString("  for (i in 0..<" + strconv.Itoa(yields+1) + ") {\n")
		if g.rng.Intn(2) == 0 {
			d.WriteString("    if (i == " + strconv.Itoa(g.rng.Intn(yields+1)) + ") { return; }\n")
		}
		d.WriteString("    yield (i * " + strconv.Itoa(1+g.rng.Intn(9)) + ");\n")
		d.WriteString("  }\n")
	}
	switch g.rng.Intn(4) {
	case 0:
		// clean finish
	case 1:
		d.WriteString("  throw ValueError(" + g.stringLit() + ");\n")
	case 2:
		// A runtime fault, not a throw, once reached the consumer as the whole rendered report on the VM.
		d.WriteString("  int zero = 0;\n  yield 1 // zero;\n")
	default:
		d.WriteString("  throw GenErr(" + g.stringLit() + ");\n")
	}
	d.WriteString("}\n")
	// A generator consuming another once ran the inner one inline on the VM.
	d.WriteString("func relay(): generator<int> { for (n in gen()) { yield n + " + strconv.Itoa(1+g.rng.Intn(9)) + "; } }\n")
	// Comprehensions over a user iterable once failed on the evaluator.
	d.WriteString("class Bag { func Bag() {} func __iter(): any { return [" + g.intLit() + ", " + g.intLit() + "]; } }\n")
	calls = append(calls, `io.println([b * 2 for b in Bag()]);`)
	source := "gen()"
	switch g.rng.Intn(3) {
	case 0:
		source = "relay()"
	case 1:
		source = "(n * " + strconv.Itoa(1+g.rng.Intn(5)) + " for n in gen() if n % " + strconv.Itoa(1+g.rng.Intn(3)) + " == 0)"
	}
	calls = append(calls,
		`try { for (n in `+source+`) { io.println(n); } io.println("done"); } catch (Error e) { io.println(e.class); io.println(e.message); }`,
	)
	return d.String(), calls
}

// loopBlock emits instruction-dense control flow: a for loop with
// break/continue and compound assignment, a while-driven string
// accumulator, and container index mutation. Broad straight-line
// instruction coverage guards representation changes (e.g. operand
// packing) where sparse expression trees would not.
func (g *fuzzGen) loopBlock() (decls string, calls []string) {
	limit := strconv.Itoa(2 + g.rng.Intn(9))
	step := strconv.Itoa(1 + g.rng.Intn(4))
	var d strings.Builder
	d.WriteString("func acc(int n): int {\n")
	d.WriteString("  int total = 0;\n")
	d.WriteString("  for (i in 0..<n) {\n")
	d.WriteString("    if (i % 3 == 1) { continue; }\n")
	d.WriteString("    if (i > " + limit + ") { break; }\n")
	d.WriteString("    total += (i * " + step + ");\n")
	d.WriteString("  }\n")
	d.WriteString("  return total;\n")
	d.WriteString("}\n")
	d.WriteString("func wloop(int n): string {\n")
	d.WriteString("  string out = \"\";\n")
	d.WriteString("  int i = n;\n")
	d.WriteString("  while (i > 0) {\n")
	d.WriteString("    out += (i as string);\n")
	d.WriteString("    i -= 1;\n")
	d.WriteString("  }\n")
	d.WriteString("  return out;\n")
	d.WriteString("}\n")
	calls = append(calls,
		"io.println(acc("+strconv.Itoa(g.rng.Intn(14))+"));",
		"io.println(wloop("+strconv.Itoa(1+g.rng.Intn(5))+"));",
		"let lxs = [3, 1, 2]; lxs[1] = lxs[1] + "+g.intLit()+"; io.println(\"${lxs.sorted()}\");",
		"let ldd = {\"k\": "+g.intLit()+"}; ldd[\"k\"] = (ldd[\"k\"] as int) * 2; io.println(ldd[\"k\"]);",
	)
	return d.String(), calls
}

// collectionsBlock exercises list and dict higher-order and query methods whose
// results print identically on both backends. List HOF dispatch and dict
// ordering/keying are recurring divergence sources (the collections sweep and
// dict-spread fixes landed this way).
func (g *fuzzGen) collectionsBlock() (decls string, calls []string) {
	a, b, c := g.intLit(), g.intLit(), g.intLit()
	calls = append(calls,
		"let xs = ["+a+", "+b+", "+c+"];",
		"io.println(\"${xs.sorted()}\");",
		"io.println(\"${xs.reversed()}\");",
		"io.println(\"${xs.map(func(int n): int { return n + 1; })}\");",
		"io.println(\"${xs.filter(func(int n): bool { return n >= 0; })}\");",
		"io.println(xs.reduce(func(int acc, int n): int { return acc + n; }, 0));",
		"io.println(xs.length());",
		"io.println(xs.contains("+b+"));",
		"io.println(xs.get(0));",
		"let dd = {\"x\": "+a+", \"y\": "+b+"};",
		"io.println(\"${dd.keys().sorted()}\");",
		"io.println(dd.get(\"x\"));",
		"io.println(dd.length());",
		"io.println(dd.contains(\"x\"));",
		"io.println(\"${dd}\");",
		"dict<string, int> tsd = {...dd, \"z\": "+c+"};",
		"list<dict<string, int>> tsl = [{...tsd}, {...dd}];",
		"io.println(\"${tsd} ${tsl}\");",
		"io.println(xs.reduce(initial: "+c+", combine: (int acc, int n) => acc - n));",
		"any nxs = xs;",
		"io.println(\"${nxs.sortBy(descending: true, key: (int n) => n % 3)}\");",
		"io.println(\"${\"\"+"+a+"}\".padStart(pad: \"*\", width: 6));",
		"io.println((1.0f * "+b+").isCloseTo("+b+".0f, absTol: 0.5));",
		"func nDefer() { defer xs.insert(value: "+a+", index: 0); }",
		"nDefer();",
		"io.println(\"${xs}\");",
	)
	return "", calls
}

// arrowBlock exercises arrow functions: parameters inferred from list callbacks (one element, comparator pair, accumulator, nested) and written explicitly, expression and block bodies, captures and async arrows.
func (g *fuzzGen) arrowBlock() (decls string, calls []string) {
	a, b, c, k := g.intLit(), g.intLit(), g.intLit(), g.intLit()
	forms := []string{
		"io.println(\"${axs.map((x) => x * " + k + ")}\");",
		"io.println(\"${axs.filter((x) => x > " + k + ")}\");",
		"io.println(\"${axs.sorted((p, q) => q - p)}\");",
		"io.println(axs.reduce((acc, x) => acc + x, " + k + "));",
		"io.println(\"${axs.scan(" + k + ", (acc, x) => acc - x)}\");",
		"io.println(\"${axs.map((x) => axs.filter((y) => y < x).length())}\");",
		"io.println(\"${axs.sortBy((x) => x % 3)}\");",
		"io.println(aDouble(" + k + "));",
		"io.println(aBlock(" + k + ", " + a + "));",
		"io.println(aCurry(" + a + ")(" + b + "));",
		"io.println(await aLater(" + k + "));",
		"io.println(\"${axs.map((x) => x + aBase)}\");",
		"let aSay = (int n) => io.println(n); aSay(" + a + "); aSay(" + b + "); io.println(aSay(" + k + "));",
		"let aPut = (string s) => io.print(s); for (x in axs) { aPut(\"${x};\"); } io.println(aPut(\"\\n\"));",
		"func(int n): int aSlot = (n) => n - " + k + "; io.println(aSlot(" + a + ")); aSlot = (n) => n * 2; io.println(aSlot(" + b + "));",
		"list<func(int n): int> aFs = [(n) => n + " + k + "]; aFs.push((n) => n * " + a + "); aFs[0] = (n) => n - " + b + "; io.println(\"${aFs.map((f) => f(" + c + "))}\");",
		"dict<string, func(int n): string> aD = {}; aD[\"x\"] = (n) => \"${n}\"; aD.set(\"y\", (n) => \"<${n}>\"); io.println(aD[\"y\"](" + k + ") + aD[\"x\"](" + a + "));",
		"func(int n): int aStrict = (n) => n; try { any bad = \"s\"; aStrict(bad); } catch (TypeError e) { io.println(e.message); }",
		"list<dict<string, any>> aRows = [{\"v\": " + a + "}, {\"v\": \"s\"}]; io.println(\"${aRows.map((r) => r[\"v\"])}\");",
		"list<?int | string> aMix = [" + b + ", null, \"t\"]; io.println(\"${aMix.map((m) => m ?? " + k + ")}\");",
	}
	g.rng.Shuffle(len(forms), func(i, j int) { forms[i], forms[j] = forms[j], forms[i] })
	calls = append([]string{
		"let axs = [" + a + ", " + b + ", " + c + "];",
		"let aBase = " + k + ";",
		"let aDouble = (int n) => n * 2;",
		"let aBlock = (int p, int q) => {\n    let s = p + q;\n    return s > 0 ? s : -s;\n};",
		"let aCurry = (int p) => (int q) => p - q;",
		"let aLater = async (int n) => n + 1;",
	}, forms[:3+g.rng.Intn(len(forms)-2)]...)
	return "", calls
}

// predicateBlock calls each list predicate method with a bool or a non-bool callback; a non-bool result must be the same TypeError on both backends.
func (g *fuzzGen) predicateBlock() (decls string, calls []string) {
	a, b, c, k := g.intLit(), g.intLit(), g.intLit(), g.intLit()
	methods := []string{"filter", "find", "findLast", "any", "all", "count", "partition", "takeWhile", "dropWhile", "indexBy", "search"}
	g.rng.Shuffle(len(methods), func(i, j int) { methods[i], methods[j] = methods[j], methods[i] })
	calls = []string{
		"let pxs = [" + a + ", " + b + ", " + c + "];",
		"let pStrict = (int n) => n > " + k + ";",
		"let pLoose = func(int n): any { return n > " + k + " ? n : null; };",
	}
	for _, m := range methods[:3+g.rng.Intn(len(methods)-2)] {
		pred := "pStrict"
		if g.rng.Intn(2) == 0 {
			pred = "pLoose"
		}
		calls = append(calls, "try {\n    io.println(\"${pxs."+m+"("+pred+")}\");\n} catch (TypeError e) {\n    io.println(e.message);\n}")
	}
	return "", calls
}

// matchBlock exercises match expressions: literal, constant-name and closure-captured case names,
// and list-destructuring patterns with guards (a proven divergence source -
// guard ordering and binding must agree across backends).
func (g *fuzzGen) matchBlock() (decls string, calls []string) {
	var d strings.Builder
	d.WriteString("func classify(int n): string {\n")
	d.WriteString("  return match (n) {\n")
	d.WriteString("    case 0 => \"zero\";\n")
	d.WriteString("    case " + strconv.Itoa(1+g.rng.Intn(5)) + " => \"hit\";\n")
	d.WriteString("    default => (n < 0) ? \"neg\" : \"many\";\n")
	d.WriteString("  };\n")
	d.WriteString("}\n")
	target := g.intLit()
	d.WriteString("const int MB_TARGET = " + target + ";\n")
	d.WriteString("const int MB_OTHER = " + strconv.Itoa(1+g.rng.Intn(5)) + ";\n")
	d.WriteString("func named(int n): string {\n")
	d.WriteString("  return match (n) {\n")
	d.WriteString("    case MB_TARGET => \"target\";\n")
	d.WriteString("    case 0 | MB_OTHER => \"other\";\n")
	d.WriteString("    default => \"none\";\n")
	d.WriteString("  };\n")
	d.WriteString("}\n")
	d.WriteString("func capturedCase(int want, int n): string {\n")
	d.WriteString("  any f = func(int v): string { return match (v) { case want | MB_OTHER => \"hit\"; default => \"miss\"; }; };\n")
	d.WriteString("  return f(n);\n")
	d.WriteString("}\n")
	d.WriteString("func pairLabel(list<int> p): string {\n")
	d.WriteString("  return match (p) {\n")
	d.WriteString("    case [int x, int y] if (x > y) => \"first\";\n")
	d.WriteString("    case [int x, int y] if (x == y) => \"tie\";\n")
	d.WriteString("    case [int x, int y] => \"second\";\n")
	d.WriteString("    default => \"other\";\n")
	d.WriteString("  };\n")
	d.WriteString("}\n")
	calls = append(calls,
		"io.println(classify("+g.intLit()+"));",
		"io.println(classify(0));",
		"io.println(pairLabel(["+g.intLit()+", "+g.intLit()+"]));",
		"io.println(pairLabel([5, 5]));",
		"io.println(named("+target+"));",
		"io.println(named("+g.intLit()+"));",
		"io.println(capturedCase("+target+", "+target+"));",
		"io.println(capturedCase("+target+", "+g.intLit()+"));",
	)
	return d.String(), calls
}

// closureCaptureBlock: a closure whose ONLY reference to an outer local is via interpolation, comprehension, pipe, or partial application (upvalue-capture scan gap).
func (g *fuzzGen) closureCaptureBlock() (decls string, calls []string) {
	base := g.intLit()
	add := g.intLit()
	var d strings.Builder
	d.WriteString("func capDbl(int x): int { return x * 2; }\n")
	d.WriteString("func capAdd(int x, int y): int { return x + y; }\n")
	div := strconv.Itoa(2 + g.rng.Intn(4))
	d.WriteString("func capFused(int start, int bump): string {\n")
	d.WriteString("    int x = start;\n    string s = \"s\";\n    s += \"a\";\n")
	d.WriteString("    let read = func(): string { return \"${x}:${s}\"; };\n")
	d.WriteString("    if (x % " + div + " == 0) { s += \"z\"; }\n")
	d.WriteString("    if (x % -" + div + " != 0) { s += \"n\"; }\n")
	d.WriteString("    x += 3;\n    x++;\n    s += \"b\";\n")
	d.WriteString("    int big = 9223372036854775807;\n    big = big + bump;\n")
	d.WriteString("    if (big % " + div + " == 0) { s += \"B\"; }\n")
	lit := strconv.Itoa(g.rng.Intn(9))
	d.WriteString("    if (x > " + lit + ") { s += \"g\"; }\n")
	d.WriteString("    if (x <= " + lit + ") { s += \"l\"; }\n")
	d.WriteString("    if (big != " + lit + ") { s += \"${big - " + lit + "}\"; }\n")
	d.WriteString("    return \"${read()}:${x - " + lit + "}:${start + " + lit + "}\";\n}\n")
	calls = append(calls,
		"let capBase = "+base+";",
		"let capInterp = func(): string { return \"v=${capBase}\"; };",
		"io.println((capInterp as callable)());",
		"let capList = func(): list<int> { return [capBase + i for i in [0, 1, 2]]; };",
		"io.println(\"${(capList as callable)()}\");",
		"let capDict = func(): dict<int, int> { return {i: capBase + i for i in [0, 1, 2]}; };",
		"io.println(\"${(capDict as callable)()}\");",
		"let capPipe = func(): int { return capBase |> capDbl; };",
		"io.println((capPipe as callable)());",
		"let capPartial = func(): callable { return capAdd(capBase, _); };",
		"io.println(((capPartial as callable)() as callable)("+add+"));",
		"io.println(capFused("+g.intLit()+", "+strconv.Itoa(1+g.rng.Intn(9))+"));",
		"let capItems = [() => capBase + i for i in [0, 1, 2]];",
		"io.println(\"${capItems.map((callable f) => f())}\");",
		"let capPairs = [() => p * 10 + q for p in [1, 2] for q in [3, "+strconv.Itoa(g.rng.Intn(9))+"]];",
		"io.println(\"${capPairs.map((callable f) => f())}\");",
	)
	return d.String(), calls
}

// spreadArgBlock: a spread mixed with non-spread args in non-trailing position and named-before-spread order (per-argument binding was silently mis-bound).
func (g *fuzzGen) spreadArgBlock() (decls string, calls []string) {
	a, b, c := g.intLit(), g.intLit(), g.intLit()
	x, y := g.intLit(), g.intLit()
	var d strings.Builder
	d.WriteString("func spread3(int a, int b, int c): string { return \"${a}|${b}|${c}\"; }\n")
	d.WriteString("func spreadVar(int a, int ...rest): string { return \"${a}:${rest}\"; }\n")
	d.WriteString("func spreadOv(int a): string { return \"ov1 ${a}\"; }\n")
	d.WriteString("func spreadOv(int a, int b, int c = 0): string { return \"ov2 ${a} ${b} ${c}\"; }\n")
	d.WriteString("class SpreadOvBox { func SpreadOvBox(int a) { io.println(\"box1 ${a}\"); } func SpreadOvBox(int a, int b) { io.println(\"box2 ${a} ${b}\"); } }\n")
	d.WriteString("func spreadOvDefer(): void { defer spreadOv(...{\"b\": " + y + ", \"a\": " + x + ", \"skip\": 0}); defer SpreadOvBox(...{\"a\": " + a + "}); }\n")
	calls = append(calls,
		"io.println(spreadOv(...["+a+"]));",
		"io.println(spreadOv(...["+a+", "+b+"]));",
		"io.println(spreadOv(...{\"a\": "+x+", \"b\": "+y+", \"skip\": 1}));",
		"string spreadTyped = spreadOv(...["+c+", "+x+", "+y+"]); io.println(spreadTyped);",
		"SpreadOvBox(...["+b+", "+c+"]);",
		"spreadOvDefer();",
		"io.println(spread3(...["+a+"], "+b+", "+c+"));",
		"io.println(spread3("+a+", ...["+b+"], "+c+"));",
		"io.println(spread3(c: "+c+", ...["+a+", "+b+"]));",
		"io.println(spreadVar("+a+", ...["+b+", "+c+"], "+x+"));",
		"io.println(spreadVar(...["+a+", "+b+", "+y+"]));",
	)
	return d.String(), calls
}

// decoratedBlock: a callable decorator over func/method/static, each called succeeding and throwing (both CAUGHT). The uncaught decorated forms live in uncaughtProgram (9.37).
func (g *fuzzGen) decoratedBlock() (decls string, calls []string) {
	ok := strconv.Itoa(g.rng.Intn(50))
	bad := "-" + strconv.Itoa(1+g.rng.Intn(50))
	var d strings.Builder
	d.WriteString("func decoWrap(any next): any { return func(any arg): any { return next(arg); }; }\n")
	d.WriteString("@decoWrap\nfunc decoFn(int x): int { if (x < 0) { throw ValueError(\"fn ${x}\"); } return x + 1; }\n")
	d.WriteString("class DecoSvc {\n")
	d.WriteString("  @decoWrap\n  func handle(int x): int { if (x < 0) { throw ValueError(\"m ${x}\"); } return x + 2; }\n")
	d.WriteString("  @decoWrap\n  static func shandle(int x): int { if (x < 0) { throw ValueError(\"s ${x}\"); } return x + 3; }\n")
	d.WriteString("}\n")
	d.WriteString("func dtry(callable f): void { try { io.println((f as callable)()); io.println(\"ok\"); } catch (Error e) { io.println(e.class); io.println(e.message); } }\n")
	// Static self-reference, a decorated destructor and an unbound reflected method each once diverged.
	d.WriteString("import reflect;\nfunc decoKeep(any f): any { return f; }\n")
	d.WriteString("class DecoStat {\n  static int a = decoFn(" + ok + ");\n  static any early = DecoStat.late;\n  static int b = DecoStat.a + DecoStat.lit;\n")
	d.WriteString("  @decoKeep\n  func ~DecoStat() { io.println(\"dtor\"); }\n  static int late = decoFn(" + ok + ");\n  static int lit = " + g.intLit() + ";\n")
	d.WriteString("  func get(int x): int { if (x < 0) { throw ValueError(\"g ${x}\"); } return x + DecoStat.b; }\n}\n")
	// A decorated async callable is one Task whose wrapper sees next(x) as a plain value; the evaluator once returned the wrapper's value and the VM's nested form a Task.
	d.WriteString("func decoPlus(any next): any { return func(int x): any { return next(x) + 1; }; }\n")
	d.WriteString("func decoConst(any next): any { return func(int x): any { return 9; }; }\n")
	d.WriteString("@decoPlus\nasync func decoAfn(int x): int { if (x < 0) { throw ValueError(\"afn ${x}\"); } return x * 2; }\n")
	d.WriteString("class DecoAsync {\n  int base = 4;\n")
	d.WriteString("  @decoPlus\n  async func ah(int x): int { if (x < 0) { throw ValueError(\"ah ${x}\"); } return x + this.base; }\n")
	d.WriteString("  @decoPlus\n  static async func ash(int x): int { return x * 3; }\n")
	d.WriteString("  @decoConst\n  async func ac(int x): int { return x; }\n}\n")
	d.WriteString("func decoNested(int x): any {\n  @decoPlus\n  async func n(int y): int { return y + 5; }\n  return n(x);\n}\n")
	d.WriteString("enum DecoLevel { Lo, Hi;\n  @decoWrap\n  func lift(int x): int { if (x < 0) { throw ValueError(\"e ${x}\"); } return x + this.step(); }\n")
	d.WriteString("  @decoPlus\n  async func alift(int x): int { if (x < 0) { throw ValueError(\"ae ${x}\"); } return x * this.step(); }\n")
	d.WriteString("  func step(): int { return this.variant == \"Lo\" ? 1 : 2; }\n}\n")
	calls = append(calls,
		"io.println(typeof(decoAfn("+ok+"))); io.println(typeof(DecoAsync().ac("+ok+"))); io.println(typeof(decoNested("+ok+")));",
		"dtry(func(): any { return await decoAfn("+ok+"); });",
		"dtry(func(): any { return await decoAfn("+bad+"); });",
		"dtry(func(): any { return await DecoAsync().ah("+ok+"); });",
		"dtry(func(): any { return await DecoAsync().ah("+bad+"); });",
		"dtry(func(): any { return await DecoAsync.ash("+ok+"); });",
		"dtry(func(): any { return await DecoAsync().ac("+ok+"); });",
		"dtry(func(): any { return await decoNested("+ok+"); });",
		"dtry(func(): any { return DecoLevel.Hi.lift("+ok+"); });",
		"dtry(func(): any { return DecoLevel.Lo.lift("+bad+"); });",
		"dtry(func(): any { let f = DecoLevel.Lo.lift; return f("+ok+"); });",
		"dtry(func(): any { return await DecoLevel.Hi.alift("+ok+"); });",
		"dtry(func(): any { return await DecoLevel.Hi.alift("+bad+"); });",
	)
	calls = append(calls,
		"io.println(DecoStat.b); io.println(DecoStat.early);",
		"dtry(func(): any { return reflect.method(DecoStat, \"get\")(DecoStat(), "+ok+"); });",
		"dtry(func(): any { return reflect.method(DecoStat, \"get\")(DecoStat(), "+bad+"); });",
		"dtry(func(): any { return reflect.method(DecoStat, \"get\")("+ok+"); });",
		"dtry(func(): any { return decoFn("+ok+"); });",
		"dtry(func(): any { return decoFn("+bad+"); });",
		"dtry(func(): any { return DecoSvc().handle("+ok+"); });",
		"dtry(func(): any { return DecoSvc().handle("+bad+"); });",
		"dtry(func(): any { return DecoSvc.shandle("+ok+"); });",
		"dtry(func(): any { return DecoSvc.shandle("+bad+"); });",
	)
	return d.String(), calls
}

// methodValueBlock: a static method value and a bound instance method value used as first-class callables (called directly, passed to sortBy), including DECORATED method/static values whose wrapper must run with the receiver forwarded (9.39).
func (g *fuzzGen) methodValueBlock() (decls string, calls []string) {
	base := g.intLit()
	m1, m2 := g.intLit(), g.intLit()
	pos := strconv.Itoa(g.rng.Intn(50))
	bad := "-" + strconv.Itoa(1+g.rng.Intn(50))
	var d strings.Builder
	d.WriteString("func mvWrap(any next): any { return func(int x): int { return (next(x) * 2); }; }\n")
	d.WriteString("class MvCalc {\n")
	d.WriteString("  int base;\n")
	d.WriteString("  func MvCalc(int b) { this.base = b; }\n")
	d.WriteString("  func addTo(int x): int { return (this.base + x); }\n")
	d.WriteString("  static func mul(int a, int b): int { return (a * b); }\n")
	d.WriteString("  @mvWrap\n  func decAdd(int x): int { if (x < 0) { throw ValueError(\"dv ${x}\"); } return (this.base + x); }\n")
	d.WriteString("  @mvWrap\n  static func decMul(int x): int { return (x * 3); }\n")
	d.WriteString("}\n")
	calls = append(calls,
		"let mvS = MvCalc.mul;",
		"io.println((mvS as callable)("+m1+", "+m2+"));",
		"let mvi = MvCalc("+base+");",
		"let mvB = mvi.addTo;",
		"io.println((mvB as callable)("+m1+"));",
		"io.println(\"${[3, 1, 2].sortBy(mvi.addTo)}\");",
		"let mvDb = mvi.decAdd;",
		"io.println((mvDb as callable)("+pos+"));",
		"let mvDs = MvCalc.decMul;",
		"io.println((mvDs as callable)("+pos+"));",
		"io.println(\"${[3, 1, 2].sortBy(mvi.decAdd)}\");",
		"try { io.println((mvDb as callable)("+bad+")); } catch (ValueError e) { io.println(e.message); }",
	)
	return d.String(), calls
}

// deferFormsBlock: defer with a module-qualified callee, a nested-selector callee, an argument spread, and a loop-registered defer (all LIFO).
func (g *fuzzGen) deferFormsBlock() (decls string, calls []string) {
	a, b := g.intLit(), g.intLit()
	var d strings.Builder
	d.WriteString("class DfInner { func ping(): void { io.println(\"ping\"); } }\n")
	d.WriteString("class DfOuter { DfInner inner; func DfOuter() { this.inner = DfInner(); } }\n")
	d.WriteString("func dfShow(int a, int b): void { io.println(\"${a}|${b}\"); }\n")
	d.WriteString("class DfShow { func show(int a, int b = 0): void { io.println(\"m${a}|${b}\"); } }\n")
	d.WriteString("class DfSub extends DfShow {}\n")
	d.WriteString("func dfRun(): void {\n")
	d.WriteString("  let o = DfOuter();\n")
	d.WriteString("  let xs = [" + a + ", " + b + "];\n")
	d.WriteString("  let kw = {\"b\": " + b + ", \"a\": " + a + ", \"skip\": 1};\n")
	d.WriteString("  let dfc = func(int a, int b = 1): void { io.println(\"c${a}|${b}\"); };\n")
	d.WriteString("  defer o.inner.ping();\n")
	d.WriteString("  defer dfShow(...xs);\n")
	d.WriteString("  defer dfShow(...kw);\n")
	d.WriteString("  defer DfSub().show(...kw);\n")
	d.WriteString("  defer dfc(...kw);\n")
	d.WriteString("  defer DfSub().show(b: " + a + ", a: " + b + ");\n")
	d.WriteString("  kw[\"a\"] = " + b + ";\n")
	d.WriteString("  defer io.println(\"modq\");\n")
	d.WriteString("  for (i in 0..<2) { defer io.println(\"loop${i}\"); }\n")
	d.WriteString("  io.println(\"body\");\n")
	d.WriteString("}\n")
	d.WriteString("func dfValue(): int {\n  let m = io.memory();\n  defer io.close(m);\n  defer io.exists(\"/no/such/path\");\n  return " + b + ";\n}\n")
	calls = append(calls, "dfRun();", "io.println("+a+" + dfValue());")
	return d.String(), calls
}

// unionForwardBlock: a union-typed parameter forwarded to same-union, wider and narrower parameters (the VM rejected same-union forwarding at compile time).
func (g *fuzzGen) unionForwardBlock() (decls string, calls []string) {
	var d strings.Builder
	d.WriteString("class UBox {\n    int n;\n    func UBox(UBox|int v) { this.n = UBox.unwrap(v); }\n")
	d.WriteString("    static func unwrap(UBox|int v): int { if (v instanceof UBox) { return (v as UBox).n; } return v as int; }\n")
	d.WriteString("    func __add(UBox|int o): UBox { return UBox(this.n + UBox.unwrap(o)); }\n}\n")
	d.WriteString("func uLabel(string|int v): string { return \"${typeof(v)}:${v}\"; }\n")
	d.WriteString("func uRelay(string|int v): string { return uLabel(v); }\n")
	d.WriteString("func uWide(string|int|bool v): string { return typeof(v) as string; }\n")
	d.WriteString("func uWiden(string|int v): string { return uWide(v); }\n")
	d.WriteString("func uInt(int v): int { return v + 1; }\n")
	d.WriteString("func uNarrow(string|int v): int { return uInt(v); }\n")
	d.WriteString("interface UA { func a(): int; }\ninterface UB { func b(): int; }\n")
	d.WriteString("class UOnlyA implements UA { func a(): int { return 1; } }\n")
	d.WriteString("class UBoth implements UA, UB { func a(): int { return 1; } func b(): int { return 2; } }\n")
	d.WriteString("func uMix(UA & UB | int v): string { return \"mix\"; }\n")
	d.WriteString("func uGroup(UA & (UB | int) v): string { return \"group\"; }\n")
	value := func() string {
		if g.rng.Intn(2) == 0 {
			return g.intLit()
		}
		return g.stringLit()
	}
	calls = append(calls,
		"io.println(uRelay("+value()+"));",
		"io.println(uWiden("+value()+"));",
		"try { io.println(uNarrow("+value()+")); } catch (Error e) { io.println(e.message); }",
		"io.println((UBox("+g.intLit()+") + "+g.intLit()+").n);",
		"io.println((UBox("+g.intLit()+") + UBox("+g.intLit()+")).n);",
		"any uv = "+g.intLit()+"; any ua = UOnlyA(); io.println(uMix(uv)); io.println(uMix(UBoth())); io.println(ua instanceof UA & UB | int); try { io.println(uMix(ua)); } catch (TypeError e) { io.println(e.message); } io.println(uGroup(UBoth())); try { io.println(uGroup(ua)); } catch (TypeError e) { io.println(e.message); }",
	)
	return d.String(), calls
}

// explicitTypeArgsBlock calls generics with explicit type arguments on every arity, as operator operands and as type-parameter values, and checks no binding leaks into an inferring call (all 1.46.0).
// typedCallableBlock passes fitting and misfitting callables of every kind to signature-typed slots; accept/reject and messages must agree.
func (g *fuzzGen) typedCallableBlock() (decls string, calls []string) {
	var d strings.Builder
	d.WriteString("func tcApply(int n, func(int x): int f): int { return f(n); }\n")
	d.WriteString("func tcMaybe(?func(int): string f): string { return f == null ? \"none\" : f(1); }\n")
	d.WriteString("func tcMap<T, U>(list<T> xs, func(T x): U f): list<U> { list<U> out = []; for (T x in xs) { out.push(f(x)); } return out; }\n")
	d.WriteString("func tcVoid(func(int): void f): string { f(1); return \"ran\"; }\n")
	d.WriteString("func tcMake(int k): func(int x): int { return (x) => x * k; }\n")
	d.WriteString("func tcDouble(int n): int { return n * 2; }\n")
	d.WriteString("func tcStr(string s): int { return s.length(); }\n")
	d.WriteString("func tcPad(int n, string sep = \",\"): int { return n + sep.length(); }\n")
	d.WriteString("class TcAdder { int k; func TcAdder(int k) { this.k = k; } func add(int n): int { return n + this.k; } func __invoke(int n): int { return n - this.k; } }\n")
	d.WriteString("class TcSub extends TcAdder { func TcSub() { parent(1); } }\n")
	d.WriteString("class TcHolder { func(int x): int op = (x) => x + 1; list<func(int): int> ops = []; }\n")
	d.WriteString("func tcWrap(func(): int fn): func(): int { return fn; }\n")
	d.WriteString("class TcDecorated { @tcWrap func f(): int { return 4; } @tcWrap static func s(): int { return 5; } }\n")
	d.WriteString("func tcGen<T>(T x): string { return \"g\"; }\n")
	d.WriteString("func tcEarly(func(TcPet): string f): string { return f(TcCat()); }\n")
	d.WriteString("class TcPet {}\nclass TcCat extends TcPet {}\nclass TcRock {}\n")
	d.WriteString("func tcOnPet(TcPet p): string { return \"pet\"; }\nfunc tcOnCat(TcCat c): string { return \"cat\"; }\nfunc tcOnRock(TcRock r): string { return \"rock\"; }\n")
	d.WriteString("func tcCats(list<func(TcCat): string> l): int { return l.length(); }\n")
	try := func(body string) string {
		return "try { " + body + " } catch (TypeError e) { io.println(e.message); }"
	}
	a, b, k := g.intLit(), g.intLit(), g.intLit()
	forms := []string{
		"io.println(tcApply(" + a + ", tcDouble));",
		"io.println(tcApply(" + a + ", (x) => x + " + k + "));",
		"io.println(tcApply(" + a + ", func(int x): int { return x - " + b + "; }));",
		"io.println(tcApply(" + a + ", tcPad));",
		"io.println(tcApply(" + a + ", TcAdder(" + k + ")));",
		"io.println(tcApply(" + a + ", TcAdder(" + k + ").add));",
		"io.println(tcApply(" + a + ", TcSub()));",
		"io.println(tcApply(" + a + ", tcMake(" + k + ")));",
		"io.println(tcMaybe(null)); io.println(tcMaybe((n) => \"v${n}\"));",
		"io.println(\"${tcMap([" + a + ", " + b + "], (x) => x * 2)}\"); io.println(\"${tcMap([\"ab\"], tcStr)}\");",
		"io.println(tcVoid(tcDouble)); io.println(tcVoid((x) => io.println(x)));",
		try("any bad = tcStr; io.println(tcApply(" + a + ", bad));"),
		"io.println(TcDecorated().f() + TcDecorated.s());",
		try("any gen = tcGen; io.println(tcApply(" + a + ", gen));"),
		try("any bad = tcStr; list<func(int): int> fs = []; fs.push(bad);"),
		try("any bad = tcStr; any c = bad as func(int): int;"),
		try("any wrong = (string s) => s; io.println(tcApply(" + a + ", wrong));"),
		try("any ret = func(int x): string { return \"s\"; }; io.println(tcApply(" + a + ", ret));"),
		try("func(int x): int slot = tcDouble; any other = tcStr; slot = other; io.println(slot(" + a + "));"),
		"TcHolder h = TcHolder(); h.op = (x) => x * " + k + "; h.ops.push((x) => x - 1); io.println((h.op)(" + a + ") + h.ops[0](" + b + "));",
		try("TcHolder h2 = TcHolder(); any f = tcStr; h2.ops.push(f);"),
		"any fn = tcDouble; io.println(fn instanceof func(int): int); io.println(fn instanceof func(string): int);",
		"io.println(tcDouble as func(int x): int == tcDouble);",
		try("any p = tcOnPet; io.println(tcEarly(p));"),
		try("any c = tcOnCat; io.println(tcEarly(c));"),
		try("any r = tcOnRock; io.println(tcEarly(r));"),
		"any pf = tcOnPet; any rf = tcOnRock; io.println(pf instanceof func(TcCat): string); io.println(rf instanceof func(TcPet): string);",
		try("list<func(TcPet): string> pets = [tcOnPet]; any pl = pets; io.println(tcCats(pl));"),
		try("list<func(TcRock): string> rocks = [tcOnRock]; any rl = rocks; io.println(tcCats(rl));"),
		try("any rf2 = tcOnRock; any cast = rf2 as func(TcPet): string;"),
	}
	g.rng.Shuffle(len(forms), func(i, j int) { forms[i], forms[j] = forms[j], forms[i] })
	return d.String(), forms[:4+g.rng.Intn(len(forms)-3)]
}

func (g *fuzzGen) explicitTypeArgsBlock() (decls string, calls []string) {
	var d strings.Builder
	d.WriteString("class FItem { int n = 0; }\n")
	d.WriteString("func fZero<T>(): bool { return FItem() instanceof T; }\n")
	d.WriteString("func fOne<T>(int x): bool { return FItem() instanceof T; }\n")
	d.WriteString("func fNoop<T>(): bool { return true; }\n")
	d.WriteString("func fProbe<T>(any v): bool { return v instanceof T; }\n")
	d.WriteString("func fNeg<T>(int v): int { return -v; }\n")
	d.WriteString("class FBox<T> { T v; func FBox(T v) { this.v = v; } }\n")
	d.WriteString("func fKind<T>(): any { return T; }\n")
	d.WriteString("func fMake<T>(any v): any { return T(v); }\n")
	d.WriteString("class FSvc {\n  func zero<T>(): bool { return FItem() instanceof T; }\n  static func szero<T>(): bool { return FItem() instanceof T; }\n}\n")
	d.WriteString("type FInts = int[];\n")
	d.WriteString("func fArr<T>(any v): bool { return v instanceof T[]; }\n")
	d.WriteString("func fListOf<T>(any v): bool { return v instanceof list<T> | string; }\n")
	types := []string{"FItem", "string", "int", "list<int>"}
	pick := func() string { return types[g.rng.Intn(len(types))] }
	arrayTypes := []string{"int[]", "FItem[]", "?int[]", "FInts", "FInts[]", "int", "list<int[]>", "FBox<int>[]", "list<FBox<string>>"}
	arrayValues := []string{"[1]", "[[1]]", "[\"a\"]", "[FItem()]", "[[FItem()]]", "null", "[FBox<int>(1)]", "[FBox<string>(\"s\")]"}
	pickArray := func() string { return arrayTypes[g.rng.Intn(len(arrayTypes))] }
	pickValue := func() string { return arrayValues[g.rng.Intn(len(arrayValues))] }
	shapes := []func() string{
		func() string { return "io.println(fProbe<" + pickArray() + ">(" + pickValue() + "));" },
		func() string { return "io.println(fArr<" + pickArray() + ">(" + pickValue() + "));" },
		func() string { return "io.println(fListOf<" + pickArray() + ">(" + pickValue() + "));" },
		func() string {
			return "if (true) { any av = " + pickValue() + "; io.println(av instanceof " + pickArray() + "); }"
		},
		func() string { return "io.println(fZero<" + pick() + ">());" },
		func() string { return "io.println(fOne<" + pick() + ">(" + g.intLit() + "));" },
		func() string { return "io.println(FSvc().zero<" + pick() + ">());" },
		func() string { return "io.println(FSvc.szero<" + pick() + ">());" },
		func() string { return "fNoop<" + pick() + ">(); io.println(fProbe(FItem()));" },
		func() string { return "io.println(-fNeg<int>(" + g.intLit() + "));" },
		func() string { return "io.println(!fZero<" + pick() + ">());" },
		func() string {
			return "try { io.println(fKind<" + pick() + ">()); } catch (TypeError e) { io.println(e.message); }"
		},
		func() string {
			return "try { io.println(fMake<FBox<int>>(" + g.intLit() + ").v); } catch (TypeError e) { io.println(e.message); }"
		},
		func() string {
			return "try { io.println(fMake<FBox<int>>(" + g.stringLit() + ").v); } catch (TypeError e) { io.println(e.message); }"
		},
		func() string {
			return "io.println(fKind<FBox<int>>() == fKind<FBox<" + pick() + ">>());"
		},
		func() string {
			ops := []string{"+", "-", "*", "<", ">="}
			return "io.println(" + g.intLit() + " " + ops[g.rng.Intn(len(ops))] + " fNeg<int>(" + g.intLit() + "));"
		},
	}
	for i := 0; i < 3+g.rng.Intn(4); i++ {
		calls = append(calls, shapes[g.rng.Intn(len(shapes))]())
	}
	return d.String(), calls
}

// reflectTypesBlock reflects generic, nullable, collection and class types on every callable shape and field (returnType erased type args on the VM until 1.41.3).
func (g *fuzzGen) reflectTypesBlock() (decls string, calls []string) {
	types := [][2]string{
		{"list<int>", "[]"}, {"?dict<string, int>", "null"}, {"?Box<int>", "null"},
		{"Box<string>", "Box<string>()"}, {"int", "0"}, {"list<Box<int>>", "[]"},
		{"int[]", "[]"}, {"?Item", "null"}, {"Item", "Item()"}, {"Item[]", "[]"},
	}
	pick := func() [2]string { return types[g.rng.Intn(len(types))] }
	rf, rm, rs, rl, pa, fa, fb := pick(), pick(), pick(), pick(), pick(), pick(), pick()
	var d strings.Builder
	d.WriteString("import reflect;\nclass Box<T> {\n  ?T v;\n}\nclass Item {\n  int n;\n}\n")
	d.WriteString("class RBase {\n  " + fa[0] + " inheritedField;\n}\n")
	d.WriteString("class RHolder extends RBase {\n  " + fb[0] + " ownField;\n")
	d.WriteString("  func m(" + pa[0] + " p): " + rm[0] + " { return " + rm[1] + "; }\n")
	d.WriteString("  static func s(): " + rs[0] + " { return " + rs[1] + "; }\n}\n")
	d.WriteString("func rtop(" + pa[0] + " p): " + rf[0] + " { return " + rf[1] + "; }\n")
	d.WriteString("let rlam = func(): " + rl[0] + " { return " + rl[1] + "; };\n")
	d.WriteString("func rcls(any v): string { return v == null ? \"null\" : reflect.className(v); }\n")
	d.WriteString("func rret(any f): string { let r = reflect.returnClass(f); return (reflect.returnType(f) as string) + \" \" + rcls(r[\"class\"]) + \" \" + rcls(r[\"elementClass\"]); }\n")
	calls = append(calls,
		"io.println(rret(rtop));",
		"io.println(rret(rlam));",
		"io.println(rret(reflect.method(RHolder, \"m\")));",
		"io.println(rret(reflect.staticMethod(RHolder, \"s\")));",
		"for (p in reflect.parameters(rtop)) { io.println((p[\"type\"] as string) + \" \" + rcls(p[\"class\"]) + \" \" + rcls(p[\"elementClass\"])); }",
		"for (f in reflect.fields(RHolder, inherited: true)) { io.println((f[\"name\"] as string) + \" \" + (f[\"type\"] as string) + \" \" + rcls(f[\"class\"]) + \" \" + rcls(f[\"elementClass\"]) + \" \" + rcls(f[\"declaringClass\"])); }",
	)
	return d.String(), calls
}

// globalWritesBlock writes a module global through method values, tasks, async calls and generators; each runs on a worker whose writes must reach the main VM.
func (g *fuzzGen) globalWritesBlock() (decls string, calls []string) {
	step := g.intLit()
	var d strings.Builder
	d.WriteString("int gw = 0;\n")
	d.WriteString("class GwBox {\n")
	d.WriteString("  func hit(): int { gw = gw + " + step + "; return gw; }\n")
	d.WriteString("  async func ahit(): int { gw = gw + 1; return gw; }\n")
	d.WriteString("  func steps(): any { gw = gw + 1; yield gw; gw = gw + 1; yield gw; }\n")
	d.WriteString("}\n")
	d.WriteString("class GwSub extends GwBox {}\n")
	d.WriteString("async func gwLater(): int { gw = gw + 2; return gw; }\n")
	forms := []string{
		"let gwm = GwSub().hit; gwm(); io.println(gw);",
		"async.await(async.run(func(): int { gw = gw + 3; return gw; })); io.println(gw);",
		"await gwLater(); io.println(gw);",
		"await GwSub().ahit(); io.println(gw);",
		"let gws = GwBox().steps; for (v in gws()) { io.println(v); } io.println(gw);",
		"async.await(async.run(func(): int { return GwBox().hit(); })); io.println(gw);",
		"io.println(\"${[1, 2].map(func(int x): int { gw = gw + x; return x; })}\"); io.println(gw);",
		// The VM once froze a generator's view of globals at its first advance.
		"let gwi = GwBox().steps(); gw = gw + 10; io.println(gwi.next()); gw = gw + 100; io.println(gwi.next()); io.println(gw);",
		"for (v in GwBox().steps()) { gw = gw * 2; io.println(v); } io.println(gw);",
		"let gwt = GwBox().steps(); io.println(async.await(async.run(func(): int { let a = gwt.next() as int; gw = gw + 5; return a + (gwt.next() as int); }))); io.println(gw);",
	}
	g.rng.Shuffle(len(forms), func(i, j int) { forms[i], forms[j] = forms[j], forms[i] })
	calls = append(calls, forms[:3+g.rng.Intn(len(forms)-2)]...)
	return d.String(), calls
}

// staticWritesBlock writes a static field through decorated members, named args, generators, tasks, defers and native callbacks; wrapper-path writes were once dropped on the VM.
func (g *fuzzGen) staticWritesBlock() (decls string, calls []string) {
	step := g.intLit()
	var d strings.Builder
	d.WriteString("func swTwice(any target): any { return func(any ...args): any { target(...args); return target(...args); }; }\n")
	d.WriteString("class SwBox {\n  static int n = 0;\n")
	d.WriteString("  static func add(int k = 1): int { SwBox.n += k; return SwBox.n; }\n")
	d.WriteString("  @swTwice\n  static func dadd(int k = 1): int { SwBox.n += k; return SwBox.n; }\n")
	d.WriteString("  @swTwice\n  func hit(int k = 1): int { SwBox.n += k; return SwBox.n; }\n")
	d.WriteString("  async func later(): int { SwBox.n += 2; return SwBox.n; }\n")
	d.WriteString("  func steps(): any { SwBox.n += 1; yield SwBox.n; SwBox.n += 1; yield SwBox.n; }\n")
	d.WriteString("}\n")
	d.WriteString("class SwSub extends SwBox {\n  func SwSub() { SwBox.n += " + step + "; }\n}\n")
	d.WriteString("func swBump(): void { SwBox.n += 5; }\n")
	d.WriteString("func swDeferred(): void { defer swBump(); }\n")
	forms := []string{
		"SwBox.add(k: " + step + "); io.println(SwBox.n);",
		"SwBox.dadd(k: 2); io.println(SwBox.n);",
		"SwSub().hit(3); io.println(SwBox.n);",
		"await SwSub().later(); io.println(SwBox.n);",
		"for (v in SwSub().steps()) { io.println(v); } io.println(SwBox.n);",
		"async.await(async.run(func(): int { return SwBox.add(); })); io.println(SwBox.n);",
		"swDeferred(); io.println(SwBox.n);",
		"io.println(\"${[1, 2].map(func(int x): int { return SwBox.add(k: x); })}\"); io.println(SwBox.n);",
		"let swm = SwSub().hit; swm(k: 1); io.println(SwBox.n);",
	}
	g.rng.Shuffle(len(forms), func(i, j int) { forms[i], forms[j] = forms[j], forms[i] })
	calls = append(calls, forms[:3+g.rng.Intn(len(forms)-2)]...)
	return d.String(), calls
}

// incrementBlock applies ++/-- to fields, static fields, inherited fields and indexes, using the values and counting receiver and index evaluations.
func (g *fuzzGen) incrementBlock() (decls string, calls []string) {
	start, dec := g.intLit(), g.decimalLit()
	var d strings.Builder
	d.WriteString("func incTwice(int v): int { return v * 2; }\n")
	d.WriteString("class IncBox {\n  int n = " + start + ";\n  decimal m = " + dec + ";\n  ?int gap = null;\n  @incTwice int dbl = 1;\n  static int total = 0;\n")
	d.WriteString("  func IncBox() { IncBox.total++; this.n++; }\n  func up(): int { return ++this.n; }\n  func down(): int { return this.n--; }\n}\n")
	d.WriteString("class IncSub extends IncBox {\n  func IncSub() { parent(); --this.n; }\n}\n")
	d.WriteString("int incCalls = 0;\nlet incHeld = IncSub();\n")
	d.WriteString("func incRecv(): IncBox { incCalls++; return incHeld; }\nfunc incKey(): int { incCalls++; return 1; }\n")
	forms := []string{
		"let ia = IncBox(); io.println(\"${ia.n++} ${++ia.n} ${ia.n--} ${--ia.n} ${ia.n}\");",
		"let ib = IncSub(); io.println(\"${ib.up()} ${ib.down()} ${ib.n}\");",
		"io.println(\"${IncBox.total++} ${++IncSub.total} ${IncBox.total}\");",
		"let ic = IncBox(); ic.m++; --ic.m; ic.m--; io.println(ic.m);",
		"let id = IncBox(); id.dbl = 1; id.dbl++; io.println(id.dbl);",
		"let ixs = [" + g.intLit() + ", " + g.intLit() + "]; io.println(\"${ixs[0]++} ${--ixs[1]} ${ixs}\");",
		"let idd = {\"k\": " + g.intLit() + "}; idd[\"k\"]--; io.println(\"${++idd[\"k\"]} ${idd}\");",
		"incRecv().n++; ++incRecv().n; let iys = [1, 2]; iys[incKey()]--; io.println(\"${incCalls} ${incHeld.n} ${iys}\");",
		"let ie = IncBox(); try { ie.gap++; } catch (TypeError e) { io.println(e.message); }",
		"int ii = " + g.intLit() + "; decimal idm = " + dec + "; io.println(\"${ii++} ${++ii} ${idm--} ${--idm}\");",
	}
	g.rng.Shuffle(len(forms), func(i, j int) { forms[i], forms[j] = forms[j], forms[i] })
	calls = append(calls, forms[:3+g.rng.Intn(len(forms)-2)]...)
	return d.String(), calls
}

// compoundTargetBlock applies every compound operator to fields, static fields and indexes behind side-effecting receivers and keys, printing the values and the evaluation count.
func (g *fuzzGen) compoundTargetBlock() (decls string, calls []string) {
	var d strings.Builder
	d.WriteString("func cmpTwice(int v): int { return v * 2; }\n")
	d.WriteString("class CmpBox {\n  int n = " + g.intLit() + ";\n  decimal m = " + g.decimalLit() + ";\n  ?int gap = null;\n  string s = \"a\";\n  list<int> xs = [3, 5];\n  static int total = 2;\n  @cmpTwice int dbl;\n  @cmpTwice static int sdbl;\n  @cmpTwice int idbl = " + g.intLit() + ";\n  @cmpTwice int cdbl = cmpKey();\n}\n")
	d.WriteString("class CmpSub extends CmpBox {\n  @cmpTwice int sub = 3;\n}\n")
	d.WriteString("int cmpCalls = 0;\nlet cmpHeld = CmpSub();\ndict<string, int> cmpDict = {\"k\": 6};\nlist<int> cmpList = [4, 8, 12];\n")
	d.WriteString("func cmpRecv(): CmpBox { cmpCalls++; return cmpHeld; }\nfunc cmpKey(): int { cmpCalls++; return 1; }\nfunc cmpName(): string { cmpCalls++; return \"k\"; }\n")
	d.WriteString("func cmpClass(): any { cmpCalls++; return CmpSub; }\nfunc cmpLists(): list<int> { cmpCalls++; return cmpList; }\n")
	ops := []string{"+=", "-=", "*=", "%=", "&=", "|=", "^=", "<<=", ">>="}
	op := func() string { return ops[g.rng.Intn(len(ops))] }
	small := func() string { return fmt.Sprint(1 + g.rng.Intn(3)) }
	forms := []string{
		"cmpRecv().n " + op() + " " + small() + "; io.println(\"${cmpCalls} ${cmpHeld.n}\");",
		"io.println(\"${cmpRecv().n " + op() + " " + small() + "} ${cmpCalls}\");",
		"cmpRecv().m += " + g.decimalLit() + "; cmpRecv().m -= 1; io.println(\"${cmpCalls} ${cmpHeld.m}\");",
		"cmpRecv().gap ??= " + g.intLit() + "; cmpRecv().gap ??= 0; io.println(\"${cmpCalls} ${cmpHeld.gap}\");",
		"cmpRecv().s += \"b\"; io.println(\"${cmpCalls} ${cmpHeld.s}\");",
		"cmpRecv().xs[cmpKey()] " + op() + " " + small() + "; io.println(\"${cmpCalls} ${cmpHeld.xs}\");",
		"cmpLists()[cmpKey()] " + op() + " " + small() + "; cmpList[cmpKey()] //= 2; io.println(\"${cmpCalls} ${cmpList}\");",
		"cmpDict[cmpName()] " + op() + " " + small() + "; io.println(\"${cmpCalls} ${cmpDict}\");",
		"cmpClass().total " + op() + " " + small() + "; CmpSub.total += 1; io.println(\"${cmpCalls} ${CmpBox.total}\");",
		"let cmpV = (cmpLists()[cmpKey()] **= 2); io.println(\"${cmpV} ${cmpCalls} ${cmpList}\");",
		"let cmpA = (cmpRecv().dbl = " + small() + "); let cmpB = (cmpHeld.dbl " + op() + " " + small() + "); io.println(\"${cmpA} ${cmpB} ${++cmpHeld.dbl} ${cmpHeld.dbl--} ${cmpHeld.dbl}\");",
		"io.println(\"${CmpBox.sdbl = " + small() + "} ${CmpSub.sdbl " + op() + " " + small() + "} ${CmpSub.sdbl++} ${--cmpClass().sdbl} ${cmpCalls}\");",
		"let cmpI = CmpSub(); io.println(\"${cmpI.idbl} ${cmpI.cdbl} ${cmpI.sub} ${CmpBox().idbl} ${cmpCalls}\");",
	}
	g.rng.Shuffle(len(forms), func(i, j int) { forms[i], forms[j] = forms[j], forms[i] })
	calls = append(calls, forms[:3+g.rng.Intn(len(forms)-2)]...)
	return d.String(), calls
}

// enumInterfaceBlock checks enums and classes against an interface hierarchy through parameters, typed-list writes and instanceof (enum interface parents diverged until 1.47.0).
func (g *fuzzGen) enumInterfaceBlock() (decls string, calls []string) {
	var d strings.Builder
	d.WriteString("interface EiBase { func tag(): string; }\n")
	d.WriteString("interface EiChild extends EiBase { func rank(): int; }\n")
	d.WriteString("interface EiOther { func tag(): string; }\n")
	d.WriteString("enum EiColor implements EiChild { Red; Blue; func tag(): string { return \"c\"; } func rank(): int { return " + g.intLit() + "; } }\n")
	d.WriteString("enum EiFlat implements EiBase { On; func tag(): string { return \"f\"; } }\n")
	d.WriteString("class EiBox implements EiChild { func tag(): string { return \"b\"; } func rank(): int { return 1; } }\n")
	d.WriteString("func eiTake(EiBase v): string { return v.tag(); }\n")
	d.WriteString("func eiChild(EiChild v): string { return v.tag(); }\n")
	d.WriteString("func eiOther(EiOther v): string { return v.tag(); }\n")
	values := []string{"EiColor.Red", "EiColor.Blue", "EiFlat.On", "EiBox()"}
	targets := []string{"eiTake", "eiChild", "eiOther"}
	lists := []string{"EiBase", "EiChild", "EiOther"}
	for i := 0; i < 4; i++ {
		v := values[g.rng.Intn(len(values))]
		switch g.rng.Intn(3) {
		case 0:
			fn := targets[g.rng.Intn(len(targets))]
			calls = append(calls, "try {\n    any ev = "+v+";\n    io.println("+fn+"(ev));\n} catch (TypeError e) {\n    io.println(e.message);\n}")
		case 1:
			elem := lists[g.rng.Intn(len(lists))]
			calls = append(calls, "try {\n    list<"+elem+"> el = [];\n    any ev = "+v+";\n    el.push(ev);\n    io.println(el.length());\n} catch (TypeError e) {\n    io.println(e.message);\n}")
		default:
			elem := lists[g.rng.Intn(len(lists))]
			calls = append(calls, "io.println("+v+" instanceof "+elem+");")
		}
	}
	return d.String(), calls
}

// cloneBlock: clone.deep / deepCopy over instances, error instances, enum payloads, aliases and bound method values, then mutating the copy and the original independently.
func (g *fuzzGen) cloneBlock() (decls string, calls []string) {
	var d strings.Builder
	d.WriteString("import clone;\nimport ndarray as cnNd;\n")
	d.WriteString("class CnBox {\n  int v;\n  list<int> xs;\n  any cb;\n  func CnBox(int v) { this.v = v; this.xs = [v]; this.cb = this.bump; }\n  func bump(): void { this.v = this.v + 1; this.xs.push(this.v); }\n}\n")
	d.WriteString("class CnErr extends RuntimeError {\n  int code;\n  func CnErr(string m, int c) { parent(m); this.code = c; }\n}\n")
	d.WriteString("enum CnSlot {\n  Held(any),\n  Empty\n}\n")
	d.WriteString("func cnHeld(CnSlot s): any {\n  return match (s) {\n    case CnSlot.Held(any x) => x;\n    default => null;\n  };\n}\n")
	d.WriteString("func cnCall(any f): void { f(); }\n")
	d.WriteString("int cnG = 0;\nfunc cnMake(): any {\n  list<int> m = [];\n  return func(): list<int> { cnG = cnG + 1; m.push(cnG); return m; };\n}\n")
	calls = append(calls, "let cnA = CnBox("+g.intLit()+");")
	roots := []string{
		"clone.deep(cnA)",
		"[cnA, cnA].deepCopy()[" + strconv.Itoa(g.rng.Intn(2)) + "]",
		"{\"a\": cnA}.deepCopy()[\"a\"]",
		"cnHeld(clone.deep(CnSlot.Held(cnA)))",
	}
	calls = append(calls, "let cnB = "+roots[g.rng.Intn(len(roots))]+";")
	ops := []string{
		"cnCall(cnB.cb);",
		"cnB.bump();",
		"cnCall(cnA.cb);",
		"cnB.xs.push(" + g.intLit() + ");",
		"cnA.v = " + g.intLit() + ";",
	}
	for n := 1 + g.rng.Intn(4); n > 0; n-- {
		calls = append(calls, ops[g.rng.Intn(len(ops))])
	}
	closureRoots := []string{"clone.deep(cnF)", "[cnF, cnF].deepCopy()[" + strconv.Itoa(g.rng.Intn(2)) + "]", "{\"f\": cnF}.deepCopy()[\"f\"]"}
	calls = append(calls, "let cnF = cnMake();", "cnCall(cnF);", "let cnC = "+closureRoots[g.rng.Intn(len(closureRoots))]+";")
	for n := g.rng.Intn(3); n > 0; n-- {
		calls = append(calls, []string{"cnCall(cnF);", "cnCall(cnC);"}[g.rng.Intn(2)])
	}
	calls = append(calls,
		"io.println(\"${cnF()} ${cnC()} ${cnG}\");",
		"let cnN = cnNd.array([1.0, "+g.intLit()+".0]);",
		"let cnM = clone.deep([cnN, cnN.slice([[1, 2]])]);",
		"let cnV = cnM[1];",
		"cnV.set([0], "+g.intLit()+".0);",
		"let cnW = cnM[0];",
		"io.println(\"${cnN.toList()} ${cnW.toList()}\");",
		"io.println(\"${cnA.v} ${cnA.xs} ${cnB.v} ${cnB.xs}\");",
		"let cnE = clone.deep(CnErr("+g.stringLit()+", "+g.intLit()+"));",
		"try { throw cnE; } catch (CnErr e) { io.println(\"${e.message} ${e.code} ${e instanceof RuntimeError}\"); }",
	)
	return d.String(), calls
}

// intWideningBlock passes int values into decimal and float slots, overloads and unions, and into strict collection writes.
func (g *fuzzGen) intWideningBlock() (decls string, calls []string) {
	n := g.intLit()
	var d strings.Builder
	d.WriteString("func iwDec(decimal d): string { return \"${typeof(d)} ${d}\"; }\n")
	d.WriteString("func iwFloat(float f = 1): string { return \"${typeof(f)}\"; }\n")
	d.WriteString("func iwRet(int i): decimal { return i; }\n")
	d.WriteString("func iwPick(int v): string { return \"int\"; }\nfunc iwPick(decimal v): string { return \"decimal\"; }\n")
	d.WriteString("func iwOnly(decimal v): string { return \"decimal\"; }\nfunc iwOnly(string v): string { return \"string\"; }\n")
	d.WriteString("func iwUnion(float | string v): string { return \"${typeof(v)}\"; }\n")
	d.WriteString("func iwBoth(float | decimal v): string { return \"${typeof(v)}\"; }\n")
	d.WriteString("class IwBox {\n  decimal total = 0.0;\n  static float rate = 0.0f;\n  func IwBox(decimal start) { this.total = start; }\n  func add(decimal k): decimal { this.total = this.total + k; return this.total; }\n}\n")
	d.WriteString("class IwSub extends IwBox {\n  func IwSub(decimal s) { parent(s); }\n}\n")
	d.WriteString("class IwG<T> {\n  T v;\n  func IwG(T v) { this.v = v; }\n  func give(int i): T { return i; }\n  func probe<T>(T seed, any x): string { try { list<T> xs = [x]; return \"${xs}\"; } catch (TypeError e) { return \"rejected\"; } }\n  func hold(any x): string { try { T h = x; return \"${typeof(h)}\"; } catch (TypeError e) { return e.message; } }\n}\n")
	d.WriteString("func iwTry(func body): void { try { io.println(body()); } catch (Error e) { io.println(e.message); } }\n")
	d.WriteString("int iwN = " + n + ";\nany iwAny = " + n + ";\n")
	forms := []string{
		"io.println(iwDec(iwN));",
		"io.println(iwFloat(iwN));",
		"io.println(iwFloat());",
		"io.println(\"${typeof(iwRet(iwN))}\");",
		"io.println(\"${iwPick(iwN)} ${iwOnly(iwN)} ${iwUnion(iwN)}\");",
		"let iwp = iwPick; io.println(iwp(v: iwN));",
		"let iwo = iwOnly; io.println(iwo(iwAny));",
		"let iws = IwSub(iwN); IwBox.rate = iwN; io.println(\"${typeof(iws.total)} ${typeof(IwBox.rate)} ${iws.add(iwN)}\");",
		"decimal iwd = iwAny; float iwf = 1.5f; iwf = iwN; io.println(\"${typeof(iwd)} ${typeof(iwf)}\");",
		"iwTry(func(): any { return iwBoth(iwAny); });",
		"iwTry(func(): any { list<decimal> iwl = []; iwl.push(iwAny); return iwl; });",
		"iwTry(func(): any { return \"${[iwN].map((decimal x) => typeof(x))}\"; });",
		"let iwg = IwG<float>(iwN); iwg.v = iwN; io.println(\"${typeof(iwg.v)} ${typeof(iwg.give(iwN))}\");",
		"let iwh = IwG<float>(iwN); io.println(\"${iwh.probe(\"a\", \"b\")} ${iwh.probe(\"a\", 1.5f)} ${iwh.probe<int>(1, iwN)}\");",
		"let iwk = IwG<float>(iwN); io.println(\"${iwk.hold(iwN)} ${iwk.hold(iwAny)} ${iwk.hold(\"s\")} ${IwG<string>(\"a\").hold(iwN)}\");",
	}
	g.rng.Shuffle(len(forms), func(i, j int) { forms[i], forms[j] = forms[j], forms[i] })
	calls = append(calls, forms[:3+g.rng.Intn(len(forms)-2)]...)
	return d.String(), calls
}

// nestedFunctionsBlock declares nested helpers in a shuffled order inside a random block, so calls reach siblings declared before or after them.
func (g *fuzzGen) nestedFunctionsBlock() (decls string, calls []string) {
	body := g.nestedFunctionsBody("out", "n")
	wrap := []string{"if (true) { %s }", "for (nfI in 0..<1) { %s }", "while (out == \"\") { %s }", "try { %s } catch (Error e) { out = e.message; }", "%s"}
	var d strings.Builder
	d.WriteString("func nfRun(int n): string {\n    string out = \"\";\n")
	d.WriteString("    " + fmt.Sprintf(wrap[g.rng.Intn(len(wrap))], body) + "\n")
	d.WriteString("    return out;\n}\n")
	calls = append(calls, "io.println(nfRun("+strconv.Itoa(g.rng.Intn(12))+"));", "io.println(nfRun("+strconv.Itoa(g.rng.Intn(12))+"));")
	return d.String(), calls
}

// topLevelFunctionsBlock declares the shuffled helpers inside a top-level block, where they are block-local.
func (g *fuzzGen) topLevelFunctionsBlock() (decls string, calls []string) {
	var d strings.Builder
	d.WriteString("int nfN = " + strconv.Itoa(g.rng.Intn(12)) + ";\nstring nfOut = \"\";\n")
	body := g.nestedFunctionsBody("nfOut", "nfN")
	wrap := []string{"if (true) { %s }", "if (false) { } else { %s }", "for (nfI in 0..<1) { %s }", "while (nfOut == \"\") { %s }", "try { %s } catch (Error e) { nfOut = e.message; }"}
	d.WriteString(fmt.Sprintf(wrap[g.rng.Intn(len(wrap))], body) + "\n")
	return d.String(), []string{"io.println(nfOut);"}
}

func (g *fuzzGen) nestedFunctionsBody(out, n string) string {
	helpers := []string{
		"func nfEven(int k): bool { if (k <= 0) { return k == 0; } return nfOdd(k - 1); }",
		"func nfOdd(int k): bool { if (k <= 0) { return false; } return nfEven(k - 1); }",
		"func nfScale(int k): int { return nfBase(k) * nfMul; }",
		"func nfBase(int k): int { return k + nfAdd; }",
	}
	g.rng.Shuffle(len(helpers), func(i, j int) { helpers[i], helpers[j] = helpers[j], helpers[i] })
	var body strings.Builder
	body.WriteString("int nfAdd = " + g.intLit() + ";\n")
	body.WriteString("callable nfLate = () => nfScale(" + g.intLit() + ");\n")
	body.WriteString("int nfMul = " + strconv.Itoa(1+g.rng.Intn(9)) + ";\n")
	for _, helper := range helpers {
		body.WriteString(helper + "\n")
	}
	body.WriteString(out + " = \"${nfEven(" + n + ")} ${nfOdd(" + n + ")} ${nfScale(" + n + ")} ${nfLate()}\";\n")
	return body.String()
}

// supertypeBlock passes values whose static type is declared narrower to parameters, returns and variables of a declared supertype.
func (g *fuzzGen) supertypeBlock() (decls string, calls []string) {
	declarations := []string{
		"interface StShape { func n(): int; }",
		"interface StSolid extends StShape {}",
		"class StCube implements StSolid { func n(): int { return " + g.intLit() + "; } }",
		"class StSquare extends StCube {}",
		"enum StUnit implements StShape { One, Two; func n(): int { return " + g.intLit() + "; } }",
		"class StErr extends ValueError { func StErr(string m) { parent(m); } }",
		"func stSolid(): StSolid { return StSquare(); }",
		"func stSquare(): StSquare { return StSquare(); }",
		"func stUnit(): StUnit { return StUnit.Two; }",
		"func stValue(): ValueError { return ValueError(" + g.stringLit() + "); }",
		"func stErr(): StErr { return StErr(" + g.stringLit() + "); }",
		"func stShape(StShape s): int { return s.n(); }",
		"func stMessage(Error e): string { return e.message; }",
		"func stMake(int n): StSquare { return StSquare(); }",
		"func stMake(string s): StUnit { return StUnit.One; }",
		"func stFail(int n): ValueError { return stValue(); }",
		"func stFail(string s): StErr { return stErr(); }",
		"func stPick(Error e): StSquare { return StSquare(); }",
		"func stPick(StCube c, int k = 1): StSolid { return stSolid(); }",
		"func stPick(StUnit u): StUnit { return u; }",
	}
	// Only a hidden class that fits the target compiles; the value passed at run time may be anything.
	param := []string{"StSolid", "StCube", "StSquare", "StUnit"}[g.rng.Intn(4)]
	target := []string{"StShape", "?StShape", "StShape|int"}[g.rng.Intn(3)]
	if g.rng.Intn(3) == 0 {
		param, target = []string{"StErr", "ValueError"}[g.rng.Intn(2)], []string{"Error", "?Error"}[g.rng.Intn(2)]
	}
	declarations = append(declarations, []string{
		"func stHold<" + param + ">(" + param + " u): string { " + target + " s = u; return \"${typeof(s)}\"; }",
		"func stHold<" + param + ">(" + param + " u): string { let f = func(): string { " + target + " s = u; return \"${typeof(s)}\"; }; return f(); }",
		"func stTake(" + target + " s): string { return \"${typeof(s)}\"; }\nfunc stHold<" + param + ">(" + param + " u): string { return stTake(u); }",
		"func stGive<" + param + ">(" + param + " u): " + target + " { return u; }\nfunc stHold(any u): string { return \"${typeof(stGive(u))}\"; }",
		"class StBox<" + param + "> { " + param + " v; func StBox(" + param + " v) { this.v = v; } func read(): string { " + target + " s = this.v; return \"${typeof(s)}\"; } }\nfunc stHold(any u): string { return StBox(u).read(); }",
		"func stHold<" + param + ">(" + param + " u): string { return \"${u instanceof " + strings.TrimSuffix(strings.TrimPrefix(target, "?"), "|int") + "}\"; }",
	}[g.rng.Intn(6)])
	g.rng.Shuffle(len(declarations), func(i, j int) { declarations[i], declarations[j] = declarations[j], declarations[i] })
	shapes := []string{"stSolid()", "stSquare()", "stUnit()"}
	errs := []string{"stValue()", "stErr()"}
	shape := func() string { return shapes[g.rng.Intn(len(shapes))] }
	value := func() string {
		values := append(append([]string{"[1]", g.intLit()}, shapes...), errs...)
		return values[g.rng.Intn(len(values))]
	}
	calls = []string{
		"io.println(stShape(" + shape() + "));",
		"StShape stS = " + shape() + "; io.println(stS.n());",
		"io.println(stMessage(" + errs[g.rng.Intn(len(errs))] + "));",
		"StShape stM = stMake(" + []string{g.intLit(), g.stringLit()}[g.rng.Intn(2)] + "); io.println(stM.n());",
		"Error stF = stFail(" + []string{g.intLit(), g.stringLit()}[g.rng.Intn(2)] + "); io.println(stF.message);",
		"any stA = stValue(); try { io.println(stShape(stA)); } catch (Error e) { io.println(e.class); io.println(e.message); }",
		"any stH = " + value() + "; try { io.println(stHold(stH)); } catch (Error e) { io.println(e.class); }",
		"any stP = " + value() + "; try { " + []string{"StShape", "StSolid", "any"}[g.rng.Intn(3)] + " stQ = " +
			[]string{"stPick(stP)", "stPick(...[stP])", "stPick(e: stP)", "stPick(c: stP)", "stPick(c: stP, k: 2)", "stPick(stP, 2)"}[g.rng.Intn(6)] +
			"; io.println(typeof(stQ)); } catch (Error e) { io.println(\"refused\"); }",
	}
	return strings.Join(declarations, "\n") + "\n", calls
}

type overloadReturn struct {
	declared, value string
	expected        []string
}

var overloadReturns = []overloadReturn{
	{"int", "7", []string{"int", "float", "decimal", "?int"}},
	{"string", "\"s\"", []string{"string", "?string"}},
	{"dict<string, int>", "{\"a\": 1}", []string{"dict<string, int>"}},
	{"list<int>", "[1, 2]", []string{"list<int>", "list"}},
	{"OrSub", "OrSub()", []string{"OrBase", "OrSub", "?OrBase", "OrBase|bool"}},
	{"OrCall", "OrCall()", []string{"OrCall", "callable", "func(int): int"}},
	{"OrLoop", "OrLoop()", []string{"OrLoop"}},
	{"?int", "8", []string{"?int", "int"}},
	{"OrBase", "OrBase()", []string{"OrBase", "?OrBase"}},
	{"?OrSub", "OrSub()", []string{"?OrSub", "OrSub", "OrBase"}},
	{"list<string>", "[\"x\"]", []string{"list<string>"}},
}

// overloadReturnBlock exercises calls whose expected type picks an overload, with argument types that differ or agree.
func (g *fuzzGen) overloadReturnBlock() (string, []string) {
	first := g.rng.Intn(len(overloadReturns))
	second := (first + 1 + g.rng.Intn(len(overloadReturns)-1)) % len(overloadReturns)
	a, b := overloadReturns[first], overloadReturns[second]
	param := []string{"int", "string", "int"}[g.rng.Intn(3)]
	decls := `class OrBase {}
class OrSub extends OrBase {}
class OrCall { func __invoke(int a): int { return a + 1; } }
class OrLoop { func __iter(): any { return [3]; } }
any orOne = 1;
` + fmt.Sprintf("func orPick(int a): %s { io.println(\"first\"); return %s; }\n", a.declared, a.value) +
		fmt.Sprintf("func orPick(%s a): %s { io.println(\"second\"); return %s; }\n", param, b.declared, b.value)
	arg := []string{"1", "orOne"}[g.rng.Intn(2)]
	var calls []string
	for _, expected := range a.expected {
		calls = append(calls, fmt.Sprintf("try { %s orA%d = orPick(%s); io.println(typeof(orA%d)); } catch (Error e) { io.println(e.class); }", expected, len(calls), arg, len(calls)))
	}
	if param == "int" {
		for _, expected := range b.expected {
			calls = append(calls, fmt.Sprintf("try { %s orB%d = orPick(%s); io.println(typeof(orB%d)); } catch (Error e) { io.println(e.class); }", expected, len(calls), arg, len(calls)))
		}
	}
	if param == "string" && (first >= 1 && first <= 3 || first == 6) {
		calls = append(calls, "try { iterable orI = orPick(1); io.println(typeof(orI)); } catch (Error e) { io.println(e.class); }")
	}
	return decls, calls
}

// overloadMethodReturnBlock exercises method calls whose expected type picks between overloads of one class or of a class and its parent.
func (g *fuzzGen) overloadMethodReturnBlock() (string, []string) {
	first := g.rng.Intn(len(overloadReturns))
	second := (first + 1 + g.rng.Intn(len(overloadReturns)-1)) % len(overloadReturns)
	a, b := overloadReturns[first], overloadReturns[second]
	param := []string{"int", "any", "int"}[g.rng.Intn(3)]
	decls := `class OrBase {}
class OrSub extends OrBase {}
class OrCall { func __invoke(int a): int { return a + 1; } }
class OrLoop { func __iter(): any { return [3]; } }
any orOne = 1;
class OrHost {
` + fmt.Sprintf(`    func pick(int a): %s { io.println("first"); return %s; }
    func pick(%s a): %s { io.println("second"); return %s; }
    static func spick(int a): %s { io.println("first"); return %s; }
    static func spick(%s a): %s { io.println("second"); return %s; }
}
class OrChild extends OrHost {
`, a.declared, a.value, param, b.declared, b.value, a.declared, a.value, param, b.declared, b.value)
	if g.rng.Intn(2) == 0 {
		decls += fmt.Sprintf("    func pick(int a): %s { io.println(\"child first\"); return %s; }\n    func pick(%s a): %s { io.println(\"child second\"); return %s; }\n", a.declared, a.value, param, b.declared, b.value)
	}
	decls += "    func up(any... xs): any { " + a.expected[0] + " r = parent.pick(" + []string{"...xs", "...xs, ...[]", "...{\"a\": xs[0]}"}[g.rng.Intn(3)] + "); return r; }\n"
	decls += "}\nOrHost orHost = OrHost();\nany orChild = OrChild();\n"
	receivers := []string{"orHost.pick(%s)", "orChild.pick(%s)", "OrChild().pick(a: %s)", "orChild.pick(...[%s])", "OrHost.spick(%s)", "OrChild.spick(%s)"}
	arg := []string{"1", "orOne"}[g.rng.Intn(2)]
	var calls []string
	for _, expected := range append(append([]string{}, a.expected...), b.expected...) {
		call := fmt.Sprintf(receivers[g.rng.Intn(len(receivers))], arg)
		calls = append(calls, fmt.Sprintf("try { %s orM%d = %s; io.println(typeof(orM%d)); } catch (Error e) { io.println(e.class); }", expected, len(calls), call, len(calls)))
	}
	calls = append(calls, fmt.Sprintf("try { io.println(typeof(orChild.up(...[%s]))); } catch (Error e) { io.println(e.class); }", arg))
	decls += "func orTyped<T>(T a, int x): string { return \"int ${T} ${typeof(a)}\"; }\nfunc orTyped<T>(T a, string x): string { return \"string ${T} ${typeof(a)}\"; }\nany orText = \"q\";\n"
	typed := []string{"(1, %s)", "(x: %s, a: 1)", "(...[1, %s])", "(orOne, %s)"}[g.rng.Intn(4)]
	written := []string{"int", "any", "decimal", "string"}[g.rng.Intn(4)]
	value := []string{"orOne", "orText"}[g.rng.Intn(2)]
	calls = append(calls, "try { io.println(orTyped<"+written+">"+fmt.Sprintf(typed, value)+"); } catch (Error e) { io.println(e.class); }")
	calls = append(calls, fmt.Sprintf("try { orChild.pick(%s); } catch (Error e) { io.println(e.class); }", arg))
	return decls, calls
}

// namedOverloadBlock exercises named calls whose names, not the ordered values, tell two overloads apart.
func (g *fuzzGen) namedOverloadBlock() (string, []string) {
	types := []string{"int", "float", "any", "decimal"}
	pick := func() string { return types[g.rng.Intn(len(types))] }
	first := fmt.Sprintf("(%s b, %s a)", pick(), pick())
	second := fmt.Sprintf("(%s d, %s b)", pick(), pick())
	pair := func(prefix, name string) string {
		return fmt.Sprintf("    %sfunc %s%s: string { return \"b=${b} a=${a}\"; }\n    %sfunc %s%s: string { return \"d=${d} b=${b}\"; }\n", prefix, name, first, prefix, name, second)
	}
	decls := "class NoHost {\n    string made;\n" + pair("", "pick") + pair("static ", "spick") + pair("", "__invoke") +
		fmt.Sprintf("    func NoHost%s { this.made = \"b=${b} a=${a}\"; }\n    func NoHost%s { this.made = \"d=${d} b=${b}\"; }\n}\n", first, second)
	arguments := []string{"b: 1, a: noOne", "a: noOne, b: 1", "b: noOne, d: noOne", "d: 1, b: 1", "noOne, a: noOne", "...{\"b\": 1, \"a\": noOne}", "b: noOne, ...{\"a\": 1}"}
	argument := func() string { return arguments[g.rng.Intn(len(arguments))] }
	decls += "class NoChild extends NoHost {\n    func NoChild(any noOne) { parent(" + argument() + "); }\n    func up(any noOne): string { return parent.pick(" + argument() + "); }\n}\n" +
		"any noOne = 1;\nNoHost noHost = NoHost(a: 1, b: 1);\nany noAny = noHost;\nlet noPick = noHost.pick;\nlet noStatic = NoHost.spick;\n"
	var calls []string
	for _, callee := range []string{"noHost.pick", "noAny.pick", "noHost?.pick", "noPick", "NoHost.spick", "noStatic", "noHost", "NoHost"} {
		made := ""
		if callee == "NoHost" {
			made = ".made"
		}
		calls = append(calls, "try { io.println("+callee+"("+argument()+")"+made+"); } catch (Error e) { io.println(e.class); }")
	}
	calls = append(calls, "try { NoChild child = NoChild(noOne); io.println(child.made); io.println(child.up(noOne)); } catch (Error e) { io.println(e.class); }")
	return decls, calls
}

// valueReturnBlock calls one pair of overloads that differ by return type directly, through values, as methods and as statics.
func (g *fuzzGen) valueReturnBlock() (string, []string) {
	values := map[string]string{"int": "5", "any": "5", "float": "2.5f", "decimal": "2.5", "string": "\"s\"", "?int": "5"}
	returns := []string{"int", "any", "float", "decimal", "string", "?int"}
	pick := func(from []string) string { return from[g.rng.Intn(len(from))] }
	wide := pick([]string{"float", "decimal"})
	first, second := pick(returns), pick(returns)
	pair := func(prefix, name string) string {
		return fmt.Sprintf("%sfunc %s(int a): %s { io.print(\"i \"); return %s; }\n%sfunc %s(%s a): %s { io.print(\"w \"); return %s; }\n", prefix, name, first, values[first], prefix, name, wide, second, values[second])
	}
	decls := pair("", "vrPick") + "class VrHost {\n" + pair("", "pick") + pair("static ", "make") + pair("", "__invoke") + "}\nclass VrChild extends VrHost {}\n" +
		"int vrInt = 3; any vrAny = 3; let vrValue = vrPick; let vrMethod = VrHost().pick; let vrStatic = VrHost.make; let vrObject = VrHost(); let VrKind = VrHost;\n"
	arguments := []string{"vrInt", "vrAny", "3", "-3", "a: vrInt", "a: 3", "...[vrInt]", "...[3]", "...{\"a\": 3}"}
	var calls []string
	for i, callee := range []string{"vrPick", "vrValue", "vrMethod", "vrStatic", "vrObject", "VrHost().pick", "VrHost.make", "VrChild.make", "VrKind.make"} {
		calls = append(calls, fmt.Sprintf("try { %s vr%d = %s(%s); io.println(vr%d); } catch (Error e) { io.println(e.class); }", pick([]string{first, second}), i, callee, pick(arguments), i))
	}
	return decls, calls
}

// genericParentBlock constructs a generic class directly, from a subclass and through a generic class in between, with matching and mismatching arguments.
func (g *fuzzGen) genericParentBlock() (string, []string) {
	pick := func(from ...string) string { return from[g.rng.Intn(len(from))] }
	parameters := pick("X a, X b", "X a, X b = 7", "?X a, X b = 7", "int a, X ...b", "X a, any b = 7", "list<X> a, X b = 7")
	value := func() string { return pick("n", "late", "3", "text") }
	arguments := func() string {
		first := value()
		if strings.HasPrefix(parameters, "list") {
			first = pick("[n]", "[late]", "late")
		}
		if strings.Contains(parameters, "...") {
			return pick(first+", "+value()+", "+value(), "...["+first+", "+value()+"]", first)
		}
		if strings.Contains(parameters, "=") && g.rng.Intn(3) == 0 {
			return pick(first, "a: "+first, "...["+first+"]", "...{\"a\": "+first+"}")
		}
		return pick(first+", "+value(), "b: "+value()+", a: "+first, "...["+first+", "+value()+"]", "...{\"b\": "+value()+", \"a\": "+first+"}")
	}
	kind := pick("int", "float", "decimal", "string", "any", "int | string")
	decls := fmt.Sprintf(`class GpBase<X> { string s = ""; func GpBase(%s) { list<X> made = []; this.s = "${typeof(a)}:${a} ${typeof(b)}:${b} ${typeof(made)}"; } }
`, parameters)
	var calls []string
	for i := range 4 {
		passed := arguments()
		signature := "(int n, any late, any text) { parent(" + passed + "); }"
		decls += fmt.Sprintf("class GpSub%d extends GpBase<%s> { func GpSub%d%s }\nclass GpMid%d<Y> extends GpBase<Y> { func GpMid%d%s }\nclass GpLow%d extends GpMid%d<%s> { func GpLow%d(int n, any late, any text) { parent(n, late, text); } }\n", i, kind, i, signature, i, i, signature, i, i, kind, i)
		for _, made := range []string{fmt.Sprintf("GpSub%d", i), fmt.Sprintf("GpMid%d<%s>", i, kind), fmt.Sprintf("GpLow%d", i)} {
			calls = append(calls, fmt.Sprintf("try { io.println(%s(3, 3, \"t\").s); } catch (Error e) { io.println(e.class); }", made))
		}
	}
	return decls, calls
}

// sharedParamNameBlock uses a type parameter named like a type of the program.
func (g *fuzzGen) sharedParamNameBlock() (string, []string) {
	pick := func(from ...string) string { return from[g.rng.Intn(len(from))] }
	decls := pick("class Spn { string s = \"c\"; static func who(): string { return \"spn\"; } }", "interface Spn { func who(): string; }", "enum Spn { One; Two; }", "type Spn = int;", "class Spn<Q> { }") + `
class SpnOther { static func who(): string { return "other"; } }
class SpnBox<Spn> { Spn v; list<Spn> l = []; func SpnBox(Spn v) { this.v = v; this.l.push(v); }
  func a(any x): any { return x instanceof Spn; }
  func b(any x): any { return x instanceof list<Spn>; }
  func c(any x): any { return x as Spn; }
  func d(any x): any { list<Spn> made = [this.v]; made.push(x as Spn); return made; }
  func e(any x): any { return "${Spn.type}"; }
  func f(any x): any { return SpnBox<Spn>(this.v).l; }
  func g(any x): any { return match (x) { case Spn s => "one"; case list<Spn> s => "list"; default => "none"; }; }
  func h(any x): any { return Spn.who(); }
  func i(any x): any { return "${Spn}"; }
  func j(any x): any { Spn s = x; return s; } }
class SpnSub extends SpnBox<string> { func SpnSub(string s) { parent(s); } }
func spnWrap<Spn>(Spn v): list<Spn> { list<Spn> out = [v]; return out; }
`
	var calls []string
	for range 6 {
		made := pick("SpnBox<int>(1)", "SpnBox<string>(\"a\")", "SpnBox(1.5)", "SpnBox<SpnOther>(SpnOther())", "SpnSub(\"s\")", "SpnBox<list<int>>([1])")
		call := fmt.Sprintf("%s.%s(%s)", made, pick("a", "b", "c", "d", "e", "f", "g", "h", "i", "j"), pick("1", "\"x\"", "[1]", "[\"x\"]", "2.5", "null", "spnWrap(3)", "spnWrap(\"w\")"))
		calls = append(calls, "try { io.println("+call+"); } catch (Error e) { io.println(e.class); }")
	}
	return decls, calls
}

// spreadHintBlock passes calls to overloads that differ by return type beside a spread.
func (g *fuzzGen) spreadHintBlock() (string, []string) {
	pick := func(from ...string) string { return from[g.rng.Intn(len(from))] }
	param := pick("ShpB", "ShpA", "?ShpB", "ShpB|int")
	own := fmt.Sprintf("%s x, int b", param)
	other := pick("", fmt.Sprintf("%s x, string b", param), fmt.Sprintf("%s x, int b, int c", param))
	member := func(prefix, name, result string) string {
		body := ") " + result + "{ io.println(\"${typeof(x)} ${b}\"); }\n"
		out := prefix + name + "(" + own + body
		if other != "" {
			out += prefix + name + "(" + other + body
		}
		return out
	}
	args := func() string {
		value := pick("shpF(1)", "shpG(1)", "shpG(2.5f)", "shpH(1)", "ShpB()")
		return "(" + fmt.Sprintf(pick("%s, ...[1]", "x: %s, ...{\"b\": 1}", "...[], x: %s, b: 1", "...[], %s, 1", "%s, ...[], b: 1", "%s, 1"), value) + ")"
	}
	decls := "class ShpA { }\nclass ShpB extends ShpA { }\n" +
		"func shpF(int n): ShpA { return ShpA(); }\nfunc shpF(int n): ShpB { return ShpB(); }\n" +
		"func shpG(int n): ShpA { return ShpA(); }\nfunc shpG(float n): ShpB { return ShpB(); }\n" +
		"func shpH(int n): ShpB { return ShpB(); }\nfunc shpH(float n): ShpA { return ShpA(); }\n" +
		member("func ", "shpTake", ": void ") +
		"class ShpC {\n" + member("func ", "ShpC", "") + member("static func ", "s", ": void ") + member("func ", "m", ": void ") + "}\n" +
		"class ShpP extends ShpC { func ShpP() { parent(ShpB(), 1); } func go(): void { parent.m" + args() + "; } }\n" +
		"class ShpQ extends ShpC { func ShpQ() { parent" + args() + "; } }\n"
	calls := []string{"try { ShpP().go(); } catch (Error e) { io.println(e.class); }", "try { ShpQ(); } catch (Error e) { io.println(e.class); }"}
	for range 5 {
		calls = append(calls, "try { "+pick("shpTake", "ShpC", "ShpC.s", "ShpP.s")+args()+"; } catch (Error e) { io.println(e.class); }")
	}
	return decls, calls
}

// typeScopeBlock builds a hierarchy whose classes draw their type parameters from few names, some of them classes.
func (g *fuzzGen) typeScopeBlock() (string, []string) {
	pool := []string{"T", "U", "TsItem", "TsOther"}
	names := func() [2]string {
		order := g.rng.Perm(len(pool))
		return [2]string{pool[order[0]], pool[order[1]]}
	}
	members := func(level int, first, second string) string {
		return fmt.Sprintf("    func has%[1]d(any v): any { return \"${v instanceof %[2]s} ${v instanceof list<%[3]s>}\"; }\n"+
			"    func take%[1]d(%[3]s v): any { return \"took ${v}\"; }\n"+
			"    func back%[1]d(any v): %[2]s { return v; }\n"+
			"    func local%[1]d(any v): any { %[3]s w = v; return w; }\n"+
			"    func cast%[1]d(any v): any { return v as %[2]s; }\n"+
			"    func pick%[1]d(any v): any { return match (v) { case %[2]s w => \"first\"; case %[3]s w => \"second\"; default => \"none\"; }; }\n"+
			"    func inner%[1]d(any v): any { let f = func(%[2]s w): any { return w instanceof %[3]s; }; return f(v); }\n"+
			"    func more%[1]d<%[4]s>(%[4]s w, %[3]s v): any { return \"${w instanceof %[4]s}\"; }\n", level, first, second, pool[g.rng.Intn(2)])
	}
	decls := "class TsItem {}\nclass TsOther extends TsItem {}\n"
	above := [2]string{"TsItem", "TsOther"}
	if g.rng.Intn(4) == 0 {
		decls += "class Ts0 {\n" + members(0, above[0], above[1]) + "}\n"
	} else {
		above = names()
		decls += fmt.Sprintf("class Ts0<%s, %s> {\n%s}\n", above[0], above[1], members(0, above[0], above[1]))
	}
	generic := strings.Contains(decls, "Ts0<")
	levels := 1 + g.rng.Intn(3)
	for level := 1; level <= levels; level++ {
		own := names()
		clause := fmt.Sprintf("Ts%d", level-1)
		if (level > 1 || generic) && g.rng.Intn(6) > 0 {
			argument := func() string {
				return []string{own[0], own[1], "list<" + own[0] + ">", "int", "TsItem"}[g.rng.Intn(5)]
			}
			clause += "<" + argument() + ", " + argument() + ">"
		}
		decls += fmt.Sprintf("class Ts%d<%s, %s> extends %s {\n%s}\n", level, own[0], own[1], clause, members(level, own[0], own[1]))
	}
	argument := func() string {
		return []string{"int", "string", "TsItem", "TsOther", "list<int>", "float"}[g.rng.Intn(6)]
	}
	decls += fmt.Sprintf("any tsObject = Ts%d<%s, %s>();\nlist<any> tsValues = [1, \"s\", 2.5f, TsItem(), TsOther(), [1] as list<int>, [TsItem()] as list<TsItem>, null];\n", levels, argument(), argument())
	var calls []string
	for level := 0; level <= levels; level++ {
		for _, call := range []string{"has%d(v)", "take%d(v)", "back%d(v)", "local%d(v)", "cast%d(v)", "pick%d(v)", "inner%d(v)", "more%d(1, v)"} {
			if g.rng.Intn(2) == 0 {
				calls = append(calls, "for (v in tsValues) { try { io.println(\"${typeof(tsObject."+fmt.Sprintf(call, level)+")}\"); } catch (Error e) { io.println(\"${e.class}\"); } }")
			}
		}
	}
	return decls, calls
}

// callSiteBlock runs each call in a loop, so that one call site meets several receivers and kinds of argument.
func (g *fuzzGen) callSiteBlock() (string, []string) {
	types := []string{"int", "float", "decimal", "string", "any", "?int", "bool", "list<int>", "list<any>", "CsArg", "callable"}
	pick := func() string { return types[g.rng.Intn(len(types))] }
	returns := []string{"string", "string", "int", "any"}
	second := []string{"", "", " = 7"}[g.rng.Intn(3)]
	pair := func(prefix, name string, least int, open bool) string {
		out, tail := "", []string{"int b" + second, "any b" + second, "int b"}
		for form, count := 0, least+g.rng.Intn(4-least); form < count; form++ {
			declared := returns[g.rng.Intn(len(returns))]
			value := fmt.Sprintf("\"%s%d ${typeof(a)} ${b}\"", name, form)
			if declared == "int" {
				value = strconv.Itoa(form)
			}
			out += fmt.Sprintf("    %sfunc %s(%s a, %s%s): %s { return %s; }\n", prefix, name, pick(), tail[g.rng.Intn(3)], strings.Repeat(", int c = 1", form%2), declared, value)
		}
		// The compiler refuses a static, parent or plain call that no overload can take.
		if open {
			out += fmt.Sprintf("    %sfunc %s(any a, any b = 7, any z = null): any { return \"%s any ${typeof(a)} ${b} ${z}\"; }\n", prefix, name, name)
		}
		return out
	}
	generic := func() string { return []string{"T", "T", pick()}[g.rng.Intn(3)] }
	decls := "class CsArg { int n = 1; }\nclass CsSub extends CsArg {}\n" +
		"class CsHost {\n" + pair("", "put", 1, true) + pair("static ", "made", 1, true) + "}\n" +
		"class CsChild extends CsHost {\n" + pair("", []string{"put", "other"}[g.rng.Intn(2)], 1, false) +
		"    func up(any v): any { return parent.put(%[1]s); }\n}\n" +
		"class CsBox<T> {\n    T held;\n    func CsBox(T held) { this.held = held; }\n" +
		fmt.Sprintf("    func put(%s a, int b): any { return \"box ${typeof(a)} ${b}\"; }\n    func put(%s a, int b%s): any { return \"wide ${typeof(a)} ${b}\"; }\n}\n", generic(), generic(), []string{"", ", int c"}[g.rng.Intn(2)]) +
		"enum CsMode {\n    On, Off;\n" + pair("", "put", 2, false) + "}\n" + strings.ReplaceAll(pair("", "csFree", 1, true), "    func", "func") +
		"list<any> csValues = [1, \"s\", 2.5f, 1.5, null, true, [1], [\"x\"], CsArg(), CsSub(), 9007199254740993, 2, 123456789012345678901234567890, csId, [] as list<int>];\n" +
		"func csId(int n): int { return n; }\n" +
		"list<any> csHosts = [CsHost(), CsChild(), CsBox<int>(1), CsBox<float>(1.5f), CsBox<string>(\"b\"), CsMode.On, CsHost(), CsMode.Off];\nlet csValue = CsHost().put;\nlet csStatic = CsHost.made;\n"
	arguments := []string{"v, 2", "b: 2, a: v", "a: v", "...[v, 2]", "...{\"b\": 2, \"a\": v}", "v, b: 2", "a: v, b: v", "...{\"a\": v, \"z\": 1}", "v, ...[2]", "v"}
	argument := func() string { return arguments[g.rng.Intn(len(arguments))] }
	decls = strings.Replace(decls, "%[1]s", argument(), 1)
	var calls []string
	for _, callee := range []string{"h.put", "h.up", "CsHost.made", "CsChild.made", "csFree", "csValue", "csStatic"} {
		hosts := "[null]"
		if strings.HasPrefix(callee, "h.") {
			hosts = "csHosts"
		}
		declared := []string{"any", "any", "string", "int", "?string"}[g.rng.Intn(5)]
		calls = append(calls, fmt.Sprintf("for (h in %s) { for (v in csValues) { try { %s r = %s(%s); io.println(\"${r}\"); } catch (Error e) { io.println(\"${e.class} ${e.message}\"); } } }", hosts, declared, callee, argument()))
	}
	return decls, calls
}

// taskRelayBlock lets the program, its tasks and tasks of those assign shared variables in a random order that one channel per step fixes.
func (g *fuzzGen) taskRelayBlock() (string, []string) {
	steps, actors := 6+g.rng.Intn(8), 2+g.rng.Intn(3)
	value := func() string {
		return []string{g.intLit(), "\"" + strconv.Itoa(g.rng.Intn(9)) + "\"", "null", "[1, 2]", "1.5f", "true"}[g.rng.Intn(6)]
	}
	ops := []func() string{
		func() string { return "trN = " + g.intLit() + ";" },
		func() string { return "trN += " + g.intLit() + ";" },
		func() string { return "trN++;" },
		func() string { return "trAny = " + value() + ";" },
		func() string { return "trText += \"" + strconv.Itoa(g.rng.Intn(9)) + "\";" },
		func() string { return "trList.push(" + g.intLit() + ");" },
		func() string { return "trList = [" + g.intLit() + "];" },
		func() string { return "trSet(" + value() + ");" },
		func() string { return "TrSub.hold(" + value() + ");" },
		func() string { return "for (v in trSteps(" + g.intLit() + ")) { trN += v; }" },
	}
	bodies := make([]strings.Builder, actors)
	late := g.rng.Intn(steps)
	for i := range steps {
		actor, op := g.rng.Intn(actors), ops[g.rng.Intn(len(ops))]()
		if g.rng.Intn(4) == 0 {
			op = "async.await(async.run(func(): void { " + op + " }));"
		}
		if i == late {
			actor, op = 0, "int trLate = "+g.intLit()+";"
		}
		fmt.Fprintf(&bodies[actor], "trTurn[%d].recv(); %s io.println(\"%d ${trLook()}\"); trTurn[%d].send(1);\n", i, op, i, i+1)
	}
	decls := `import async.channel as ch;
int trN = 0; any trAny = null; string trText = ""; list<int> trList = [];
class TrBase { static any held = 0; static func hold(any v): void { TrBase.held = v; trAny = v; } }
class TrSub extends TrBase {}
func trSteps(int n): generator<int> { trN = n; yield 1; trText = "g${trN}"; yield 2; }
func trCell(): list<any> { any own = 0; return [func(any v): void { own = v; }, func(): any { return own; }]; }
let trPair = trCell(); let trSet = trPair[0] as callable; let trGet = trPair[1] as callable;
let trTurn = [ch.Channel<int>(1) for i in 0..` + strconv.Itoa(steps) + `];
func trLook(): string { string late = "unset"; try { late = "${trLate}"; } catch (Error e) {} return "${trN} ${trAny} ${trText} ${trList} ${trGet()} ${TrBase.held} ${late}"; }
`
	var run strings.Builder
	run.WriteString("list<any> trTasks = [];\n")
	for actor := 1; actor < actors; actor++ {
		run.WriteString("trTasks.push(async.run(func(): void {\n" + bodies[actor].String() + "}));\n")
	}
	run.WriteString("trTurn[0].send(1);\n" + bodies[0].String())
	run.WriteString("for (t in trTasks) { async.await(t); }\nio.println(trLook());")
	return decls, []string{run.String()}
}

func (g *fuzzGen) program() string {
	var b strings.Builder
	b.WriteString("import io;\nimport async;\n")
	// Pick at most one structural section per program so the generated
	// declarations cannot collide; the rest of the budget is scalar
	// expressions and fault statements.
	var sectionCalls []string
	switch g.rng.Intn(41) {
	case 0:
		decls, calls := g.classBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 1:
		decls, calls := g.signatureBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 2:
		decls, calls := g.generatorBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 3:
		decls, calls := g.loopBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 4:
		decls, calls := g.collectionsBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 5:
		decls, calls := g.matchBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 6:
		decls, calls := g.closureCaptureBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 7:
		decls, calls := g.spreadArgBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 8:
		decls, calls := g.decoratedBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 9:
		decls, calls := g.methodValueBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 10:
		decls, calls := g.deferFormsBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 11:
		decls, calls := g.unionForwardBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 12:
		decls, calls := g.reflectTypesBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 13:
		decls, calls := g.globalWritesBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 14:
		decls, calls := g.arrowBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 15:
		decls, calls := g.predicateBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 16:
		decls, calls := g.explicitTypeArgsBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 17:
		decls, calls := g.enumInterfaceBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 18:
		decls, calls := g.staticWritesBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 19:
		decls, calls := g.incrementBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 22:
		decls, calls := g.typedCallableBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 20:
		decls, calls := g.compoundTargetBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 21:
		decls, calls := g.cloneBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 23:
		decls, calls := g.intWideningBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 24:
		decls, calls := g.nestedFunctionsBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 25:
		decls, calls := g.topLevelFunctionsBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 26:
		decls, calls := g.supertypeBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 27:
		decls, calls := g.overloadReturnBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 28:
		decls, calls := g.overloadMethodReturnBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 29:
		decls, calls := g.namedOverloadBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 30:
		decls, calls := g.valueReturnBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 31:
		decls, calls := g.genericParentBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 32:
		decls, calls := g.sharedParamNameBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 33:
		decls, calls := g.spreadHintBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 34:
		decls, calls := g.callSiteBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 35:
		decls, calls := g.typeScopeBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 36:
		decls, calls := g.writtenTypeBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 37:
		decls, calls := g.taskRelayBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 38:
		decls, calls := g.operatorLoopBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 39:
		decls, calls := g.retryBlock()
		b.WriteString(decls)
		sectionCalls = calls
	case 40:
		decls, calls := g.literalMarksBlock()
		b.WriteString(decls)
		sectionCalls = calls
	}
	stmts := 3 + g.rng.Intn(5)
	for i := 0; i < stmts; i++ {
		if i < len(sectionCalls) {
			b.WriteString(sectionCalls[i])
		} else if g.rng.Intn(3) == 0 {
			b.WriteString(g.faultStmt())
		} else {
			t := fuzzScalarTypes[g.rng.Intn(len(fuzzScalarTypes))]
			b.WriteString("io.println(" + g.expr(t, 3) + ");")
		}
		b.WriteByte('\n')
	}
	// Ensure all section calls run even if the statement budget was small.
	for i := stmts; i < len(sectionCalls); i++ {
		b.WriteString(sectionCalls[i])
		b.WriteByte('\n')
	}
	return b.String()
}

// operatorLoopBlock calls operator methods that print or throw from loops, under handlers that come earlier in the code.
func (g *fuzzGen) operatorLoopBlock() (string, []string) {
	pick := func(from ...string) string { return from[g.rng.Intn(len(from))] }
	limit := strconv.Itoa(1 + g.rng.Intn(4))
	rounds := strconv.Itoa(1 + g.rng.Intn(4))
	check := func(name string) string {
		return "if (this.n > " + limit + ") { throw ValueError(\"" + name + " ${this.n}\"); } "
	}
	arm := pick("return -1;", "throw RuntimeError(\"again ${e.message}\");", "opSeen++; return opSeen;")
	after := pick("", " finally { opSeen++; }", " finally { io.println(\"finally ${opSeen}\"); }")
	decls := "int opSeen = 0;\n" +
		"class OpBox {\n  int n;\n  func OpBox(int n) { this.n = n; }\n" +
		"  func __add(any o): OpBox { " + check("add") + "return OpBox(this.n + ((o as OpBox).n)); }\n" +
		"  func __mul(any o): OpBox { " + check("mul") + "return OpBox(this.n * ((o as OpBox).n)); }\n" +
		"  func __lt(any o): bool { " + check("lt") + "return this.n < ((o as OpBox).n); }\n" +
		"  func __eq(any o): bool { " + check("eq") + "return this.n == ((o as OpBox).n); }\n" +
		"  func __neg(): OpBox { " + check("neg") + "return OpBox(0 - this.n); }\n}\n" +
		"class OpSub extends OpBox {\n  func OpSub(int n) { parent(n); }\n  func __mul(any o): OpBox { opSeen++; return parent.__mul(o); }\n}\n" +
		"func opGuard(OpBox x): int { try { return opRun(x); } catch (ValueError e) { io.println(\"caught ${e.message}\"); " + arm + " }" + after + " }\n" +
		"func opOuter(OpBox x): int { try { return opGuard(x); } catch (Error e) { return -9; } }\n" +
		"io.println(\"once\");\n" +
		"func opRun(OpBox x): int {\n  OpBox total = OpBox(1);\n  int hits = 0;\n  for (int i = 0; i < " + rounds + "; i++) {\n    opSeen++;\n" +
		"    io.println(\"at ${opSeen}\");\n"
	for range 1 + g.rng.Intn(3) {
		decls += "    " + pick("total = x + total;", "total = x * total;", "if (x < OpBox(i)) { hits++; }", "if (x == OpBox(i)) { hits++; }", "hits += (-x).n;") + "\n"
	}
	decls += "  }\n  return total.n + hits;\n}\n"
	box := func() string { return pick("OpBox(", "OpSub(") + strconv.Itoa(g.rng.Intn(6)) + ")" }
	list := func() string { return "[" + box() + ", " + box() + ", " + box() + "]" }
	return decls, []string{
		"io.println(\"${" + list() + ".map(opOuter)}\");",
		"for (opx in " + list() + ") { io.println(opOuter(opx)); }",
		"io.println(" + list() + ".map(opOuter).reduce(func(int a, int b): int { return a + b; }, 0));",
		"try { io.println(opRun(" + box() + ")); } catch (Error e) { io.println(e.message); }",
		"io.println(opSeen);",
	}
}

// retryBlock throws from many kinds of instruction in loops to earlier handlers, which retry the same loop or run others.
func (g *fuzzGen) retryBlock() (string, []string) {
	pick := func(from ...string) string { return from[g.rng.Intn(len(from))] }
	fails := strconv.Itoa(1 + g.rng.Intn(3))
	at := strconv.Itoa(g.rng.Intn(4))
	onError := pick("", "io.println(\"retry ${e.message}\");", "io.println(rtLater(a, 7, 8));", "rtSeen += [1, 2].map(func(int x): int { return rtLater(x, a, 1); }).length();", "if (a > 1) { return rtLater(a, a, a); }")
	decls := "import json;\nint rtSeen = 0;\n" +
		"func rtRows(int a): generator<int> { for (int i = 0; i < 4; i++) { if (a < " + fails + " && i == " + at + ") { throw ValueError(\"row ${a}\"); } yield i; } }\n" +
		"class RtBox {\n  int n;\n  func RtBox(int n) { this.n = n; }\n" +
		"  func __bitand(any o): int { if (this.n < " + fails + " && (o as int) == " + at + ") { throw ValueError(\"bits ${this.n}\"); } return this.n; }\n" +
		"  static func check(int a, int i): int { if (a < " + fails + " && i == " + at + ") { throw ValueError(\"static ${a}\"); } return i; }\n}\n" +
		"func rtRetry(int first): int { for (int a = first; a < 4; a++) { try { return rtRun(a); } catch (Error e) { " + onError + " } } return -1; }\n" +
		"func rtRun(int a): int {\n  int n = 0;\n  int m = 1;\n"
	over := g.rng.Intn(2) == 0
	if over {
		decls += "  for (i in rtRows(a)) {\n    n++;\n"
	} else {
		decls += "  list<int> out = [];\n  for (int i = 0; i < 4; i++) {\n    n++;\n"
	}
	for k := range 1 + g.rng.Intn(3) {
		decls += "    " + pick("m = m * 3 + RtBox.check(a, i);", fmt.Sprintf("let x%d = RtBox(a) & i; m++;", k),
			"m += (json.parse(text: a < "+fails+" && i == "+at+" ? \"{\" : \"5\") as int);", "rtSeen++; m += rtSeen % 5;", "m += rtLater(i, a, m % 7);") + "\n"
	}
	if !over && g.rng.Intn(2) == 0 {
		decls += "    any v = a < " + fails + " && i == " + at + " ? \"text\" : i;\n    out.push(v);\n"
	}
	decls += "  }\n  return n * 1000 + m;\n}\n" +
		"func rtLater(int a, int b, int c): int { int t = 0; for (int i = 0; i < 3; i++) { t = t * 2 + a + b + c; } return t; }\n"
	return decls, []string{
		"io.println(rtRetry(0));",
		"io.println(\"${[0, 1, 3].map(rtRetry)}\");",
		"for (rtFrom in [2, 0]) { io.println(rtRetry(rtFrom)); }",
		"io.println(rtSeen);",
	}
}

// literalMarksBlock mixes calls that have literal arguments with overloaded calls that have none, in loops.
func (g *fuzzGen) literalMarksBlock() (string, []string) {
	pick := func(from ...string) string { return from[g.rng.Intn(len(from))] }
	decls := "class LmPage {\n  int n;\n  func LmPage(int n) { this.n = n; }\n" +
		"  func size(): int { return this.n; }\n  func size(int unit): int { return this.n * unit; }\n" +
		"  func rows(): generator<int> { yield this.n; yield 2; }\n  func wide(int a = 3, int b = 4): int { return a * b; }\n" +
		"  func one(any v): string { return \"any\"; }\n  func one(float v): string { return \"float\"; }\n" +
		"  func two(int v): string { return \"int\"; }\n  func two(float v): string { return \"float\"; }\n}\n" +
		"func lmDirect(int a): int { int t = 0; for (int i = 0; i < 2; i++) { t += a; } return t; }\n" +
		"func lmRun(list<int> xs, any page, LmPage typed, int n): string {\n  string s = \"\";\n  int t = 0;\n  for (int i = 0; i < 4; i++) {\n    bool now = i % 2 == 0;\n"
	for range 3 + g.rng.Intn(5) {
		value := pick("0", "1", "n", "now ? 1 : n", "now ? 0 : 1")
		decls += "    " + pick("t += xs.get("+pick("0", "1")+");", "xs.set(0, "+value+");", "xs.push("+value+");", "t += \"abc\".indexOf(\"c\") + xs["+pick("0", "1")+"];",
			"s += \"${page.size()} \";", "s += \"${page.size("+value+")} \";", "s += \"${page.wide()} \";", "for (r in page.rows()) { t += r; }",
			"s += \"${page.one("+value+")} \";", "s += \"${page.two("+value+")} \";", "s += \"${typed.one("+value+")} \";", "t += typed.size();", "t += lmDirect("+value+");") + "\n"
	}
	decls += "  }\n  return \"${s}${t} ${xs}\";\n}\n"
	return decls, []string{
		"io.println(lmRun([1, 2, 3], LmPage(4), LmPage(5), 9));",
		"io.println([1, 2].map(func(int x): string { return lmRun([x, x + 1], LmPage(x), LmPage(2), 7); }).join(\"/\"));",
	}
}

// writtenTypeBlock calls generic functions, methods and static methods with written types that may convert or refuse the value.
func (g *fuzzGen) writtenTypeBlock() (string, []string) {
	pick := func(from ...string) string { return from[g.rng.Intn(len(from))] }
	param := pick("T", "?T", "T|string", "list<T>")
	overloads := func(head, name string) string {
		out := fmt.Sprintf("%sfunc %s<T>(%s a, int b): string { return \"int ${T} \" + wtShow(a); }\n", head, name, param)
		if g.rng.Intn(2) == 0 {
			out += fmt.Sprintf("%sfunc %s<T>(%s a, string b): string { return \"string ${T} \" + wtShow(a); }\n", head, name, param)
		}
		return out
	}
	decls := "func wtShow(any x): string { return x instanceof list<any> ? typeof(x) : \"${typeof(x)} ${x}\"; }\n" +
		overloads("", "wtFree") +
		"class WtBase {\n" + overloads("    ", "own") + overloads("    static ", "fixed") + "}\n" +
		"class WtChild extends WtBase {\n    func up(any v): string { return parent.own<" + pick("float", "decimal", "int") + ">(v, 1); }\n}\n" +
		"let wtBase = WtBase();\nlet wtChild = WtChild();\nany wtAny = wtChild;\nlet wtBound = wtBase.own;\nlet wtStatic = WtBase.fixed;\n" +
		"list<any> wtValues = [1, 2.5f, 3.5, \"s\", 9007199254740993, null, [1], [1.5f]];\n"
	var calls []string
	for i := 0; i < 6; i++ {
		callee := pick("wtFree", "wtBase.own", "wtChild.own", "wtAny.own", "WtBase.fixed", "WtChild.fixed", "wtBound", "wtStatic")
		args := pick("(v, 1)", "(b: 1, a: v)", "(...[v, 1])", "(v, ...[1])", "(...{\"a\": v, \"b\": 1})")
		call := callee + "<" + pick("float", "decimal", "int", "string") + ">" + args
		if g.rng.Intn(6) == 0 {
			call = "wtChild.up(v)"
		}
		calls = append(calls, "for (v in wtValues) { try { io.println("+call+"); } catch (Error e) { io.println(\"refused\"); } }")
	}
	return decls, calls
}

// uncaughtProgram emits a program whose final statement throws or faults
// with nothing catching it; the rendered uncaught output (header + frame
// lines) is a guarded parity surface since 1.19.0.
func (g *fuzzGen) uncaughtProgram() string {
	var b strings.Builder
	b.WriteString("import io;\n")
	rt := func(n int) string { return "(\"" + strconv.Itoa(n) + "\".toInt())" }
	msg := g.stringLit()
	switch g.rng.Intn(11) {
	case 0: // plain call chain
		b.WriteString("func inner(int x): int { throw ValueError(" + msg + "); }\n")
		b.WriteString("func middle(int x): int { let r = inner(x + 1); return r; }\n")
		b.WriteString("io.println(\"pre\");\n")
		b.WriteString("io.println(middle(" + g.intLit() + "));\n")
	case 1: // method throw
		b.WriteString("class Boomer {\n  func work(int x): int { throw ValueError(" + msg + "); }\n}\n")
		b.WriteString("io.println(Boomer().work(" + g.intLit() + "));\n")
	case 2: // self tail recursion (collapse path)
		depth := 2 + g.rng.Intn(40)
		b.WriteString("func down(int n): int {\n  if (n == 0) { throw ValueError(" + msg + "); }\n  return down(n - 1);\n}\n")
		b.WriteString("io.println(down(" + strconv.Itoa(depth) + "));\n")
	case 3: // deferred throw
		b.WriteString("func explode() { throw ValueError(" + msg + "); }\n")
		b.WriteString("func run() {\n  defer explode();\n  io.println(\"body\");\n}\n")
		b.WriteString("run();\n")
	case 4: // runtime fault, uncaught (runtime operands defeat constant folding)
		if g.rng.Intn(2) == 0 {
			b.WriteString("let xs = [" + g.intLit() + ", " + g.intLit() + "];\n")
			b.WriteString("io.println(xs[" + rt(7+g.rng.Intn(90)) + "]);\n")
		} else {
			b.WriteString("io.println(" + rt(1+g.rng.Intn(99)) + " // " + rt(0) + ");\n")
		}
	case 5: // caught then rethrown, escaping at top level
		b.WriteString("func origin() { throw ValueError(" + msg + "); }\n")
		b.WriteString("func relay() {\n  try { origin(); } catch (ValueError e) { throw e; }\n}\n")
		b.WriteString("relay();\n")
	case 6: // decorated callable throws, uncaught (9.37 wrapper-frame + top-level-line parity)
		b.WriteString("func decoWrap(any next): any { return func(any arg): any { return next(arg); }; }\n")
		switch g.rng.Intn(3) {
		case 0:
			b.WriteString("@decoWrap\nfunc dboom(int x): int { throw ValueError(" + msg + "); }\n")
			b.WriteString("io.println(\"pre\");\n")
			b.WriteString("io.println(dboom(" + g.intLit() + "));\n")
		case 1:
			b.WriteString("class DBoom {\n  @decoWrap\n  func work(int x): int { throw ValueError(" + msg + "); }\n}\n")
			b.WriteString("io.println(\"pre\");\n")
			b.WriteString("io.println(DBoom().work(" + g.intLit() + "));\n")
		default:
			b.WriteString("class DBoom {\n  @decoWrap\n  static func swork(int x): int { throw ValueError(" + msg + "); }\n}\n")
			b.WriteString("io.println(\"pre\");\n")
			b.WriteString("io.println(DBoom.swork(" + g.intLit() + "));\n")
		}
	case 7: // bound instance method value throws, uncaught
		b.WriteString("class MvBoom {\n  func key(int n): int { throw ValueError(" + msg + "); }\n}\n")
		b.WriteString("let mv = MvBoom();\n")
		b.WriteString("let kf = mv.key;\n")
		b.WriteString("io.println(\"pre\");\n")
		b.WriteString("io.println((kf as callable)(" + g.intLit() + "));\n")
	case 8: // decorated bound instance method value throws, uncaught (9.39)
		b.WriteString("func decoWrap(any next): any { return func(int x): int { return next(x); }; }\n")
		b.WriteString("class MvDBoom {\n  @decoWrap\n  func key(int n): int { throw ValueError(" + msg + "); }\n}\n")
		b.WriteString("let mvd = MvDBoom();\n")
		b.WriteString("let dkf = mvd.key;\n")
		b.WriteString("io.println(\"pre\");\n")
		b.WriteString("io.println((dkf as callable)(" + g.intLit() + "));\n")
	case 9: // class-constructor decorator throws, uncaught (9.40)
		b.WriteString("func guard(any cls): any { return func(any... a): any { throw ValueError(" + msg + "); }; }\n")
		b.WriteString("@guard\nclass GBox {\n  int v;\n  func GBox(int v) { this.v = v; }\n}\n")
		b.WriteString("io.println(\"pre\");\n")
		b.WriteString("io.println(GBox(" + g.intLit() + "));\n")
	default: // closure throw
		b.WriteString("let f = func(int x): int { throw ValueError(" + msg + "); };\n")
		b.WriteString("io.println(f(" + g.intLit() + "));\n")
	}
	return b.String()
}

func fuzzRunBoth(source string) (evOut string, evErr error, vmOut string, vmErr error, compileErr error) {
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		return "", nil, "", nil, fmt.Errorf("parse: %s", strings.Join(p.Errors(), "; "))
	}
	var evBuf bytes.Buffer
	_, evErr = evaluator.New(&evBuf).Eval(program)
	chunk, cErr := bytecode.Compile(program, []byte(source), "fuzz")
	if cErr != nil {
		return "", nil, "", nil, fmt.Errorf("compile: %w", cErr)
	}
	var vmBuf bytes.Buffer
	stateful := evaluator.New(&vmBuf)
	loader := newHarnessLoader(&vmBuf, stateful)
	loader.SetMainChunk(chunk)
	vm := bytecode.NewVMWithModuleLoader(chunk, &vmBuf, loader)
	loader.SetMainVM(vm)
	vm.SetStatefulNativeCaller(stateful)
	stateful.SetMethodDispatcher(vm)
	vmErr = vm.Run()
	return evBuf.String(), evErr, vmBuf.String(), vmErr, nil
}

func TestParityFuzz(t *testing.T) {
	seed := int64(1)
	if s := os.Getenv("GEBLANG_FUZZ_SEED"); s != "" {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil {
			seed = v
		}
	}
	iters := 800
	if s := os.Getenv("GEBLANG_FUZZ_ITERS"); s != "" {
		if v, err := strconv.Atoi(s); err == nil {
			iters = v
		}
	}
	g := &fuzzGen{rng: rand.New(rand.NewSource(seed))}
	for i := 0; i < iters; i++ {
		wantUncaught := i%4 == 3
		var src string
		if wantUncaught {
			src = g.uncaughtProgram()
		} else {
			src = g.program()
		}
		if dir := os.Getenv("GEBLANG_FUZZ_SAVE"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("fuzz_%d_%d.gb", seed, i)), []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		evOut, evErr, vmOut, vmErr, compileErr := fuzzRunBoth(src)
		if compileErr != nil {
			t.Fatalf("generated program did not compile (seed %d, iter %d): %v\n%s", seed, i, compileErr, src)
		}
		if wantUncaught && evErr == nil {
			t.Fatalf("uncaught program did not fail (seed %d, iter %d)\n%s", seed, i, src)
		}
		if (evErr == nil) != (vmErr == nil) {
			t.Fatalf("PARITY: success/failure divergence (seed %d, iter %d)\nprogram:\n%s\neval err: %v\nvm err: %v\neval out: %q\nvm out: %q",
				seed, i, src, evErr, vmErr, evOut, vmOut)
		}
		if evErr != nil && vmErr != nil && evErr.Error() != vmErr.Error() {
			t.Fatalf("PARITY: uncaught-render divergence (seed %d, iter %d)\nprogram:\n%s\n--- eval ---\n%s\n--- vm ---\n%s",
				seed, i, src, evErr.Error(), vmErr.Error())
		}
		if evOut != vmOut {
			t.Fatalf("PARITY: stdout divergence (seed %d, iter %d)\nprogram:\n%s\neval: %q\nvm:   %q",
				seed, i, src, evOut, vmOut)
		}
	}
}
