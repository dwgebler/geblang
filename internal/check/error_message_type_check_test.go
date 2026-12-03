package check

import (
	"path/filepath"
	"testing"
)

func TestCheckNonStringErrorMessage(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := `type Text = string;
class G1 extends Error {}
class GA extends Error { func GA() { parent("anc"); } }
class GB extends GA {}
class GC extends Error { func GC(int n) {} }
func name(): string { return "n"; }
func wrap<T>(T v): any { return G1(v); }
?string maybe = null;
Text alias = "alias";
any dynamic = 5;
int count = 2;
let fine = [G1("a"), G1(name()), G1(alias), G1(dynamic), G1(maybe), G1(message: "m"), GB("b"), GC(3), RuntimeError("r"), G1()];
let a = G1(5);
let b = GB(message: 1.5);
let c = RuntimeError(true);
let d = G1(null);
let e = G1(count);
func shadowed(): any {
    let G1 = (int n) => n;
    return G1(3);
}
`
	_, diags := Source(file, src, classCheckOpts(dir))
	want := map[string]int{"G1 message must be string": 3, "GB message must be string": 1, "RuntimeError message must be string": 1}
	got := map[string]int{}
	for _, d := range diags {
		if d.Severity != SeverityError {
			continue
		}
		if _, ok := want[d.Message]; !ok {
			t.Errorf("unexpected error: %s", d.Message)
		}
		got[d.Message]++
	}
	for message, n := range want {
		if got[message] != n {
			t.Errorf("%q reported %d times, want %d", message, got[message], n)
		}
	}
}

func TestCheckNonStringParentErrorMessage(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := `class B0 extends Error {}
class GA extends Error { func GA(int n) {} }
class Plain {}
class S1 extends B0 { func S1() { parent(5); } }
class S2 extends Error { func S2() { parent(message: true); } }
class S3 extends B0 { func S3(any m) { parent(m); } }
class S4 extends B0 { func S4() { parent("ok"); } }
class S5 extends GA { func S5() { parent(3); } }
class S6 extends B0 { func S6() { parent(); } }
class S7 extends Plain { func S7() { parent(); } }
`
	_, diags := Source(file, src, classCheckOpts(dir))
	want := map[string]bool{"B0 message must be string": false, "Error message must be string": false}
	for _, d := range diags {
		if d.Severity != SeverityError {
			continue
		}
		if _, ok := want[d.Message]; !ok {
			t.Errorf("unexpected error: %s", d.Message)
		}
		want[d.Message] = true
	}
	for message, seen := range want {
		if !seen {
			t.Errorf("missing %q", message)
		}
	}
}
