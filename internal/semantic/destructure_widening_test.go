package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestDestructuringAssignmentWidensIntegerLiteralsLikePlainAssignment(t *testing.T) {
	huge := "1" + strings.Repeat("0", 400)
	input := `type IF = int|float;
float f = 1.0f;
decimal d = 1.0;
?float nf = null;
IF u = 1.5f;
int k = 2;
f, d = 1, 2;
[nf, u] = [-3, 4];
{d, f} = {"d": 5, "f": true ? 6 : 7};
f = 8;
[d] = [f];
{f} = {"g": 1};
[f] = [` + huge + `];
`
	want := []string{
		"11:2: cannot assign float to decimal d",
		"12:2: cannot assign null to float f",
		"13:8: integer literal " + huge + " is too large for float",
	}
	var got []string
	for _, d := range analyzeInput(t, input) {
		got = append(got, fmt.Sprintf("%d:%d: %s", d.Line, d.Column, d.Message))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
