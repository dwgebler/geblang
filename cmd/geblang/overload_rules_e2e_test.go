package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runEveryWay returns the output of app.gb's main uncached, cached, without the VM and as a built program.
func runEveryWay(t *testing.T, files map[string]string) map[string]string {
	t.Helper()
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	project := t.TempDir()
	files["geblang.yaml"] = "name: rules\nversion: 0.0.0\n"
	files["runner.gb"] = "import app;\napp.main();\n"
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(project, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(path string, args ...string) string {
		cmd := exec.Command(path, args...)
		cmd.Dir = project
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
		return string(output)
	}
	built := filepath.Join(project, "rules")
	outputs := map[string]string{
		"first run":  run(bin, "--vm-strict", "runner.gb"),
		"cached run": run(bin, "--vm-strict", "runner.gb"),
		"evaluator":  run(bin, "--disable-vm", "runner.gb"),
	}
	run(bin, "build", "--entry", "app", "--out", built, ".")
	outputs["built"] = run(built)
	return outputs
}

func TestTiedLiteralsRunTheFloatOverloadCachedAndBuilt(t *testing.T) {
	want := "own float\nown float\nown float\nown float\nfloat\nfloat\n"

	outputs := runEveryWay(t, map[string]string{
		"donor.gb": `module donor;
export class Far {
    string made = "";
    func Far(int a) { this.made = "int"; }
    func Far(any a) { this.made = "any"; }
    func Far(float a) { this.made = "float"; }
    func k(int a): string { return "far int"; }
    func k(any a): string { return "far any"; }
    static func s(int a): string { return "far int"; }
    static func s(any a): string { return "far any"; }
}
`,
		"app.gb": `module app;
import donor;
import io;
class Near extends donor.Far {
    func Near() { parent(a: 1); }
    func k(float a): string { return "own float"; }
    static func s(float a): string { return "own float"; }
}
class Low extends Near { func up(): string { return parent.k(a: 1); } }
export func main(): void {
    io.println(Near().k(1));
    io.println(Near().k(a: 1));
    io.println(Near.s(a: 1));
    io.println(Low().up());
    io.println(Near().made);
    io.println(donor.Far(a: 1).made);
}
`,
	})

	for way, output := range outputs {
		if output != want {
			t.Errorf("%s: output %q, want %q", way, output, want)
		}
	}
}

func TestWrittenTypeArgumentsCachedAndBuilt(t *testing.T) {
	want := "string any\nint string\nstring any\n1 as any\none expects string for parameter 'a', got int\nFar.m expects string for parameter 'a', got int\n"

	outputs := runEveryWay(t, map[string]string{
		"donor.gb": `module donor;
export class Far {
    func m<T>(T a, int x): string { return "int ${T}"; }
    func m<T>(T a, string x): string { return "string ${T}"; }
    static func s<T>(T a, int x): string { return "int ${T}"; }
    static func s<T>(T a, string x): string { return "string ${T}"; }
}
`,
		"app.gb": `module app;
import donor;
import io;
class Near extends donor.Far { func up(any a, any x): any { return parent.m<string>(a, x); } }
func one<T>(T a): string { return "${a} as ${T}"; }
export func main(): void {
    any n = 1;
    any s = "s";
    io.println(donor.Far().m<any>(n, s));
    io.println(Near().up(s, n));
    io.println(Near.s<any>(n, s));
    io.println(one<any>(...[n]));
    try { io.println(one<string>(...[n])); } catch (TypeError e) { io.println(e.message); }
    try { io.println(Near().up(n, n)); } catch (TypeError e) { io.println(e.message); }
}
`,
	})

	for way, output := range outputs {
		if output != want {
			t.Errorf("%s: output %q, want %q", way, output, want)
		}
	}
}

func TestOwnOverloadBeforeImportedParentCachedAndBuilt(t *testing.T) {
	want := "own\nown\nown\n"

	outputs := runEveryWay(t, map[string]string{
		"donor.gb": `module donor;
export class Far {
    func k(float a, float b): string { return "far"; }
    static func s(float a, float b): string { return "far"; }
}
`,
		"app.gb": `module app;
import donor;
import io;
class Near extends donor.Far {
    func k(float a, any b): string { return "own"; }
    static func s(float a, any b): string { return "own"; }
}
class Low extends Near { func up(int n): string { return parent.k(n, 1); } }
export func main(): void {
    int n = 1;
    io.println(Near().k(n, 1));
    io.println(Near.s(n, 1));
    io.println(Low().up(n));
}
`,
	})

	for way, output := range outputs {
		if output != want {
			t.Errorf("%s: output %q, want %q", way, output, want)
		}
	}
}

func TestNamedConstructorCachedAndBuilt(t *testing.T) {
	want := "names\nnames\nnames\nnames\nplain\n"

	outputs := runEveryWay(t, map[string]string{
		"donor.gb": `module donor;
export class Far {
    string s;
    func Far(float b, int a) { this.s = "names"; }
    func Far(int d, int b) { this.s = "plain"; }
}
`,
		"app.gb": `module app;
import donor;
import io;
class Near {
    string s;
    func Near(float b, int a) { this.s = "names"; }
    func Near(int d, int b) { this.s = "plain"; }
}
class NearChild extends Near { func NearChild(int n) { parent(b: n, a: n); } }
class FarChild extends donor.Far { func FarChild(int n) { parent(b: n, a: n); } }
export func main(): void {
    int n = 1;
    io.println(Near(b: n, a: n).s);
    io.println(donor.Far(b: n, a: n).s);
    io.println(NearChild(n).s);
    io.println(FarChild(n).s);
    io.println(Near(n, n).s);
}
`,
	})

	for way, output := range outputs {
		if output != want {
			t.Errorf("%s: output %q, want %q", way, output, want)
		}
	}
}

func TestNamedCallsCachedAndBuilt(t *testing.T) {
	want := strings.Repeat("names\n", 9) + "plain\n"

	outputs := runEveryWay(t, map[string]string{
		"donor.gb": `module donor;
export class Far {
    func k(float b, int a): string { return "names"; }
    func k(int d, int b): string { return "plain"; }
    static func s(float b, int a): string { return "names"; }
    static func s(int d, int b): string { return "plain"; }
}
`,
		"app.gb": `module app;
import donor;
import io;
class Near {
    func k(float b, int a): string { return "names"; }
    func k(int d, int b): string { return "plain"; }
    static func s(float b, int a): string { return "names"; }
    static func s(int d, int b): string { return "plain"; }
}
class NearChild extends Near { func up(int n): string { return parent.k(b: n, a: n); } }
class FarChild extends donor.Far { func up(int n): string { return parent.k(b: n, a: n); } }
export func main(): void {
    int n = 1;
    let near = Near().k;
    let far = donor.Far().k;
    io.println(Near().k(b: n, a: n));
    io.println(Near.s(b: n, a: n));
    io.println(donor.Far().k(b: n, a: n));
    io.println(donor.Far.s(b: n, a: n));
    io.println(NearChild().up(n));
    io.println(FarChild().up(n));
    io.println(FarChild.s(...{"b": n, "a": n}));
    io.println(near(b: n, a: n));
    io.println(far(b: n, a: n));
    io.println(Near().k(n, n));
}
`,
	})

	for way, output := range outputs {
		if output != want {
			t.Errorf("%s: output %q, want %q", way, output, want)
		}
	}
}

func TestExpectedTypeThroughValuesCachedAndBuilt(t *testing.T) {
	want := strings.Repeat("0.5\n", 9)

	outputs := runEveryWay(t, map[string]string{
		"donor.gb": `module donor;
export func f(int a): string { return "int"; }
export func f(float a): decimal { return 0.5; }
export class Far {
    static func s(int a): string { return "int"; }
    static func s(float a): decimal { return 0.5; }
}
`,
		"app.gb": `module app;
import donor;
import io;
class Near extends donor.Far {
    static func s(bool a): decimal { return 1.5; }
    func __invoke(int a): string { return "int"; }
    func __invoke(float a): decimal { return 0.5; }
}
func show(decimal d): void { io.println(d); }
export func main(): void {
    let K = Near;
    let f = donor.f;
    let s = Near.s;
    let o = Near();
    show(K.s(1));
    show(K.s(a: 1));
    show(K.s(...[1]));
    show(K.s(...{"a": 1}));
    show(donor.f(1));
    show(f(1));
    show(s(a: 1));
    show(o(1));
    show(o(...[1]));
}
`,
	})

	for way, output := range outputs {
		if output != want {
			t.Errorf("%s: output %q, want %q", way, output, want)
		}
	}
}

func TestGenericParentConstructorCachedAndBuilt(t *testing.T) {
	want := strings.Repeat("float float float\n", 6)

	outputs := runEveryWay(t, map[string]string{
		"donor.gb": `module donor;
export class Far<X> {
    string s = "";
    func Far(X b, X c = 7) { this.s = "${X} ${typeof(b)} ${typeof(c)}"; }
}
export class FarSub extends Far<float> { func FarSub(int n) { parent(n); } }
`,
		"app.gb": `module app;
import donor;
import io;
class Near<X> {
    string s = "";
    func Near(X b, X c = 7) { this.s = "${X} ${typeof(b)} ${typeof(c)}"; }
}
class A extends Near<float> { func A(int n) { parent(n); } }
class B extends donor.Far<float> { func B(int n) { parent(b: n); } }
class M<Y> extends donor.Far<Y> { func M(int n) { parent(...[n]); } }
class C extends M<float> { func C(int n) { parent(n); } }
export func main(): void {
    int n = 3;
    io.println(Near<float>(n).s);
    io.println(donor.Far<float>(n).s);
    io.println(donor.FarSub(n).s);
    io.println(A(n).s);
    io.println(B(n).s);
    io.println(C(n).s);
}
`,
	})

	for way, output := range outputs {
		if output != want {
			t.Errorf("%s: output %q, want %q", way, output, want)
		}
	}
}

func TestTypeParameterHidesTypeCachedAndBuilt(t *testing.T) {
	const want = "[\"a\"] true false string\n[1] true false int\n"

	outputs := runEveryWay(t, map[string]string{
		"donor.gb": `module donor;
export class Item { static func who(): string { return "class"; } }
export class Box<Item> {
    list<Item> all = [];
    func add(Item v): list<Item> { this.all.push(v); return this.all; }
    func fits(any v): bool { return v instanceof list<Item>; }
    func kind(): string { return "${Item.type}"; }
}
`,
		"app.gb": `module app;
import donor;
import io;
from donor import Item;
class Near<Item> extends donor.Box<Item> {
    func show(Item v, any other): void {
        list<Item> all = this.add(v);
        io.println("${all} ${all instanceof list<Item>} ${other instanceof list<Item>} ${Item.type}");
    }
}
export func main(): void {
    Near<string>().show("a", [1]);
    donor.Box<int> box = donor.Box<int>();
    io.println("${box.add(1)} ${box.fits([2])} ${box.fits(["a"])} ${box.kind()}");
}
`,
	})

	for way, output := range outputs {
		if output != want {
			t.Errorf("%s: output %q, want %q", way, output, want)
		}
	}
}
