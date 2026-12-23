package bytecode_test

import (
	"fmt"
	"sort"
	"testing"

	"geblang/internal/native"
)

func TestFromImportNativeObjectType_EveryKindBindsOnBothBackends(t *testing.T) {
	modules := make([]string, 0, len(native.NativeObjectTypes))
	for module := range native.NativeObjectTypes {
		modules = append(modules, module)
	}
	sort.Strings(modules)
	for _, module := range modules {
		for _, kind := range native.NativeObjectTypes[module] {
			t.Run(module+"."+kind, func(t *testing.T) {
				source := fmt.Sprintf("import io;\nfrom %s import %s as Renamed;\nfunc f(?Renamed v): void { io.println(v == null); }\nf(null);\ntry { f(1 as any); } catch (TypeError e) { io.println(\"rejected\"); }\n", module, kind)

				evaluated, compiled := parityOutputsStdlib(t, source)

				if evaluated != "true\nrejected\n" || compiled != evaluated {
					t.Fatalf("evaluator %q, vm %q", evaluated, compiled)
				}
			})
		}
	}
}

func TestFromImportNativeObjectType_NamesTheTypeInEveryPosition(t *testing.T) {
	const body = `
class Holder { %[1]s field; func Holder(%[1]s b) { this.field = b; } func get(): %[1]s { return this.field; } }
class Sub extends Holder { func Sub(%[1]s b) { parent(b); } }
func pick(%[1]s|int v): string { return v instanceof %[1]s ? "buffer" : "int"; }
%[1]s b = io.buffer();
io.println(Sub(b).get() instanceof io.IOBuffer);
io.println("${pick(b)} ${pick(3)}");
list<%[1]s> items = [b];
items.push(io.buffer());
list<io.IOBuffer> same = items;
io.println(same.length());
dict<string, %[1]s> named = {"a": b};
io.println(named["a"] instanceof %[1]s);
io.println((1 as any) instanceof %[1]s);
any opaque = b;
io.println((opaque as %[1]s) instanceof io.IOBuffer);
let made = func(%[1]s x): bool { return true; };
io.println(made(b));
for (%[1]s each in items) { io.println("each"); }
try { items.push(1 as any); } catch (TypeError e) { io.println("rejected"); }
`
	const want = "true\nbuffer int\n2\ntrue\nfalse\ntrue\ntrue\neach\neach\nrejected\n"
	for name, header := range map[string]string{
		"plain":   "import io;\nfrom io import IOBuffer;\n",
		"renamed": "import io;\nfrom io import IOBuffer as Local;\n",
	} {
		t.Run(name, func(t *testing.T) {
			local := map[string]string{"plain": "IOBuffer", "renamed": "Local"}[name]

			evaluated, compiled := parityOutputsStdlib(t, header+fmt.Sprintf(body, local))

			if evaluated != want || compiled != want {
				t.Fatalf("evaluator %q, vm %q", evaluated, compiled)
			}
		})
	}
}

func TestFromImportNativeObjectType_IsNotAValue(t *testing.T) {
	source := "import io;\nfrom io import IOStream;\ntry { any v = IOStream; } catch (RuntimeError e) { io.println(e.message); }\n"

	evaluated, compiled := parityOutputsStdlib(t, source)

	if evaluated != "\"IOStream\" is not declared\n" || compiled != evaluated {
		t.Fatalf("evaluator %q, vm %q", evaluated, compiled)
	}
}

func TestFromImportNativeObjectType_KeepsAConstructorOfTheSameName(t *testing.T) {
	source := "import io;\nimport random;\nfrom random import Generator as Gen;\nfunc roll(Gen g): bool { return g instanceof random.Generator; }\nio.println(roll(Gen(7)));\nlist<Gen> all = [Gen(1)];\nio.println(all.length());\n"

	evaluated, compiled := parityOutputsStdlib(t, source)

	if evaluated != "true\n1\n" || compiled != evaluated {
		t.Fatalf("evaluator %q, vm %q", evaluated, compiled)
	}
}
