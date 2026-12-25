package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var agreementModules = map[string]string{
	"depot.gb": `module depot;
export class Item { func plainOnly(): int { return 1; } }
export interface Seen { func seen(): string; }
export type Post = Seen;
export interface Box<T> { func get(): T; }
export type IntBox = Box<int>;
`,
	"deep/depot.gb": `module deep.depot;
export class Item { func deepOnly(): int { return 7; } }
`,
	"user.gb": `module user;
import depot as other;
import deep.depot as depot;
export func take(depot.Item item): int { return item.deepOnly(); }
export func plain(other.Item item): int { return item.plainOnly(); }
export type Deep = depot.Item;
export type Many = list<depot.Item>;
`,
}

func TestCheckAcceptsWhatTheRuntimesRun(t *testing.T) {
	dir := t.TempDir()
	writeAgreementModules(t, dir)
	for name, source := range map[string]string{
		"alias that is another module's path": `import user;
import depot as other;
import deep.depot as depot;
depot.Item item = depot.Item();
item.deepOnly();
user.Deep same = item;
user.Many many = [item];
user.take(item);
class Kid extends depot.Item implements other.Post { func seen(): string { return "k"; } }
depot.Item kid = Kid();
other.Seen seen = Kid();
user.take(Kid());
any held = item;
if (held instanceof depot.Item) { held.deepOnly(); }
match (held) { case depot.Item found => found.deepOnly(); default => 0; };
`,
		"aliases that trade module names": `import depot as shed;
import deep.depot as depot;
func f(depot.Item v): int { return v.deepOnly(); }
func g(shed.Item v): int { return v.plainOnly(); }
f(depot.Item());
g(shed.Item());
`,
		"imports made inside functions": `import depot as other;
func f(): int { import deep.depot as dd; dd.Item v = dd.Item(); return v.deepOnly(); }
func g(): int { import deep.depot as depot; depot.Item v = depot.Item(); return v.deepOnly(); }
func h(): int { import depot as dd; dd.Item v = dd.Item(); return v.plainOnly(); }
other.Item().plainOnly();
`,
		"variadic calls in typed places": `func count(int first, int ... rest): int { return first + rest.length; }
func none(string ... all): int { return all.length; }
func spare(int a, int b = 5, string ... more): int { return a + b + more.length; }
func over(string s): int { return 1; }
func over(int ... n): int { return 2; }
class Bag { func put(string k, int ... v): int { return v.length; } }
list<int> xs = [1];
int a = count(1);
int b = count(1, 2, 3);
int c = count(1, ...xs);
int d = none();
int e = none("a", "b");
int f = spare(1);
int g = spare(1, 2, "x", "y");
int h = over();
int i = over(1, 2);
int j = over("a");
int k = Bag().put("k");
int l = Bag().put("k", 1, 2);
func total(): int { return count(1, 2, 3); }
`,
		"exact overload before widening": `func num(int v): string { return "int"; }
func num(decimal v): string { return "decimal"; }
func num(float v): string { return "float"; }
func fault(Error v): string { return "Error"; }
func fault(int v): string { return "int"; }
func kind(ValueError v): string { return "value"; }
func kind(TypeError v): string { return "type"; }
class Bad extends ValueError { func Bad(string m) { parent(m); } }
string a = num(1);
string b = num(1.5);
string c = num(1.5f);
string d = fault(1);
string e = fault(Bad("x"));
string f = kind(Bad("x"));
func g(int v): string { return num(v + 1); }
`,
		"constrained type parameters": `import depot;
interface Named { func label(): string; }
interface Loud extends Named { func shout(): string; }
type Tag = Named;
class Base implements Named { func label(): string { return "b"; } }
func inner<T implements Named>(T v): string { return v.label(); }
func loud<T implements Loud>(T v): string { return inner(v); }
func tagged<T implements Tag>(T v): string { return inner(v); }
func based<T Base>(T v): string { return inner(v); }
func again<T implements Named>(T v, int n): string { if (n == 0) { return inner<T>(v); } return again(v, n - 1); }
func each<T implements Named>(list<T> vs): list<string> { return vs.map((T v) => inner(v)); }
func boxed<T implements depot.Box<int>>(T b): int { return b.get(); }
func reboxed<U implements depot.Box<int>>(U b): int { return boxed(b); }
class Shelf<T implements Named> {
    T v;
    func Shelf(T v) { this.v = v; }
    func one(): string { return inner(this.v); }
    func two<U implements Loud>(U u): string { return inner(u) + loud(u); }
}
enum Kind { One; func say<U implements Named>(U u): string { return inner(u); } }
`,
		"supertypes named through an alias": `import depot;
interface Shape<T> { func area(): T; }
type IntShape = Shape<int>;
class Tri implements IntShape { func area(): int { return 3; } }
class Sub extends Tri {}
class Three implements depot.IntBox { func get(): int { return 3; } }
Shape<int> a = Tri();
IntShape b = Sub();
depot.Box<int> c = Three();
depot.IntBox d = c;
func f(depot.IntBox b): int { return b.get(); }
f(Three());
`,
		"alias of a later alias": `class Cell {}
type First = Second;
type Second = ?Cell;
First none = null;
First some = Cell();
type Row = Line;
type Line = list<int>;
Row row = [1];
`,
	} {
		_, diags := Source(filepath.Join(dir, "main.gb"), source, classCheckOpts(dir))
		for _, d := range diags {
			if d.Severity == SeverityError {
				t.Errorf("%s: %s", name, d.String())
			}
		}
	}
}

