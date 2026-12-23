package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReflectModule_ComputedNameResolvesInScope(t *testing.T) {
	const lookups = `import io;
import mlib;
import mlib as al;
import math as m;
import reflect;
int num = 3;
class K {}
interface I {}
func show(any n): void { try { io.println("${n}: ${reflect.module(n)}"); } catch (Error e) { io.println(e.message); } }
`
	for name, tc := range map[string]struct{ source, want string }{
		"imported":         {"for (string n in [\"mlib\", \"al\", \"m\", \"nope\", \"math\", \"\"]) { show(n); }\n", "mlib: <module mlib>\nal: <module al>\nm: <module m>\nnope: null\nmath: null\n: null\n"},
		"other kinds":      {"for (any n in [\"num\", \"K\", \"I\", \"show\", \"mlib.add\", \"K.x\", \"mlib.nope\", 5]) { show(n); }\n", "reflect.module \"num\" is int, not module\nreflect.module \"K\" is class, not module\nreflect.module \"I\" is interface, not module\nreflect.module \"show\" is func, not module\nreflect.module \"mlib.add\" is func, not module\nreflect lookup \"K.x\": K is not a module\nmlib.nope: null\nreflect.module argument must be a module value or name string\n"},
		"literal kinds":    {"try { reflect.module(\"num\"); } catch (Error e) { io.println(e.message); }\ntry { reflect.module(\"mlib.add\"); } catch (Error e) { io.println(e.message); }\nio.println(reflect.module(\"mlib.nope\"));\n", "reflect.module \"num\" is int, not module\nreflect.module \"mlib.add\" is func, not module\nnull\n"},
		"calls exports":    {"string n = \"al\";\nio.println(reflect.module(n).add(2));\n", "3\n"},
		"declaring module": {"io.println(\"${mlib.look(\"j\")} ${mlib.look(\"m\")} ${mlib.Sub().look(\"j\")}\");\n", "<module j> null <module j>\n"},
		"local shadows":    {"func f(any m, any I): void { string n = \"m\"; try { reflect.module(n); } catch (Error e) { io.println(e.message); } n = \"I\"; io.println(reflect.module(n)); }\nf(1, reflect.module(\"al\"));\n", "reflect.module \"m\" is int, not module\n<module al>\n"},
		"import in a body": {"func g(string n): string { return \"${reflect.module(n)} ${reflect.function(n + \".parse\") != null}\"; }\nfunc f(string n): string { import json as m; import json as jj; let h = func(): any { return reflect.module(n); }; return \"${reflect.module(n)} ${h()} ${reflect.function(n + \".parse\") != null}\"; }\nio.println(\"${g(\"m\")}, ${f(\"m\")}, ${f(\"jj\")}, ${g(\"m\")}, ${g(\"jj\")}\");\nio.println(\"${reflect.function(\"m.sqrt\") != null} ${reflect.function(\"m.parse\") != null} ${reflect.function(\"jj.parse\") != null}\");\n", "<module m> false, <module m> <module m> true, <module jj> <module jj> true, <module m> false, null false\ntrue false false\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := "module mlib;\nimport json as j;\nimport reflect;\nexport func add(int a): int { return a + 1; }\nexport func look(string n): any { return reflect.module(n); }\nexport class Base { func look(string n): any { return reflect.module(n); } }\nexport class Sub extends Base { }\n"
			if err := os.WriteFile(filepath.Join(dir, "mlib.gb"), []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}

			evaluated, compiled := parityOutputsModulesDir(t, dir, lookups+tc.source)

			if evaluated != tc.want || compiled != tc.want {
				t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", evaluated, compiled, tc.want)
			}
		})
	}
}
