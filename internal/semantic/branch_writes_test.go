package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func branchDiagnostics(t *testing.T, input string) string {
	t.Helper()
	var got []string
	for _, d := range analyzeInput(t, input) {
		got = append(got, fmt.Sprintf("%d:%d: %s", d.Line, d.Column, d.Message))
	}
	return strings.Join(got, "\n")
}

func TestReassignmentChecksEachBranch(t *testing.T) {
	input := `type IntOrString = int|string;
string top = "t";
top = 1 > 0 ? 5 : "q";
func writes(bool yes, any v, ?string maybe, string param): void {
    string s = "a";
    s = yes ? 5 : "q";
    s = yes ? "a" : (yes ? "b" : 1.5);
    s = maybe ?? 4;
    s = maybe ?? "ok";
    s = yes ? v : "q";
    let inferred = "x";
    inferred = yes ? "y" : 7;
    IntOrString u = 1;
    u = yes ? 2 : "z";
    u = yes ? 2.5 : "z";
    ?string n = null;
    n = yes ? null : "k";
    n = yes ? null : 9;
    n ??= yes ? "k" : 3;
    decimal d = 1.0;
    d = yes ? 1 : 2.5;
    param = yes ? param : false;
}
`
	want := strings.Join([]string{
		"3:15: cannot assign int to string top",
		"6:15: cannot assign int to string s",
		"7:34: cannot assign decimal to string s",
		"8:18: cannot assign int to string s",
		"12:28: cannot assign int to string inferred",
		"15:15: cannot assign decimal to int | string u",
		"18:22: cannot assign int to ?string n",
		"19:23: cannot assign int to ?string n",
		"22:27: cannot assign bool to string param",
	}, "\n")
	if got := branchDiagnostics(t, input); got != want {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", got, want)
	}
}

func TestCallArgumentsCheckEachBranch(t *testing.T) {
	input := `import math;
func h(string p): void {}
func two(string p, int q): void {}
func id<T>(T x): T { return x; }
func firstOf<T>(list<T> xs): int { return 0; }
func dec(decimal d): void {}
func over(int x): void {}
func over(string x): void {}
func nul(?string s): void {}
func many(string ...rest): void {}
class C {
    func C(int n) {}
}
class G<T> {
    func G(T v) {}
}
func calls(bool yes, any v, ?string maybe): void {
    h(yes ? 1 : "x");
    h(yes ? "a" : "x");
    h(maybe ?? "x");
    h(maybe ?? 3);
    h(yes ? v : "x");
    two(yes ? "a" : 1, 2);
    id(yes ? 1 : "x");
    firstOf(yes ? [1] : ["x"]);
    dec(yes ? 1 : 2.5);
    over(yes ? 1 : "x");
    over(yes ? 1 : 2.5);
    nul(yes ? null : "x");
    nul(yes ? null : 1);
    many(yes ? 1 : "x");
    C c = C(yes ? 1 : "x");
    G<int> g = G<int>(yes ? 1 : 2);
    let r = math.sqrt(yes ? "a" : 4);
    list<int> li = [];
    li.push(yes ? "a" : 1);
}
`
	want := strings.Join([]string{
		"18:5: no matching overload for h: got (int), expected (string)",
		"21:5: no matching overload for h: got (int), expected (string)",
		"23:5: no matching overload for two: got (int, int), expected (string, int)",
		"28:5: no matching overload for over: got (decimal), expected (int)",
		"30:5: no matching overload for nul: got (int), expected (?string)",
		"32:11: no matching overload for C: got (string), expected (int)",
		"34:18: math.sqrt expects number for parameter 'value', got string",
		"36:19: cannot use string as list<int>.push element of li",
	}, "\n")
	if got := branchDiagnostics(t, input); got != want {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", got, want)
	}
}
