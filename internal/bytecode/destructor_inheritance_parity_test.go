package bytecode_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const destructorBaseModule = `module base;
import io;
export class Root { static int ended = 0; func ~Root() { Root.ended = Root.ended + 1; io.println("Root ${Root.ended}"); } }
export class Quiet extends Root {}
export class Own extends Quiet { func ~Own() { io.println("Own"); } }
export class Failing extends Root { func ~Failing() { throw ValueError("failing"); } }
export func traced(any dtor): any { return () => { io.println("<"); dtor(); io.println(">"); }; }
export func skipped(any dtor): any { return () => {}; }
export func ended(): int { return Root.ended; }
`

func TestDestructors_Subclass_RunFromTheObjectsClassUpwards(t *testing.T) {
	source := `import base; import clone; import io; import reflect; from base import traced, skipped;
class A { string n = "a"; func ~A() { io.println("A ${this.n}"); } }
class None extends A {}
class C extends None { func ~C() { io.println("C"); } }
class Between extends C { func ~Between() { io.println("before"); parent(); io.println("after"); } }
class Never extends C { func ~Never() { io.println("Never"); if (false) { parent(); } } }
class InClosure extends A { func ~InClosure() { let f = func(): void { parent(); }; io.println("InClosure"); } }
class CallsClosure extends A { func ~CallsClosure() { let f = func(): void { parent(); }; f(); } }
class Guarded extends A { func ~Guarded() { try { parent(); } finally { io.println("Guarded"); } return; } }
class Traced extends A { @traced func ~Traced() { io.println("Traced"); } }
class Skipped extends A { @skipped func ~Skipped() { io.println("never"); } }
class Far extends base.Quiet {}
class Farther extends base.Own { func ~Farther() { io.println("Farther"); } }
class First extends Farther { func ~First() { parent(); io.println("First"); } }
class Bare {}
class Lone extends Bare { func ~Lone() { parent(); io.println("Lone"); } }
class Oops extends RuntimeError { func Oops() { parent("m"); } func ~Oops() { io.println("Oops"); } }
class Worse extends Oops { func Worse() { parent(); } }
for (x in [None(), C(), Between(), Never(), InClosure(), CallsClosure(), Guarded(), Traced(), Skipped(), Far(), Farther(), First(), Lone(), Worse()]) {
    any one = x;
    io.println("- " + reflect.className(one));
    del one;
}
io.println("- static ${base.ended()}");
let copied = clone.deep(None());
copied.n = "copy";
del copied;
reflect.method(C(), "~C")();
io.println("- end");
let last = C();
`
	want := `- None
A a
- C
C
A a
- Between
before
C
A a
after
- Never
Never
- InClosure
InClosure
A a
- CallsClosure
A a
A a
- Guarded
A a
Guarded
- Traced
<
Traced
>
A a
- Skipped
A a
- Far
Root 1
- Farther
Farther
Own
Root 2
- First
Farther
Own
Root 3
First
- Lone
Lone
- Worse
Oops
- static 3
A copy
C
A a
- end
C
A a
C
A a
A a
`

	ev, vm := parityModuleOutputs(t, map[string]string{"base.gb": destructorBaseModule}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestDestructors_OneThrows_TheParentsStillRun(t *testing.T) {
	source := `import base; import io;
class A { func ~A() { io.println("A"); } }
class Throws extends A { func ~Throws() { throw ValueError("own"); } }
class Passes extends Throws { func ~Passes() { parent(); io.println("not reached"); } }
class Catches extends base.Failing { func ~Catches() { try { parent(); } catch (ValueError e) { io.println("caught ${e.message}"); } } }
class Remote extends base.Failing {}
for (x in [Throws(), Passes(), Catches(), Remote()]) {
    any one = x;
    try { del one; io.println("quiet"); } catch (ValueError e) { io.println("raised ${e.message}"); }
}
`
	want := "A\nraised own\nA\nraised own\nRoot 1\ncaught failing\nquiet\nRoot 2\nraised failing\n"

	ev, vm := parityModuleOutputs(t, map[string]string{"base.gb": destructorBaseModule}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestDestructor_ParentCallWithArguments_IsRejected(t *testing.T) {
	p := parser.New(lexer.New("class A { func ~A() {} } class B extends A { func ~B() { parent(1); } }"))

	p.ParseProgram()

	if errs := strings.Join(p.Errors(), "\n"); !strings.Contains(errs, "parent() in destructor B takes no arguments") {
		t.Fatalf("errors = %q", errs)
	}
}

func TestConstructor_ParentCallAnywhereInTheBody_RunsTheParentOnce(t *testing.T) {
	source := `import io;
class Ctx { func __enter(): Ctx { return this; } func __exit(): void {} }
class A { func A() { io.println("A"); } func hi(): string { return "hi"; } }
class InWith extends A { func InWith() { with (c = Ctx()) { parent(); } } }
class InText extends A { func InText() { string s = "${parent()}"; } }
class InPattern extends A { func InPattern() { let {a} = {"a": parent()}; } }
class InMatch extends A { func InMatch() { any x = match (1) { case 1 => parent(); default => null; }; } }
class InClosure extends A {
    func InClosure() { let f = func(): void { parent(); }; io.println("own"); f(); }
    func hi(): string { let f = () => parent.hi() + "!"; return f(); }
}
for (make in [InWith, InText, InPattern, InMatch]) { make(); io.println("-"); }
io.println(InClosure().hi());
`
	want := "A\n-\nA\n-\nA\n-\nA\n-\nA\nown\nA\nhi!\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
