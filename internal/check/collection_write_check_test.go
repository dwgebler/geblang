package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func collectionWriteErrors(t *testing.T, source string) []string {
	t.Helper()
	dir := t.TempDir()
	donor := "module samples;\n\nexport class Series {\n    list<float> points = [];\n    dict<string, decimal> totals = {};\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "samples.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	_, diags := Source(filepath.Join(dir, "main.gb"), source, opts)
	var got []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			got = append(got, strconv.Itoa(d.Line)+":"+strconv.Itoa(d.Column)+": "+d.Message)
		}
	}
	return got
}

func TestCollectionWriteIntLiteralRejectedOnFields(t *testing.T) {
	source := `import samples;

class Local {
    set<float> seen = {};
    func mark() { this.seen.add(1); }
}
class Derived extends samples.Series {
    func more() { this.points.push(2); }
}
samples.Series s = samples.Series();
s.points.push(3);
s.totals.set("a", 4);
Derived d = Derived();
d.points.insert(0, 5);
s.points.push(1.5f);
d.totals.set("b", 2.5);
`
	want := strings.Join([]string{
		"5:33: cannot use int as set<float>.add element of this.seen",
		"8:36: cannot use int as list<float>.push element of this.points",
		"11:15: cannot use int as list<float>.push element of s.points",
		"12:19: cannot use int as dict<string,decimal>.set value of s.totals",
		"14:20: cannot use int as list<float>.insert element of d.points",
	}, "\n")
	if got := strings.Join(collectionWriteErrors(t, source), "\n"); got != want {
		t.Fatalf("errors:\n%s\nwant:\n%s", got, want)
	}
}
