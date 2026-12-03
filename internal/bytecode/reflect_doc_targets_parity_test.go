package bytecode_test

import "testing"

func TestParityReflectDocTargetsAreValuesNotNames(t *testing.T) {
	modules := map[string]string{
		"docdonor.gb": `module docdonor;
import reflect;
/** Donor shape. */
export interface Shape { /** Area. */ func area(): int; }
export func ownDoc(): any { return [reflect.doc(Shape), reflect.interfaceMethods(Shape)[0]["doc"]]; }
export func docOf(any target): any { return reflect.doc(target); }
`,
	}
	source := `import io;
import reflect;
import docdonor;
from docdonor import Shape;
func show(string label, callable f) { try { io.println("${label}: ${f()}"); } catch (Error e) { io.println("${label}: ${e.message}"); } }
/** Local greeter. */
interface Greeter extends docdonor.Shape { /** Hi. */ func greet(): string; }
/** Local class. */
class C {}
/** Local func. */
func f(): int { return 1; }
func inner(): any { return [reflect.doc(Greeter), reflect.docs(Greeter)["summary"], reflect.interfaceParents(Greeter)]; }
show("ident", func(): any { return [reflect.doc(Greeter), reflect.doc(C), reflect.doc(f)]; });
show("inner", func(): any { return inner(); });
show("imported", func(): any { return [reflect.doc(Shape), reflect.doc(docdonor.Shape), reflect.interfaceMethods(Shape)[0]["doc"]]; });
show("declaring", func(): any { return docdonor.ownDoc(); });
show("passed", func(): any { return docdonor.docOf(Greeter); });
show("doc str", func(): any { return reflect.doc("Greeter"); });
show("docs str", func(): any { return reflect.docs("Greeter"); });
show("class str", func(): any { return reflect.doc("C"); });
show("methods str", func(): any { return reflect.interfaceMethods("Greeter"); });
show("parents str", func(): any { return reflect.interfaceParents("Greeter"); });
show("passed str", func(): any { return docdonor.docOf("Shape"); });
`
	want := "ident: [\"Local greeter.\", \"Local class.\", \"Local func.\"]\n" +
		"inner: [\"Local greeter.\", \"Local greeter.\", [\"Shape\"]]\n" +
		"imported: [\"Donor shape.\", \"Donor shape.\", \"Area.\"]\n" +
		"declaring: [\"Donor shape.\", \"Area.\"]\n" +
		"passed: Local greeter.\n" +
		"doc str: reflect.doc expects function, method, class, or interface, got string\n" +
		"docs str: reflect.docs expects function, method, class, or interface, got string\n" +
		"class str: reflect.doc expects function, method, class, or interface, got string\n" +
		"methods str: reflect.interfaceMethods expects interface, got string\n" +
		"parents str: reflect.interfaceParents expects interface, got string\n" +
		"passed str: reflect.doc expects function, method, class, or interface, got string\n"
	evalOut, vmOut := parityModuleOutputs(t, modules, source)
	if evalOut != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", evalOut, want)
	}
	if vmOut != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vmOut, want)
	}
}
