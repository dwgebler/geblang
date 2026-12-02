package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSemanticDiagnosticsCarryPositions(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := `type IS = int | string;
let g = 0;
g = "s";
int h = 1;
h = null;
IS u = 1;
u = 2.5;
int b1 = true;
string n1 = null;
func r(): int { return false; }
func d(int x = true): void {}
interface Shape { func area(): int; }
class Sq implements Shape { func area(): string { return "x"; } }
class Dup {
    func m(int a): void {}
    func m(int b): void {}
}
enum E implements Shape { A }
func gen<T implements Shape>(T v): void {}
gen(5);
func pair<T>(T a, T b): void {}
pair(1, "x");
int c = 1 > 0 ? 1 : true;
func f(): void {
    let k = 1;
    k = "x";
}
`
	_, diags := Source(file, src, classCheckOpts(dir))
	want := map[string][2]int{
		"cannot assign string to int g":                                         {3, 1},
		"cannot assign null to int h":                                           {5, 1},
		"cannot assign decimal to int | string u":                               {7, 1},
		"cannot assign bool to int b1":                                          {8, 10},
		"cannot assign null to string n1":                                       {9, 13},
		"cannot return bool from r returning int":                               {10, 24},
		"cannot use bool default for int parameter x":                           {11, 16},
		"class Sq implements Shape but is missing compatible method area():int": {13, 7},
		"duplicate overload for method Dup.m with signature (int):void":         {16, 10},
		"enum E implements Shape but is missing compatible method area():int":   {18, 6},
		"type parameter T of gen is inferred as int which does not satisfy":     {20, 1},
		"type parameter T of pair is bound to both int and string":              {22, 1},
		"cannot assign bool to int c":                                           {23, 21},
		"cannot assign string to int k":                                         {26, 5},
	}
	for prefix, pos := range want {
		found := false
		for _, d := range diags {
			if d.Rule == "semantic" && strings.HasPrefix(d.Message, prefix) {
				found = true
				if d.Line != pos[0] || d.Column != pos[1] {
					t.Errorf("%q at %d:%d, want %d:%d", d.Message, d.Line, d.Column, pos[0], pos[1])
				}
			}
		}
		if !found {
			t.Errorf("missing diagnostic %q; got %+v", prefix, diags)
		}
	}
	for _, d := range diags {
		if d.Line == 0 {
			t.Errorf("diagnostic without a position: %+v", d)
		}
	}
}
