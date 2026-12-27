package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTiesOnlyTheReturnTypeSettlesOnThePlainCommand(t *testing.T) {
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	const classes = `import io;
class A {}
class B extends A {}
class M {
    func k(int a): A { io.println("A"); return A(); }
    func k(int a): B { io.println("B"); return B(); }
    static func s(int a): A { io.println("A"); return A(); }
    static func s(int a): B { io.println("B"); return B(); }
}
`
	for name, tc := range map[string]struct{ body, want string }{
		"parent call without an expected type": {`class N extends M { func go(): void { parent.k(1); } } try { N().go(); } catch (Error e) { io.println(e.message); }`, "ambiguous overload for M.k\n"},
		"parent call with an expected type":    {`class N extends M { func go(): void { A x = parent.k(a: 1); } } N().go();`, "A\n"},
		"named static call":                    {`try { M.s(a: 1); } catch (Error e) { io.println(e.message); }`, "ambiguous overload for M.s\n"},
		"named call with unlike return types":  {`func f(int a): int { io.println("int"); return 1; } func f(any a): any { io.println("any"); return 2; } any v = 5; int z = f(a: v);`, "int\n"},
	} {
		t.Run(name, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "main.gb")
			if err := os.WriteFile(source, []byte(classes+tc.body+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			output, err := exec.Command(bin, "run", source).CombinedOutput()

			if err != nil || string(output) != tc.want {
				t.Fatalf("output %q, error %v, want %q", output, err, tc.want)
			}
		})
	}
}

func TestAnExactArgumentBeatsACloserReturnType(t *testing.T) {
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	const classes = "class A {}\nclass B extends A {}\n"
	const overloads = `func g(int a): B { io.print("int "); return B(); }
func g(float a): A { io.print("float "); return A(); }
any v = 7;
list<any> l = [v];
`
	for name, tc := range map[string]struct{ types, body, want string }{
		"positional":          {classes, `A z = g(v);`, "int "},
		"list spread":         {classes, `A z = g(...l);`, "int "},
		"dict spread":         {classes, `A z = g(...{"a": v});`, "int "},
		"named":               {classes, `A z = g(a: v);`, "int "},
		"imported positional": {"from lib import A, B;\n", `A z = g(v);`, "int "},
		"imported spread":     {"from lib import A, B;\n", `A z = g(...l);`, "int "},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "main.gb")
			for path, text := range map[string]string{
				filepath.Join(dir, "lib.gb"): "module lib;\nexport class A {}\nexport class B extends A {}\n",
				source:                       "import io;\n" + tc.types + overloads + tc.body + "\n",
			} {
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			output, err := exec.Command(bin, "run", source).CombinedOutput()

			if err != nil || string(output) != tc.want {
				t.Fatalf("output %q, error %v, want %q", output, err, tc.want)
			}
		})
	}
}
