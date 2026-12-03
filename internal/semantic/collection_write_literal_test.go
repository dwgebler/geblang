package semantic_test

import (
	"strings"
	"testing"
)

func TestCollectionWritesDoNotWidenIntLiterals(t *testing.T) {
	input := `func pad(): void {
    list<int> unused = [];
    unused.push(1);
}
func writes(list<int> ints, list<?int> maybes, ?int maybe): void {
    list<float> f = [];
    f.push(1);
    f.append(-2);
    f.prepend(3);
    f.unshift(4);
    f.insert(0, 5);
    f.set(0, 6);
    f.fill(7, 1);
    f.extend([1.5f, 8]);
    f.extend(ints);
    list<decimal> d = [];
    d.push(1);
    list<?float> nf = [];
    nf.push(2);
    list<string | float> su = [];
    su.push(3);
    su.push(true);
    list<int | string> iu = [];
    iu.push(maybe);
    iu.extend(maybes);
    set<float> s = {};
    s.add(4);
    dict<string, float> dv = {};
    dv.set("a", 5);
    dv.insert("b", 6);
    dict<float, int> dk = {};
    dk.set(7, 1);
    list<int> other = [];
    other.push(8);
    list<float> lit = [1.5f, 9];
    set<decimal> slit = {1.5, 10};
    dict<string, float> dlit = {"a": 1.5f, "b": 11};
}
`
	want := strings.Join([]string{
		"7:12: cannot use int as list<float>.push element of f",
		"8:14: cannot use int as list<float>.append element of f",
		"9:15: cannot use int as list<float>.prepend element of f",
		"10:15: cannot use int as list<float>.unshift element of f",
		"11:17: cannot use int as list<float>.insert element of f",
		"12:14: cannot use int as list<float>.set element of f",
		"13:12: cannot use int as list<float>.fill element of f",
		"14:21: cannot use int as list<float>.extend element of f",
		"15:14: cannot use int as list<float>.extend element of f",
		"17:12: cannot use int as list<decimal>.push element of d",
		"19:13: cannot use int as list<?float>.push element of nf",
		"21:13: cannot use int as list<string | float>.push element of su",
		"22:13: cannot use bool as list<string | float>.push element of su",
		"24:13: cannot use ?int as list<int | string>.push element of iu",
		"25:15: cannot use ?int as list<int | string>.extend element of iu",
		"27:11: cannot use int as set<float>.add element of s",
		"29:17: cannot use int as dict<string,float>.set value of dv",
		"30:20: cannot use int as dict<string,float>.insert value of dv",
		"32:12: cannot use int as dict<float,int>.set key of dk",
		"35:30: cannot use int as float element of list lit",
		"36:31: cannot use int as decimal element of set slit",
		"37:49: cannot use int as float value of dict dlit",
	}, "\n")
	if got := branchDiagnostics(t, input); got != want {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", got, want)
	}
}

func TestCollectionWritesAcceptMatchingElements(t *testing.T) {
	input := `class Box<T> {
    list<T> items = [];
    func add(T v) { this.items.push(v); }
}
func writes(list<float> more, any v): void {
    list<float> f = [];
    f.push(1.5f);
    f.push(v);
    f.extend(more);
    f.extend([2.5f]);
    list<int | float> n = [];
    n.push(1);
    list<?float> nf = [];
    nf.push(null);
    list<decimal> d = [];
    d.push(1.5);
    dict<string, float> dv = {};
    dv.set("a", 2.0f);
    Box<float> b = Box<float>();
    b.add(2.5f);
    b.items.push(3.5f);
    float scalar = 2;
}
`
	if got := branchDiagnostics(t, input); got != "" {
		t.Fatalf("unexpected diagnostics:\n%s", got)
	}
}
