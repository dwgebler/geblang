package check

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"geblang/internal/modules"
)

func aliasedConstructorErrors(t *testing.T, source string) []string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"two.gb": `module two;
export class Part {}
export class SubPart extends Part {}
export class Req {
    string n;
    func Req(string n, Part p) { this.n = n; }
    func Req(float f) { this.n = "f"; }
    func Req(list<Part> ps, bool deep = false) { this.n = "ps"; }
}
export class Box<T> { T v; func Box(T v) { this.v = v; } }
export class Bare {}
export class Heir extends Bare {}
`,
		"facade.gb": `module facade;
import two;
from two import Heir as Child;
export type Request = two.Req;
export type Part = two.Part;
export type SubPart = two.SubPart;
export type Box = two.Box;
export type IntBox = two.Box<int>;
export type Bare = two.Bare;
export type Heir = Child;
export type Num = int;
export class Req { func Req(int only) {} }
export type Own = Req;
`,
		"deep.gb": "module deep;\nimport facade;\nexport type Request = facade.Request;\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), source, Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true})
	var out []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			out = append(out, fmt.Sprintf("%d: %s", d.Line, d.Message))
		}
	}
	return out
}

func TestAliasedConstructor_ValidCallsAreAccepted(t *testing.T) {
	got := aliasedConstructorErrors(t, `import facade;
import deep;
from facade import Request, Part as Piece;
let a = facade.Request("x", facade.Part());
let b = facade.Request("x", facade.SubPart());
let c = facade.Request(3);
let d = facade.Request([Piece()], deep: true);
let e = deep.Request(p: Piece(), n: "x");
let f = Request("x", Piece());
let g = facade.Box("x");
let h = facade.Box<int>(1);
let i = facade.Bare();
let j = facade.Heir();
let k = facade.Own(1);
any v = 1;
let l = facade.Request(v, Piece());
`)

	if len(got) != 0 {
		t.Fatalf("unexpected %q", got)
	}
}

func TestAliasedConstructor_WrongArgumentsAreReported(t *testing.T) {
	got := aliasedConstructorErrors(t, `import facade; import two;
import deep;
from facade import Request;
let a = facade.Request("x", 4);
let b = facade.Request();
let c = deep.Request("x", two.Bare());
let d = Request(true);
let e = facade.Request(name: "x");
let f = facade.Box(1, 2);
let g = facade.Bare(1);
let h = facade.Heir(1);
let i = facade.Own("x");
`)

	want := []string{
		"4: no matching overload for facade.Request: got (string, int)",
		"5: no matching overload for facade.Request: got ()",
		"6: no matching overload for deep.Request: got (string, two.Bare)",
		"7: no matching overload for Request: got (bool)",
		"8: no matching overload for facade.Request: got (name: string)",
		"9: no matching overload for facade.Box: got (int, int)",
		"10: no matching overload for facade.Bare: got (int)",
		"11: no matching overload for facade.Heir: got (int)",
		"12: facade.Own expects int for parameter 'only', got string",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestAliasedConstructor_AliasThatIsNotAClassValueKeepsItsOwnError(t *testing.T) {
	got := aliasedConstructorErrors(t, "import facade;\nlet a = facade.IntBox(1, 2);\nlet b = facade.Num(1, 2);\n")

	want := []string{"2: facade has no exported member IntBox", "3: facade has no exported member Num"}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
