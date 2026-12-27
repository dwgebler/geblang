package bytecode_test

import "testing"

const declaredReturnClasses = `class Shape { string from; func Shape(string from) { this.from = from; } }
class Circle extends Shape { func Circle(string from) { parent(from); } }
`

const declaredReturnImports = "import lib;\nfrom lib import Shape, Circle;\n"

func TestOverload_ReturningASubclassTakesTheIntAsItIs(t *testing.T) {
	const program = `
func make(int id): Circle { return Circle("int"); }
func make(float id): Shape { return Shape("float"); }
class Maker {
    func k(int id): Circle { return Circle("int"); }
    func k(float id): Shape { return Shape("float"); }
    static func make(int id): Circle { return Circle("int"); }
    static func make(float id): Shape { return Shape("float"); }
}
class Child extends Maker { func up(): Shape { return parent.k(1); } }
int n = 1; any late = 1; let stored = make;
`
	modules := map[string]string{"lib.gb": "module lib;\nexport class Shape { string from; func Shape(string from) { this.from = from; } }\nexport class Circle extends Shape { func Circle(string from) { parent(from); } }\n"}
	for origin, classes := range map[string]string{"local": declaredReturnClasses, "imported": declaredReturnImports} {
		for _, call := range []string{"make(n)", "make(id: n)", "make(1)", "make(late)", "make(...[n])", "stored(n)", "Maker.make(1)", "Maker.make(n)", "Maker().k(1)", "Child().up()"} {
			t.Run(origin+" "+call, func(t *testing.T) {
				ev, vm := parityModuleOutputs(t, modules, "import io;\n"+classes+program+"Shape s = "+call+"; io.println(s.from);\n")

				if ev != "int\n" || vm != "int\n" {
					t.Fatalf("evaluator %q, vm %q, want int", ev, vm)
				}
			})
		}
	}
}

func TestOverload_DeclaredReturnDecidesNotTheReturnedObject(t *testing.T) {
	const program = `
func make(int id): Shape { return Circle("int"); }
func make(float id): Circle { return Circle("float"); }
class Maker {
    func k(int id): Shape { return Circle("int"); }
    func k(float id): Circle { return Circle("float"); }
    func __invoke(int id): Shape { return Circle("int"); }
    func __invoke(float id): Circle { return Circle("float"); }
    static func make(int id): Shape { return Circle("int"); }
    static func make(float id): Circle { return Circle("float"); }
}
int n = 1; any late = 1; let stored = make; let method = Maker().k; let made = Maker.make; let object = Maker();
`
	modules := map[string]string{"lib.gb": "module lib;\nexport class Shape { string from; func Shape(string from) { this.from = from; } }\nexport class Circle extends Shape { func Circle(string from) { parent(from); } }\nexport func make(int id): Shape { return Circle(\"int\"); }\nexport func make(float id): Circle { return Circle(\"float\"); }\n"}
	wants := map[string]string{"make(n)": "float", "make(late)": "float", "make(...[n])": "float", "stored(n)": "float", "stored(id: n)": "float", "stored(1)": "float", "method(n)": "float", "made(n)": "float", "object(n)": "float", "object(...[n])": "float", "Maker().k(n)": "int", "Maker.make(n)": "int"}
	for origin, classes := range map[string]string{"local": declaredReturnClasses, "imported": declaredReturnImports} {
		for call, want := range wants {
			t.Run(origin+" "+call, func(t *testing.T) {
				ev, vm := parityModuleOutputs(t, modules, "import io;\n"+classes+program+"Circle c = "+call+"; io.println(c.from);\n")

				if ev != want+"\n" || vm != want+"\n" {
					t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
				}
			})
		}
	}
	for _, call := range []string{"lib.make(n)", "lib.make(1)", "lib.make(...[n])"} {
		t.Run(call, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, "import io;\n"+declaredReturnImports+program+"Circle c = "+call+"; io.println(c.from);\n")

			if ev != "float\n" || vm != "float\n" {
				t.Fatalf("evaluator %q, vm %q, want float", ev, vm)
			}
		})
	}
}
