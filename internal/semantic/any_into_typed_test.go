package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestAnyValuesIntoTypedTargetsAreLeftToRuntime(t *testing.T) {
	input := `type IntOrString = int|string;
func anyOf(any v): any { return v; }
class Box { any item = 1; list<any> items = [2]; }
func sources(any v, ?any nv, Box b, list<any> xs, bool yes): string {
    any local = v;
    string d1 = v;
    string d2 = local;
    string d3 = anyOf(1);
    string d4 = b.item;
    string d5 = b.items[0];
    string d6 = xs[0];
    string d7 = yes ? v : "q";
    string d8 = v ?? "q";
    string d9 = nv;
    IntOrString u = v;
    u = local;
    let l1 = "s";
    l1 = v;
    let l2 = "s";
    l2 = local;
    let l3 = "s";
    l3 = b.item;
    let l4 = "s";
    l4 = yes ? v : "q";
    let l5 = "s";
    l5 = v ?? "q";
    let l6 = "s";
    l6 = nv;
    let l7 = "s";
    l7 = anyOf(1);
    d1 = v;
    d1 = b.item;
    d1 = yes ? v : "q";
    d1 = nv;
    return v;
}
func later(any v, string p): int {
    let current = "s";
    int before = current;
    current = v;
    int after = current;
    current = 5;
    p = v;
    int fromParam = p;
    string typed = "t";
    typed = v;
    int fromTyped = typed;
    let other = "o";
    if (yes()) {
        other = v;
    }
    int afterBlock = other;
    return after + afterBlock;
}
func yes(): bool { return true; }
`
	want := []string{
		"39:18: cannot assign string to int before",
		"42:5: cannot assign int to string current",
		"44:21: cannot assign string to int fromParam",
		"47:21: cannot assign string to int fromTyped",
	}
	var got []string
	for _, d := range analyzeInput(t, input) {
		got = append(got, fmt.Sprintf("%d:%d: %s", d.Line, d.Column, d.Message))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDestructuringAnyValuesMakeLetsDynamic(t *testing.T) {
	input := `func anyOf(any v): any { return v; }
func f(any v, list<any> xs): int {
    let a = "a";
    let b = "b";
    let c = "c";
    let d = "d";
    [a] = [v];
    [b] = xs;
    [c] = anyOf([1]);
    {d} = anyOf({"d": 1});
    int na = a;
    int nb = b;
    int nc = c;
    int nd = d;
    let e = "e";
    [e] = ["x"];
    int ne = e;
    return na + nb + nc + nd + ne;
}
`
	want := []string{"17:14: cannot assign string to int ne"}
	var got []string
	for _, d := range analyzeInput(t, input) {
		got = append(got, fmt.Sprintf("%d:%d: %s", d.Line, d.Column, d.Message))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
