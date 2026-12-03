package check

import (
	"strings"
	"testing"
)

func TestPrimitiveOperandsRejectedOnFields(t *testing.T) {
	source := `import samples;

class Tag {
    string label = "t";
    func bump() { this.label += 1; }
}
class Derived extends samples.Series {
    func more() { this.totals["a"] += "x"; }
}
Tag tag = Tag();
tag.label -= "t";
samples.Series s = samples.Series();
s.points[0] *= "2";
tag.label += "ok";
s.points[0] += 1.5f;
`
	want := strings.Join([]string{
		"5:30: unsupported operands for +: string and int",
		"8:36: unsupported operands for +: decimal and string",
		"11:11: unsupported operands for -: string and string",
		"13:13: unsupported operands for *: float and string",
	}, "\n")
	if got := strings.Join(collectionWriteErrors(t, source), "\n"); got != want {
		t.Fatalf("errors:\n%s\nwant:\n%s", got, want)
	}
}
