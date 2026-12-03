package bytecode_test

import "testing"

const branchWritesProgram = `import io;
type IntOrString = int|string;
func attempt(string label, func body): void {
    try {
        io.println("${label}: ${body()}");
    } catch (TypeError e) {
        io.println("${label}: ${e.message}");
    }
}
func h(string p): string { return p; }
class Box {
    ?string tag = null;
    func put(string s): string { return s; }
}
func reassign(bool yes): string {
    string s = "a";
    s = yes ? 5 : "q";
    return s;
}
func inferred(bool yes): string {
    let s = "a";
    s = yes ? 5 : "q";
    return s;
}
func unionWrite(bool yes): string {
    IntOrString u = 1;
    u = yes ? 2.5 : "z";
    return "${u}";
}
func coalesce(?string maybe): string {
    string s = "a";
    s = maybe ?? 4;
    return s;
}
func fieldCoalesce(bool yes): string {
    Box b = Box();
    b.tag ??= yes ? 2 : "x";
    return "${b.tag}";
}
func widen(bool yes): string {
    decimal d = 0.5;
    d = yes ? 1 : 2.5;
    return "${d}";
}
attempt("reassign bad", func(): string { return reassign(true); });
attempt("reassign ok", func(): string { return reassign(false); });
attempt("let bad", func(): string { return inferred(true); });
attempt("let ok", func(): string { return inferred(false); });
attempt("union bad", func(): string { return unionWrite(true); });
attempt("union ok", func(): string { return unionWrite(false); });
attempt("coalesce bad", func(): string { return coalesce(null); });
attempt("coalesce ok", func(): string { return coalesce("m"); });
attempt("field bad", func(): string { return fieldCoalesce(true); });
attempt("field ok", func(): string { return fieldCoalesce(false); });
attempt("widen", func(): string { return widen(true); });
attempt("arg bad", func(): string { return h(true ? 1 : "x"); });
attempt("method arg bad", func(): string { return Box().put(true ? 1 : "x"); });
attempt("arg ok", func(): string { return h(false ? 1 : "x"); });
`

func TestBranchWritesRejectedAtRuntimeParity(t *testing.T) {
	ev, vm := parityOutputs(t, branchWritesProgram)
	want := `reassign bad: type error: cannot assign int to string
reassign ok: q
let bad: inferred expects string return, got int
let ok: q
union bad: type error: cannot assign decimal to int | string
union ok: z
coalesce bad: type error: cannot assign int to string
coalesce ok: m
field bad: cannot assign int to ?string field Box.tag
field ok: x
widen: 1.0
arg bad: h expects string for parameter 'p', got int
method arg bad: Box.put expects string for parameter 's', got int
arg ok: x
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
