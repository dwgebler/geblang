package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func indexWriteErrors(t *testing.T, source string) []string {
	t.Helper()
	dir := t.TempDir()
	donor := "module shelf;\n\nexport list<string> names = [\"a\"];\nexport dict<string, int> counts = {};\n" +
		"export class Base {\n    list<string> tags = [];\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "shelf.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	_, diags := Source(filepath.Join(dir, "main.gb"), source, opts)
	var out []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			out = append(out, strings.Join([]string{strconv.Itoa(d.Line), strconv.Itoa(d.Column), d.Message}, ":"))
		}
	}
	return out
}

func TestIndexWritesCheckElementTypes(t *testing.T) {
	source := `import shelf;
from shelf import counts;
class Box {
    list<string> items = [];
    dict<string, list<int>> nested = {};
    func put(int i): void {
        this.items[i] = i;
    }
}
class Child extends shelf.Base {}
func param(list<string> p, string ...rest): void {
    p[0] = 1;
    rest[0] = 2;
}
func run(bool c, ?string maybe): void {
    list<string> l = ["x"];
    l[0] = 1;
    dict<string, string> d = {};
    d["a"] = 1;
    d[2] = "b";
    list<int> n = [1];
    n[0] += 1.5;
    list<?string> o = [null];
    o[0] ??= 1;
    Box().nested["k"][0] = "s";
    shelf.names[0] = 1;
    counts["x"] = "s";
    Child().tags[0] = 3;
    list<float> f = [1.0f];
    f[0] = 2;
    list<decimal> dec = [1.0];
    dec[0] = 3;
    l[0] = null;
    list<int | string> u = [1];
    u[0] = 1.5;
    l[0] = c ? "y" : 4;
    l[0] = maybe ?? 5;
    for (list<string> row in [["a"]]) {
        row[0] = true;
    }
}
`
	want := []string{
		"7:25:cannot assign int to list<string>",
		"12:12:cannot assign int to list<string>",
		"13:15:cannot assign int to list<string>",
		"17:12:cannot assign int to list<string>",
		"19:14:cannot assign int to dict<string, string>",
		"20:7:cannot use int key in dict<string, string>",
		"22:5:cannot assign decimal to list<int>",
		"24:14:cannot assign int to list<?string>",
		"25:28:cannot assign string to list<int>",
		"26:22:cannot assign int to list<string>",
		"27:19:cannot assign string to dict<string, int>",
		"28:23:cannot assign int to list<string>",
		"30:12:cannot assign int to list<float>",
		"32:14:cannot assign int to list<decimal>",
		"33:12:cannot assign null to list<string>",
		"35:12:cannot assign decimal to list<int | string>",
		"36:22:cannot assign int to list<string>",
		"37:21:cannot assign int to list<string>",
		"39:18:cannot assign bool to list<string>",
	}
	if got := indexWriteErrors(t, source); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("errors:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestIndexWritesLeaveRuntimeCheckedCases(t *testing.T) {
	source := `import shelf;
class Animal {}
class Dog extends Animal {}
class Holder<T> {
    list<T> items = [];
    func put(T v): void {
        this.items[0] = v;
    }
}
func generic<T>(list<T> xs, T v): void {
    xs[0] = v;
}
func run(any v): void {
    list<string> l = ["x"];
    l[0] = v;
    l[0] = "y";
    let inferred = ["x"];
    inferred[0] = 1;
    any dyn = ["x"];
    dyn[0] = 1;
    list<Animal> zoo = [];
    zoo[0] = Dog();
    list<?int> ni = [1];
    ni[0] = null;
    list<int> li = [1];
    li[0] += 1;
    dict<string, int> counts = {};
    counts["a"] ??= 0;
    list<list<int>> ll = [[1]];
    ll[0] = [];
    list<callable> fs = [];
    fs[0] = func(): int { return 1; };
    dict<string, any> anyd = {};
    anyd["k"] = 1;
    string[] arr = ["a"];
    arr[0] = "b";
}
`
	if got := indexWriteErrors(t, source); len(got) != 0 {
		t.Fatalf("unexpected errors:\n%s", strings.Join(got, "\n"))
	}
}
