package bytecode_test

import (
	"fmt"
	"strings"
	"testing"
)

func unwidenedOverloadDeclarations(prefix, intReturn, intValue, floatReturn, floatValue string) string {
	pair := func(modifier, name string) string {
		return fmt.Sprintf("%sfunc %s(int id): %s { io.print(\"int \"); return %s; }\n%sfunc %s(float id): %s { io.print(\"float \"); return %s; }\n", modifier, name, intReturn, intValue, modifier, name, floatReturn, floatValue)
	}
	return pair(prefix, "find") + prefix + "class Host {\n" + pair("", "find") + pair("", "__invoke") + pair("static ", "make") + "}\n"
}

func TestOverload_ThatTakesTheArgumentsAsTheyAreRunsFirst(t *testing.T) {
	const shapes = "class Shape { string name = \"shape\"; func __string(): string { return this.name; } }\nclass Round extends Shape {}\n"
	callees := []string{"find", "lib.find", "value", "libValue", "method", "libMethod", "made", "libMade", "object", "libObject", "untyped", "Host().find", "Child().find", "FarChild().find", "Host.make", "Child.make", "FarChild.make", "Kind.make", "Child().up", "FarChild().up", "inner"}
	arguments := []string{"n", "id: n", "1", "id: 1", "-1", "late", "id: late", "...[n]", "...[1]", `...{"id": n}`}
	for _, tc := range []struct{ expected, intReturn, intValue, floatReturn, floatValue, want string }{
		{"int", "any", "5", "int", "1", "5"},
		{"float", "int", "5", "float", "1.0f", "5"},
		{"decimal", "int", "5", "decimal", "1.0", "5.0"},
		{"int", "?int", "5", "int", "1", "5"},
		{"Shape", "any", "Round()", "Shape", "Shape()", "shape"},
		{"Shape", "Round", "Round()", "Shape", "Shape()", "shape"},
	} {
		t.Run(tc.expected+" from "+tc.intReturn, func(t *testing.T) {
			declarations := func(prefix string) string {
				return unwidenedOverloadDeclarations(prefix, tc.intReturn, tc.intValue, tc.floatReturn, tc.floatValue)
			}
			child := fmt.Sprintf("extends %%s { func up(any id): %s { %s x = parent.find(id); return x; } }\n", tc.expected, tc.expected)
			var program strings.Builder
			program.WriteString("import io;\nimport lib;\n" + shapes + declarations(""))
			program.WriteString("class Child " + fmt.Sprintf(child, "Host") + "class FarChild " + fmt.Sprintf(child, "lib.Host"))
			program.WriteString("int n = 3; any late = 3; let value = find; let libValue = lib.find; let method = Host().find; let libMethod = lib.Host().find; let made = Host.make; let libMade = lib.Host.make; let object = Host(); let libObject = lib.Host(); any untyped = Host(); let Kind = Host;\n")
			program.WriteString("func nested(): void {\n" + strings.ReplaceAll(declarations("")[:strings.Index(declarations(""), "class Host")], "func find", "func inner"))
			var want strings.Builder
			for _, callee := range callees {
				if tc.expected == "Shape" && (strings.HasPrefix(strings.ToLower(callee), "lib") || strings.HasPrefix(callee, "Far")) {
					continue
				}
				for _, argument := range arguments {
					if strings.HasSuffix(callee, ".up") && strings.Contains(argument, "...") {
						continue
					}
					fmt.Fprintf(&program, "if (true) { %s x = %s(%s); io.println(\"${x} %s\"); }\n", tc.expected, callee, argument, strings.ReplaceAll(callee+" "+argument, `"`, "'"))
					fmt.Fprintf(&want, "int %s %s\n", tc.want, strings.ReplaceAll(callee+" "+argument, `"`, "'"))
				}
			}
			program.WriteString("}\nnested();\n")

			ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": "module lib;\nimport io;\n" + shapes + declarations("export ")}, program.String())

			if ev != want.String() || vm != want.String() {
				t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want.String())
			}
		})
	}
}

func TestOverload_ConvertsWhenNoOtherReturnTypeFits(t *testing.T) {
	const program = `
import io;
func find(int id): string { return "s"; }
func find(float id): int { return 1; }
func mixed(int a, int b): any { return 5; }
func mixed(float a, any b): int { return 1; }
let value = find;
int n = 3; any late = 3;
`
	for _, call := range []string{"find(n)", "find(1)", "find(id: n)", "find(late)", "value(n)", "value(1)", "mixed(n, 1.5f)", "mixed(1, late as float)"} {
		t.Run(call, func(t *testing.T) {
			ev, vm := parityOutputs(t, program+"int x = "+call+"; io.println(x);\n")

			if ev != "1\n" || vm != "1\n" {
				t.Fatalf("evaluator %q, vm %q, want 1", ev, vm)
			}
		})
	}
}
