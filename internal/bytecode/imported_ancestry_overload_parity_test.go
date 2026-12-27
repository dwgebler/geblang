package bytecode_test

import "testing"

const importedTieModule = `module kit;
export interface Named { func name(): string; }
export class Base implements Named { func name(): string { return "n"; } }
export class Sub extends Base {}
export class Rock {}
export func sub(): Sub { return Sub(); }
`

const importedTiePrelude = `import io;
import kit;
func tell(callable run): void { try { io.println(run()); } catch (Error e) { io.println(e.message); } }
kit.Sub s = kit.Sub();
`

func TestImportedSubclassArgument_TiesWithAnotherFittingOverload(t *testing.T) {
	const pair = `func c(kit.Base x): string { return "base"; } func c(any x): string { return "any"; } `
	for name, tc := range map[string]struct{ body, want string }{
		"variable":         {pair + `tell(func(): any { return c(s); });`, "ambiguous overload for c\n"},
		"returned value":   {pair + `tell(func(): any { return c(kit.sub()); });`, "ambiguous overload for c\n"},
		"named":            {pair + `tell(func(): any { return c(x: s); });`, "ambiguous overload for c\n"},
		"spread":           {pair + `tell(func(): any { return c(...[s]); });`, "ambiguous overload for c\n"},
		"local subclass":   {pair + `class Mine extends kit.Sub {} Mine m = Mine(); tell(func(): any { return c(m); });`, "ambiguous overload for c\n"},
		"nullable":         {`func c(?kit.Base x): string { return "base"; } func c(any x): string { return "any"; } tell(func(): any { return c(s); });`, "ambiguous overload for c\n"},
		"interface":        {`func c(kit.Named x): string { return "named"; } func c(any x): string { return "any"; } tell(func(): any { return c(s); });`, "ambiguous overload for c\n"},
		"default":          {`func c(kit.Base x, int n = 1): string { return "base"; } func c(any x, int n = 1): string { return "any"; } tell(func(): any { return c(s); });`, "ambiguous overload for c\n"},
		"two classes":      {`func c(kit.Base x): string { return "base"; } func c(kit.Sub x): string { return "sub"; } tell(func(): any { return c(s); });`, "ambiguous overload for c\n"},
		"static method":    {`class K { static func c(kit.Base x): string { return "base"; } static func c(any x): string { return "any"; } } tell(func(): any { return K.c(s); });`, "ambiguous overload for K.c\n"},
		"method":           {`class K { func c(kit.Base x): string { return "base"; } func c(any x): string { return "any"; } } tell(func(): any { return K().c(s); });`, "ambiguous overload for K.c\n"},
		"parent method":    {`class K { func c(kit.Base x): string { return "base"; } func c(any x): string { return "any"; } } class L extends K { func go(kit.Sub v): string { return parent.c(v); } } tell(func(): any { return L().go(s); });`, "ambiguous overload for K.c\n"},
		"constructor":      {`class K { string s; func K(kit.Base x) { this.s = "base"; } func K(any x) { this.s = "any"; } } tell(func(): any { return K(s).s; });`, "ambiguous overload for K\n"},
		"unrelated class":  {`func c(kit.Rock x): string { return "rock"; } func c(any x): string { return "any"; } io.println(c(s));`, "any\n"},
		"cast":             {pair + `io.println(c(5)); kit.Base b = s; tell(func(): any { return c(b); });`, "any\nambiguous overload for c\n"},
		"return settles":   {`func c(kit.Base x): int { return 1; } func c(any x): string { return "any"; } int n = c(s); io.println(n); string t = c(s); io.println(t);`, "1\nany\n"},
		"derived overload": {`class K { func c(any x): string { return "any"; } } class L extends K { func c(kit.Base x): string { return "base"; } static func d(any x): string { return "d"; } } io.println(L().c(s)); class M extends L { static func d(kit.Base x): string { return "m"; } } io.println(M.d(s));`, "base\nm\n"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, map[string]string{"kit.gb": importedTieModule}, importedTiePrelude+tc.body)

			if ev != tc.want || vm != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
