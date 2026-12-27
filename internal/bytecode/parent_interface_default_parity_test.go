package bytecode_test

import "testing"

func TestParentCall_RunsAnImportedInterfaceDefaultThroughAClassBetween(t *testing.T) {
	modules := map[string]string{
		"faces.gb": `module faces;
export interface Named {
    func label(string a, string b = "z"): string { return a + b; }
    func over(int n): string { return "int"; }
    func over(any n): string { return "any"; }
    func over(float n): string { return "float"; }
    func fail(int n): int { throw ValueError("failed"); }
}
export interface Deep extends Named { func deep(): string { return "deep"; } }
export class Base { func own(): string { return "own"; } func label(string a): string { return "base " + a; } }
export class Holder implements Named { }
`}
	const classes = `import io;
import faces;
interface Near extends faces.Named { }
class Plain implements faces.Named { }
class ByDeep implements faces.Deep { }
class ByNear implements Near { }
class ByBase extends faces.Base implements faces.Named { }
class Lower extends Plain { }
class One extends Plain {
    func label(string a, string b = "q"): string { return "one " + parent.label(a); }
    func named(): string { return parent.label(b: "2", a: "1"); }
    func spread(): string { return parent.label(...["1", "3"]); }
    func tie(): string { return parent.over(1) + " " + parent.over(n: 1); }
    func variable(int n): string { return parent.over(n); }
    func fail(int n): int { return parent.fail(n); }
    func wrong(any a): string { return parent.label(a); }
    func missing(): any { return parent.nothing(1); }
    func missingNamed(): any { return parent.nothing(a: 1); }
}
class Two extends ByDeep { func named(): string { return parent.label(b: "2", a: "1") + parent.deep(); } }
class Three extends ByNear { func named(): string { return parent.label(b: "2", a: "1"); } }
class Four extends ByBase { func named(): string { return parent.label(a: "1") + parent.own(); } }
class Five extends Lower { func named(): string { return parent.label("1") + parent.label(a: "2"); } }
class Six extends faces.Holder { func variable(int n): string { return parent.over(n); } }
`
	for name, tc := range map[string]struct{ call, want string }{
		"positional":                  {`One().label("a")`, "one az"},
		"named":                       {`One().named()`, "12"},
		"spread":                      {`One().spread()`, "13"},
		"literal that ties":           {`One().tie()`, "float float"},
		"variable that ties":          {`One().variable(1)`, "ambiguous overload for Plain.over"},
		"tie below an imported class": {`Six().variable(1)`, "ambiguous overload for Holder.over"},
		"error":                       {`One().fail(1)`, "failed"},
		"wrong argument":              {`One().wrong(1)`, "Plain.label expects string for parameter 'a', got int"},
		"no such method":              {`One().missing()`, "unknown parent method Plain.nothing"},
		"no such method, named":       {`One().missingNamed()`, "unknown parent method Plain.nothing"},
		"extended interface":          {`Two().named()`, "12deep"},
		"local interface between":     {`Three().named()`, "12"},
		"imported class above":        {`Four().named()`, "1zown"},
		"two classes between":         {`Five().named()`, "1z2z"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, classes+"try { io.println("+tc.call+"); } catch (Error e) { io.println(e.message); }\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
