package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeShapeModules(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range map[string]string{
		"one.gb": "module one;\nexport class C { func n(): int { return 1; } }\nexport class Boom extends RuntimeError { func Boom(string m) { parent(m); } }\nexport type Ints = list<int>;\n",
		"two.gb": "module two;\nexport class C { func n(): int { return 2; } func only(): int { return 22; } }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestScopedImportType_NamesTheTypeInsideItsBody(t *testing.T) {
	for name, tc := range map[string]struct{ source, want string }{
		"function": {"import io;\nfunc f(): int {\n  from one import C as K;\n  K k = K();\n  any v = k;\n  io.println(v instanceof K);\n  io.println((1 as any) instanceof K);\n  list<K> l = [k];\n  func take(K x): K { return x; }\n  return (take(l[0]) as K).n();\n}\nio.println(f());\n", "true\nfalse\n1\n"},
		"method":   {"import io;\nclass M { func go(): int { from one import C; C c = C(); return c.n(); } }\nclass S extends M { }\nio.println(S().go());\n", "1\n"},
		"block":    {"import io;\nif (true) {\n  from one import C;\n  C c = C();\n  io.println(c.n());\n}\n", "1\n"},
		"catch":    {"import io;\nfunc f(): void {\n  from one import Boom as B;\n  try { throw B(\"x\"); } catch (B e) { io.println(e.message); }\n}\nf();\n", "x\n"},
		"alias":    {"import io;\nfunc f(): int {\n  from one import Ints;\n  Ints a = [1, 2];\n  return a.length();\n}\nio.println(f());\n", "2\n"},
		"native":   {"import io;\nfunc f(): void {\n  from io import IOBuffer as Buf;\n  from http import Response as R;\n  Buf b = io.buffer();\n  io.println(b instanceof Buf);\n  io.println((1 as any) instanceof R);\n}\nf();\n", "true\nfalse\n"},
		"rejects":  {"import io;\nfunc f(): void {\n  from one import C;\n  C c = C();\n  try { c = 1 as any; } catch (TypeError e) { io.println(\"rejected\"); }\n}\nf();\n", "rejected\n"},
	} {
		t.Run(name, func(t *testing.T) {
			evaluated, compiled := parityOutputsModulesDir(t, writeShapeModules(t), tc.source)

			if evaluated != tc.want || compiled != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", evaluated, compiled, tc.want)
			}
		})
	}
}

func TestScopedImportType_SameNameForAnotherTypeStaysSeparate(t *testing.T) {
	const body = "func f(): int {\n  from two import C as K;\n  K k = K();\n  list<K> l = [k];\n  any v = l[0];\n  io.println(v instanceof K);\n  return k.only();\n}\n"
	for name, tc := range map[string]struct{ source, want string }{
		"local class":       {"import io;\nclass K { func n(): int { return 9; } }\n" + body + "K top = K();\nio.println(top.n());\nio.println(f());\nio.println(top instanceof K);\n", "9\ntrue\n22\ntrue\n"},
		"top-level import":  {"import io;\nfrom one import C as K;\n" + body + "io.println(f());\nK top = K();\nlist<K> l = [top];\nio.println(l[0].n());\n", "true\n22\n1\n"},
		"two functions":     {"import io;\nfunc g(): int {\n  from one import C as K;\n  func take(K x): int { return x.n(); }\n  return take(K());\n}\n" + body + "io.println(g());\nio.println(f());\nio.println(g());\n", "1\ntrue\n22\n1\n"},
		"nested block":      {"import io;\nfunc g(): void {\n  from one import C as K;\n  if (true) {\n    from two import C as K;\n    K i = K();\n    io.println(i.n());\n  }\n  K o = K();\n  io.println(o.n());\n}\ng();\n", "2\n1\n"},
		"generic parameter": {"import io;\nfunc idt<K>(K x): K { return x; }\n" + body + "io.println(f());\nio.println(idt(5));\n", "true\n22\n5\n"},
	} {
		t.Run(name, func(t *testing.T) {
			evaluated, compiled := parityOutputsModulesDir(t, writeShapeModules(t), tc.source)

			if evaluated != tc.want || compiled != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", evaluated, compiled, tc.want)
			}
		})
	}
}
