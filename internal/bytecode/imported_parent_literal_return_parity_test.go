package bytecode_test

import "testing"

func TestIntegerLiteral_FitsTheReturnTypeAcrossAnImportedParent(t *testing.T) {
	modules := map[string]string{
		"roots.gb": `module roots;
import io;
export class Root {
    static func deep(float a): int { io.print("root-float "); return 1; }
}
`,
		"afar.gb": `module afar;
import io;
import roots;
export class Far extends roots.Root {
    static func own(int a): string { io.print("far-int "); return "s"; }
    static func theirs(float a): int { io.print("far-float "); return 1; }
    static func deep(string a): string { return a; }
    static func many(int ...a): string { io.print("far-many "); return "s"; }
    static func tied(int ...a): int { io.print("far-many "); return 1; }
    func own(int a): string { io.print("far-int "); return "s"; }
    func theirs(float a): int { io.print("far-float "); return 1; }
}
`}
	const classes = `import io;
import afar;
class F extends afar.Far {
    static func own(float a): int { io.print("float "); return 1; }
    static func theirs(int a): string { io.print("int "); return "s"; }
    static func deep(int a): string { io.print("int "); return "s"; }
    static func many(decimal a): int { io.print("decimal "); return 1; }
    static func tied(any a): string { io.print("any "); return "s"; }
    static func tied(float a, float b = 1.0f): int { io.print("float "); return 1; }
    func own(float a): int { io.print("float "); return 1; }
    func theirs(int a): string { io.print("int "); return "s"; }
}
class G extends F {
    func one(): int { return parent.own(1); }
    func named(): int { return parent.own(a: 1); }
    func above(): int { return parent.theirs(1); }
    func aboveNamed(): int { return parent.theirs(a: 1); }
    func plain(int n): int { return parent.own(n); }
}
F f = F(); int n = 1; bool yes = true;
`
	const refused = " type error: cannot assign string to int"
	for name, tc := range map[string]struct{ stmt, want string }{
		"own overload fits":             {"int x = F.own(1);", "float ok"},
		"own overload fits, named":      {"int x = F.own(a: 1);", "float ok"},
		"own overload fits, negative":   {"int x = F.own(-1);", "float ok"},
		"own overload fits, branches":   {"int x = F.own(yes ? 1 : 2);", "float ok"},
		"own overload fits, inherited":  {"int x = G.own(1);", "float ok"},
		"own overload over variadic":    {"int x = F.many(1);", "decimal ok"},
		"imported overload fits":        {"int x = F.theirs(1);", "far-float ok"},
		"imported overload fits, named": {"int x = F.theirs(a: 1);", "far-float ok"},
		"overload two modules away":     {"int x = F.deep(1);", "root-float ok"},
		"imported variadic takes ints":  {"int x = F.tied(1);", "any" + refused},
		"int overload fits":             {`string x = F.own(1);`, "far-int ok"},
		"variable":                      {"int x = F.own(n);", "far-int" + refused},
		"spread":                        {"int x = F.own(...[1]);", "float ok"},
		"instance":                      {"int x = f.own(1);", "far-int" + refused},
		"no expected type":              {"F.own(1);", "far-int ok"},
		"parent":                        {"G().one();", "float ok"},
		"parent named":                  {"G().named();", "float ok"},
		"parent, imported fits":         {"G().above();", "far-float ok"},
		"parent, imported fits, named":  {"G().aboveNamed();", "far-float ok"},
		"parent variable":               {"G().plain(1);", "far-int G.plain expects int return, got string"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, classes+"try { "+tc.stmt+` io.println("ok"); } catch (Error e) { io.println(e.message); }`+"\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
