package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestDestructuringAssignmentChecksDeclaredTypes(t *testing.T) {
	input := `string a = "a";
int b = 0;
?string n = null;
list<int> xs = [1, 2];
dict<string, int> m = {"a": 1};
[a, b] = ["x", 1];
[n] = [null];
[a] = [5];
[a] = xs;
a, b = "y", "z";
{a} = m;
[a] = [null];
func f(string p): void {
    [p] = [1];
}
let [c, d] = [1, "x"];
`
	want := []string{
		"8:2: cannot assign int to string a",
		"9:2: cannot assign int to string a",
		"10:4: cannot assign string to int b",
		"11:2: cannot assign int to string a",
		"12:2: cannot assign null to string a",
		"14:6: cannot assign int to string p",
	}
	var got []string
	for _, d := range analyzeInput(t, input) {
		if strings.Contains(d.Message, "cannot assign") {
			got = append(got, fmt.Sprintf("%d:%d: %s", d.Line, d.Column, d.Message))
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
