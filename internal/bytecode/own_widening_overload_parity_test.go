package bytecode_test

import "testing"

func TestOwnOverload_WideningComesBeforeAnImportedOneTakingALiteral(t *testing.T) {
	modules := map[string]string{
		"far.gb": `module far;
export class Q {
    func k(float a, float b): string { return "Q"; }
    static func s(float a, float b): string { return "Q"; }
    func exact(int a, int b): string { return "Q"; }
    func low(float a, float b, int c = 1): string { return "Q"; }
}
`,
		"mid.gb": `module mid;
import far;
export class M extends far.Q { func k(float a, any b): string { return "M"; } static func s(float a, any b): string { return "M"; } }
`}
	const main = `import io;
import far;
import mid;
class M extends far.Q {
    func k(float a, any b): string { return "M"; }
    static func s(float a, any b): string { return "M"; }
    func low(float a, any b): string { return "M"; }
    func exact(float a, any b): string { return "M"; }
}
class N extends M { func up(int n): string { return parent.k(n, 1); } func upSpread(int n): string { return parent.k(...[n, 1]); } }
class Deep extends mid.M { }
int n = 1;
M m = M();
any y = m;
let value = m.k;
let make = M.s;
`
	for name, tc := range map[string]struct{ call, want string }{
		"instance":                       {`m.k(n, 1)`, "M"},
		"through any":                    {`y.k(n, 1)`, "M"},
		"static":                         {`M.s(n, 1)`, "M"},
		"parent":                         {`N().up(n)`, "M"},
		"inherited locally":              {`N().k(n, 1)`, "M"},
		"imported subclass":              {`mid.M().k(n, 1)`, "M"},
		"inherited from another module":  {`Deep().k(n, 1)`, "M"},
		"imported static":                {`mid.M.s(n, 1)`, "M"},
		"method value":                   {`value(n, 1)`, "M"},
		"static value":                   {`make(n, 1)`, "M"},
		"list spread":                    {`m.k(...[n, 1])`, "M"},
		"dict spread":                    {`m.k(...{"a": n, "b": 1})`, "M"},
		"parent spread":                  {`N().upSpread(n)`, "M"},
		"variables":                      {`m.k(n, n)`, "M"},
		"literals":                       {`m.k(1, 1)`, "M"},
		"named":                          {`m.k(a: n, b: 1)`, "M"},
		"parent with a default":          {`m.low(n, 1)`, "M"},
		"parent takes the ints as given": {`m.exact(n, 1)`, "Q"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, main+"io.println("+tc.call+");\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("%s: evaluator %q, vm %q, want %q", tc.call, ev, vm, tc.want)
			}
		})
	}
}
