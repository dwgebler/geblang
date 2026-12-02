package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/modules"
)

const callResultDonor = `module results_donor;

export class Box {
    func give(): Box { return Box(); }
    func count(): int { return 1; }
    static func make(): Box { return Box(); }
}

export class Holder {
    int slot = 0;
    static int shared = 0;
    func take(): int { return 1; }
}

export func mk(): Box { return Box(); }
export func label(): string { return "s"; }
`

func callResultDiagnostics(t *testing.T, source string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "results_donor.gb"), []byte(callResultDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	_, diags := Source(filepath.Join(dir, "main.gb"), source, opts)
	var got []string
	for _, d := range diags {
		got = append(got, d.String()[strings.Index(d.String(), "main.gb:")+len("main.gb:"):])
	}
	return got
}

const callResultLocal = `class Box {
    func give(): Box { return Box(); }
    func maybe(): ?Box { return null; }
    static func make(): Box { return Box(); }
}
class Sub extends Box {}
func mk(): Box { return Box(); }
class H {
    int slot = 0;
    static int s = 0;
}
class K extends H {}
`

func TestCheckReportsCallResultsIntoTypedTargets(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{"H h = H();\nh.slot = mk();", "14:3: error[semantic]: cannot assign Box to int field H.slot"},
		{"H h = H();\nh.slot = Box().give();", "14:3: error[semantic]: cannot assign Box to int field H.slot"},
		{"H h = H();\nh.slot = Box().maybe();", "14:3: error[semantic]: cannot assign ?Box to int field H.slot"},
		{"K k = K();\nk.slot = Box.make();", "14:3: error[semantic]: cannot assign Box to int field K.slot"},
		{"H.s = Box().give();", "13:3: error[semantic]: cannot assign Box to int field H.s"},
		{"H.s = mk();", "13:3: error[semantic]: cannot assign Box to int field H.s"},
		{"class C { int f = \"s\"; }", "13:15: error[semantic]: cannot assign string to int field C.f"},
		{"class C { static int f = \"s\"; }", "13:22: error[semantic]: cannot assign string to int field C.f"},
		{"class C { int f = mk(); }", "13:15: error[semantic]: cannot assign Box to int field C.f"},
		{"class C { static int f = Box.make(); }", "13:22: error[semantic]: cannot assign Box to int field C.f"},
		{"class C { int f = Sub().give(); }", "13:15: error[semantic]: cannot assign Box to int field C.f"},
		{"int v = Box().give();", "13:15: error[semantic]: cannot assign Box to int v"},
		{"Sub b = Sub();\nstring v = b.give();", "14:14: error[semantic]: cannot assign Box to string v"},
		{"int v = 0;\nv = Box().give();", "14:11: error[semantic]: cannot assign Box to int v"},
		{"func r(): int { return Box().give(); }", "13:30: error[semantic]: cannot return Box from r returning int"},
	}
	for _, tc := range cases {
		got := callResultDiagnostics(t, callResultLocal+tc.src+"\n")
		if len(got) != 1 || got[0] != tc.want {
			t.Fatalf("%q: expected only %q, got %q", tc.src, tc.want, got)
		}
	}
	if got := callResultDiagnostics(t, callResultLocal+"class T extends H {\n    func fill(): void { this.slot = Sub().give(); }\n}\n"); len(got) != 1 || got[0] != "14:30: error[semantic]: cannot assign Box to int field T.slot" {
		t.Fatalf("this receiver: got %q", got)
	}
}

func TestCheckReportsCrossModuleCallResultsIntoTypedTargets(t *testing.T) {
	head := "import results_donor as donor;\nfrom results_donor import Box, Holder, mk;\nclass Local extends donor.Holder {}\n"
	cases := []struct {
		src  string
		want string
	}{
		{"donor.Holder h = donor.Holder();\nh.slot = donor.mk();", "5:3: error[semantic]: cannot assign donor.Box to int field donor.Holder.slot"},
		{"Holder h = Holder();\nh.slot = mk();", "5:3: error[semantic]: cannot assign Box to int field Holder.slot"},
		{"Local l = Local();\nl.slot = Box().give();", "5:3: error[semantic]: cannot assign Box to int field Local.slot"},
		{"donor.Holder.shared = donor.Box.make();", "4:14: error[semantic]: cannot assign Box to int field donor.Holder.shared"},
		{"int v = donor.mk();", "4:15: error[semantic]: cannot assign donor.Box to int v"},
		{"int v = donor.label();", "4:15: error[semantic]: cannot assign string to int v"},
		{"string v = Local().take();", "4:20: error[semantic]: cannot assign int to string v"},
		{"int v = Box.make();", "4:13: error[semantic]: cannot assign Box to int v"},
		{"func r(): string { return donor.Box().count(); }", "4:39: error[semantic]: cannot return int from r returning string"},
		{"class C { int f = donor.mk(); }", "4:15: error[semantic]: cannot assign donor.Box to int field C.f"},
	}
	for _, tc := range cases {
		got := callResultDiagnostics(t, head+tc.src+"\n")
		if len(got) != 1 || got[0] != tc.want {
			t.Fatalf("%q: expected only %q, got %q", tc.src, tc.want, got)
		}
	}
	aliased := "import results_donor as donor;\nint v = donor.Box.make();\nint w = donor.Box().give();\n"
	want := []string{"2:19: error[semantic]: cannot assign donor.Box to int v", "3:21: error[semantic]: cannot assign donor.Box to int w"}
	if got := callResultDiagnostics(t, aliased); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("alias-qualified results: got %q", got)
	}
}

func TestCheckStaysSilentOnCallResultsThatMayFit(t *testing.T) {
	source := `interface Shape { func area(): int; }
class Animal {}
class Dog extends Animal {}
class Sq implements Shape { func area(): int { return 1; } }
func wrap(func f): func { return f; }
class Gen<T> {
    T item;
    func Gen(T item) { this.item = item; }
    func get(): T { return this.item; }
    func pick<U>(U u): U { return u; }
}
class Zoo {
    Dog pet = Dog();
    func any(): Animal { return Dog(); }
    func dog(): Dog { return Dog(); }
    func maybe(): ?Dog { return null; }
    func nothing(): void {}
    func n(): int { return 1; }
    func n(int a): string { return "s"; }
    func shape(): Shape { return Sq(); }
    func loose(): any { return 1; }
    @wrap
    func wrapped(): Dog { return Dog(); }
    async func later(): Dog { return Dog(); }
    func both(): int | string { return 1; }
}
Zoo z = Zoo();
Dog d = z.any();
Animal a = z.dog();
?int mi = z.maybe();
Gen<int> g = Gen<int>(3);
int gi = g.get();
string gs = g.pick("x");
int n0 = z.n();
string n1 = z.n(1);
Sq s = z.shape();
int l = z.loose();
int w = z.wrapped();
int t = z.later();
int b = z.both();
let inferred = z.n();
inferred = z.n(1);
z.pet = z.any();
class Holder {
    Dog d = Zoo().any();
    int k = Zoo().n();
    Shape sh = Zoo().shape();
}
class Child extends Zoo {
    func dog(): Dog { return parent.dog(); }
}
func back(): Dog { return z.any(); }
`
	if got := callResultDiagnostics(t, source); len(got) != 0 {
		t.Fatalf("expected no diagnostics, got %q", got)
	}
}