func TestCheckReportsWhatTheRuntimesReject(t *testing.T) {
	dir := t.TempDir()
	writeAgreementModules(t, dir)
	for _, c := range []struct{ source, want string }{
		{"import depot as other;\nimport deep.depot as depot;\ndepot.Item item = other.Item();\n", "3:19: error[semantic]: cannot assign other.Item to depot.Item item"},
		{"import depot as other;\nimport deep.depot as depot;\ndepot.Item().plainOnly();\n", "3:14: error[semantic]: depot.Item has no method plainOnly"},
		{"import depot;\nfunc f(): int { import deep.depot as dd; dd.Item v = dd.Item(); return v.plainOnly(); }\n", "2:74: error[semantic]: dd.Item has no method plainOnly"},
		{"import user;\nimport depot;\nuser.Many many = [depot.Item()];\n", "3:19: error[semantic]: cannot use depot.Item as deep.depot.Item element of list many"},
		{"func count(int first, int ... rest): int { return 1; }\nint a = count();\n", "2:9: error[semantic]: no matching overload for count: got (), expected (int, ...int)"},
		{"func count(int first, int ... rest): int { return 1; }\nint a = count(1, 2, \"x\");\n", "2:9: error[semantic]: no matching overload for count: got (int, int, string), expected (int, ...int)"},
		{"func count(int first, int ... rest): int { return 1; }\nstring a = count(1, 2, 3);\n", "2:12: error[semantic]: no matching overload for count returning string"},
		{"func num(int v): string { return \"\"; }\nfunc num(decimal v): string { return \"\"; }\nstring a = num(\"x\");\n", "3:12: error[semantic]: no matching overload for num: got (string), expected (int) or (decimal)"},
		{"func num(?int v): string { return \"\"; }\nfunc num(int v): string { return \"\"; }\nstring a = num(1);\n", "3:12: error[semantic]: ambiguous overload for num returning string"},
		{"class Bad extends TypeError { func Bad(string m) { parent(m); } }\nfunc f(ValueError v): string { return \"\"; }\nstring a = f(Bad(\"x\"));\n", "3:12: error[semantic]: no matching overload for f: got (Bad), expected (ValueError)"},
		{"interface Named { func label(): string; }\nfunc inner<T implements Named>(T v): string { return v.label(); }\nfunc outer<U string>(U v): string { return inner(v); }\n", "3:44: error[semantic]: type parameter T of inner is inferred as U which does not satisfy constraint Named"},
		{"class A {}\nclass B {}\nfunc inner<T A>(T v): int { return 1; }\nclass C { func m<T B>(T v): int { return inner(v); } }\n", "4:42: error[semantic]: type parameter T of inner is inferred as T which does not satisfy constraint A"},
		{"interface Shape<T> { func area(): T; }\ntype IntShape = Shape<int>;\nclass Tri implements IntShape { func area(): int { return 3; } }\nShape<string> a = Tri();\n", "4:19: error[semantic]: cannot assign Tri to Shape<string> a"},
		{"class Cell {}\ntype First = Second;\ntype Second = ?Cell;\nFirst none = 5;\n", "4:14: error[semantic]: cannot assign int to First none"},
	} {
		_, diags := Source(filepath.Join(dir, "main.gb"), c.source, classCheckOpts(dir))
		var got []string
		for _, d := range diags {
			got = append(got, d.String())
		}
		if !strings.Contains(strings.Join(got, "\n"), "main.gb:"+c.want) {
			t.Errorf("want %q for:\n%s\ngot:\n%s", c.want, c.source, strings.Join(got, "\n"))
		}
	}
}

func writeAgreementModules(t *testing.T, dir string) {
	t.Helper()
	if err := os.Mkdir(filepath.Join(dir, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, source := range agreementModules {
		writeModule(t, dir, name, source)
	}
}
