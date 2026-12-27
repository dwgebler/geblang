package bytecode_test

import "testing"

func TestNamedConstruction_KeepsTheConstructorTheNamesChose(t *testing.T) {
	modules := map[string]string{"lib.gb": `module lib;
func keep(any c): any { return c; }
export class P {
    string s;
    func P(float b, int a) { this.s = "b,a"; }
    func P(int d, int b) { this.s = "d,b"; }
}
export class R {
    string s;
    func R(any c, int d) { this.s = "c,d"; }
    func R(int a, any b) { this.s = "a,b"; }
}
@keep export class Kept {
    string s;
    func Kept(float b, int a) { this.s = "b,a"; }
    func Kept(int d, int b) { this.s = "d,b"; }
}
export class After {
    string s;
    func After(int x) { this.s = "int"; }
    func After(float x) { this.s = "float"; }
}
export class Box<T> {
    string s;
    func Box(T b, int a) { this.s = "b,a ${T}"; }
    func Box(int d, int b) { this.s = "d,b"; }
}
`}
	const main = `import io;
import lib;
class P {
    string s;
    func P(float b, int a) { this.s = "b,a"; }
    func P(int d, int b) { this.s = "d,b"; }
}
class R {
    string s;
    func R(any c, int d) { this.s = "c,d"; }
    func R(int a, any b) { this.s = "a,b"; }
}
class Fault extends Error {
    string s;
    func Fault(float b, int a) { this.s = "b,a"; }
    func Fault(int d, int b) { this.s = "d,b"; }
}
class Crate<T> {
    string s;
    func Crate(T b, int a) { this.s = "b,a"; }
    func Crate(int d, int b) { this.s = "d,b"; }
}
class Filled extends Crate<float> { func Filled(int n) { parent(b: n, a: n); } }
class Own extends P { func Own(int n) { parent(b: n, a: n); } }
class OwnLiteral extends P { func OwnLiteral() { parent(a: 1, b: 1); } }
class OwnTie extends R { func OwnTie(int n) { parent(c: n, d: n); } }
class Far extends lib.P { func Far(int n) { parent(b: n, a: n); } }
class FarSpread extends lib.P { func FarSpread(int n) { parent(...{"b": n, "a": n}); } }
class FarTie extends lib.R { func FarTie(int n) { parent(c: n, d: n); } }
class Below extends Far { func Below(int n) { parent(n); } }
int n = 1;
any v = 1;
let own = P;
let far = lib.P;
let tie = lib.R;
`
	for name, tc := range map[string]struct{ call, want string }{
		"local":                       {`P(b: n, a: n).s`, "b,a"},
		"local literals":              {`P(b: 1, a: 1).s`, "b,a"},
		"local any":                   {`P(b: v, a: v).s`, "b,a"},
		"local other names":           {`P(b: n, d: n).s`, "d,b"},
		"local positional":            {`P(n, n).s`, "d,b"},
		"local position then name":    {`P(n, a: n).s`, "b,a"},
		"local dict spread":           {`P(...{"b": n, "a": n}).s`, "b,a"},
		"local class value":           {`own(b: n, a: n).s`, "b,a"},
		"local tie":                   {`R(c: n, d: n).s`, "c,d"},
		"local error class":           {`Fault(b: n, a: n).s`, "b,a"},
		"imported":                    {`lib.P(b: n, a: n).s`, "b,a"},
		"imported literals":           {`lib.P(b: 1, a: 1).s`, "b,a"},
		"imported any":                {`lib.P(b: v, a: v).s`, "b,a"},
		"imported positional":         {`lib.P(n, n).s`, "d,b"},
		"imported dict spread":        {`lib.P(...{"b": n, "a": n}).s`, "b,a"},
		"imported tie":                {`lib.R(a: n, b: n).s`, "a,b"},
		"imported class value":        {`far(b: n, a: n).s`, "b,a"},
		"imported class value tie":    {`tie(c: v, d: n).s`, "c,d"},
		"imported class value spread": {`far(...{"b": n, "a": n}).s`, "b,a"},
		"imported decorated class":    {`lib.Kept(b: n, a: n).s`, "b,a"},
		"next construction":           {`lib.Kept(d: n, b: n).s + lib.After(1).s`, "d,bint"},
		"written type argument":       {`lib.Box<float>(b: n, a: n).s`, "b,a float"},
		"parent":                      {`Own(n).s`, "b,a"},
		"parent literals":             {`OwnLiteral().s`, "b,a"},
		"generic parent":              {`Filled(n).s`, "b,a"},
		"parent tie":                  {`OwnTie(n).s`, "c,d"},
		"imported parent":             {`Far(n).s`, "b,a"},
		"imported parent dict spread": {`FarSpread(n).s`, "b,a"},
		"imported parent tie":         {`FarTie(n).s`, "c,d"},
		"inherited":                   {`Below(n).s`, "b,a"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, main+"io.println("+tc.call+");\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("%s: evaluator %q, vm %q, want %q", tc.call, ev, vm, tc.want)
			}
		})
	}
}
