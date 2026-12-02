package transpiler_test

import (
	"strings"
	"testing"

	"geblang/internal/transpiler"
)

const wideningDiag = "cannot share an existing typed collection where a wider element type"

func wideningErrors(t *testing.T, src string) int {
	t.Helper()
	diags, _ := transpileForDiagnostics(t, src)
	n := 0
	for _, d := range diags {
		if d.Severity == transpiler.SeverityError && strings.Contains(d.Message, wideningDiag) {
			n++
		}
	}
	return n
}

func TestTypedCollectionWideningLowersToSharedView(t *testing.T) {
	cases := map[string]string{
		"callee returns param": `import io;
func keep(list<any> xs): list<any> { return xs; }
export func main() { list<int> p = [1]; io.println(keep(p)); }`,
		"callee index-assigns param": `import io;
func poke(list<any> xs) { xs[0] = 5; }
export func main() { list<int> p = [1]; poke(p); io.println(p); }`,
		"constructor stores param": `import io;
class Box { list<any> items = []; func Box(list<any> xs) { this.items = xs; } }
export func main() { list<int> p = [1]; Box b = Box(p); p[0] = 5; io.println(b.items); }`,
		"callee captures param": `import io;
func later(list<any> xs): int { let f = func(): int { return xs.length(); }; return f(); }
export func main() { list<int> p = [1]; io.println(later(p)); }`,
		"generator callee": `import io;
func each(list<any> xs): generator<any> { for (x in xs) { yield x; } }
export func main() { list<int> p = [1]; for (x in each(p)) { io.println(x); } }`,
		"dict callee deletes": `import io;
func drop(dict<string, any> d) { d.delete("a"); }
export func main() { dict<string, int> d = {"a": 1}; drop(d); io.println(d); }`,
		"local target mutated": `import io;
export func main() { list<int> p = [1]; list<any> v = p; v[0] = 2; io.println(p); }`,
		"return": `import io;
func wide(list<int> p): list<any> { return p; }
export func main() { io.println(wide([1])); }`,
		"field assignment": `import io;
class Box { list<any> items = []; }
export func main() { list<int> p = [1]; Box b = Box(); b.items = p; io.println(b.items); }`,
		"reassignment": `import io;
export func main() { list<int> p = [1]; list<any> v = []; v = p; io.println(v); }`,
		"element store": `import io;
export func main() { list<int> p = [1]; list<list<any>> rows = []; rows.push(p); io.println(rows); }`,
	}
	for name, src := range cases {
		diags, out := transpileForDiagnostics(t, src)
		for _, d := range diags {
			if d.Severity == transpiler.SeverityError {
				t.Fatalf("%s: unexpected diagnostic: %v", name, d)
			}
		}
		found := false
		for _, code := range out {
			if strings.Contains(string(code), "transpilert.ViewList(") || strings.Contains(string(code), "transpilert.ViewDict[") {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: expected a shared collection view", name)
		}
	}
}

func TestTypedCollectionWideningDiagnosesNestedAndSets(t *testing.T) {
	cases := map[string]string{
		"nested element type": `import io;
func rows(list<list<any>> xs): int { return xs.length(); }
export func main() { list<list<int>> g = [[1]]; io.println(rows(g)); }`,
		"set": `import io;
func size(set<any> s): int { return 0; }
func pass(set<int> s): int { return size(s); }
export func main() { io.println(1); }`,
	}
	for name, src := range cases {
		if got := wideningErrors(t, src); got != 1 {
			t.Fatalf("%s: expected one widening diagnostic, got %d", name, got)
		}
	}
}
