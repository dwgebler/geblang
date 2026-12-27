package bytecode_test

import "testing"

const shadowPrelude = `import io;
interface Shape { func area(): int; }
class Item implements Shape { func area(): int { return 1; } func hit(): string { return "item"; } }
enum Tone implements Shape { Low; func area(): int { return 2; } }
class Problem extends ValueError { func Problem() { parent("p"); } }
class Rock { func hit(): string { return "rock"; } }
func refused(func(): any run): void { try { run(); io.println("accepted"); } catch (Error e) { io.println(e.class); } }
`

func TestParityTypeParameterNamedLikeDeclaredTypeKeepsRuntimeChecks(t *testing.T) {
	dir := writeShadowDonors(t)
	for name, tc := range map[string]struct{ body, want string }{
		"interface variable":  {`func hold<Item>(Item u): any { Shape s = u; return s; } refused(func(): any { return hold(Rock()); }); io.println(typeof(hold(Item())));`, "TypeError\nItem\n"},
		"class variable":      {`func hold<Item>(Item u): any { Item s = u; return s; } class Holder { func hold<Tone>(Tone u): any { Shape s = u; return s; } } refused(func(): any { return Holder().hold(Rock()); }); io.println(typeof(hold(Rock())));`, "TypeError\nRock\n"},
		"enum":                {`func hold<Tone>(Tone u): any { Shape s = u; return s; } refused(func(): any { return hold(Rock()); });`, "TypeError\n"},
		"error":               {`func hold<ValueError>(ValueError u): any { Error s = u; return s; } refused(func(): any { return hold(Rock()); });`, "TypeError\n"},
		"nullable":            {`func hold<Item>(?Item u): any { ?Shape s = u; return s; } refused(func(): any { return hold(Rock()); }); io.println(hold(null) == null);`, "TypeError\ntrue\n"},
		"union":               {`func hold<Item>(Item u): any { Shape|int s = u; return s; } refused(func(): any { return hold(Rock()); }); io.println(hold(3));`, "TypeError\n3\n"},
		"argument":            {`func take(Shape s): any { return s; } func hold<Item>(Item u): any { return take(u); } refused(func(): any { return hold(Rock()); });`, "TypeError\n"},
		"return":              {`func hold<Item>(Item u): Shape { return u; } refused(func(): any { return hold(Rock()); });`, "TypeError\n"},
		"field":               {`class Box { ?Shape s = null; func put<Item>(Item u): any { this.s = u; return this.s; } } refused(func(): any { return Box().put(Rock()); });`, "TypeError\n"},
		"class parameter":     {`class Box<Item> { Item v; func Box(Item v) { this.v = v; } func read(): any { Shape s = this.v; return s; } } refused(func(): any { return Box(Rock()).read(); });`, "TypeError\n"},
		"reassigned":          {`func hold<Item>(Item u): any { Shape s = Tone.Low; s = u; return s; } refused(func(): any { return hold(Rock()); });`, "TypeError\n"},
		"closure":             {`func hold<Item>(Item u): any { let f = func(): any { Shape s = u; return s; }; return f(); } refused(func(): any { return hold(Rock()); });`, "TypeError\n"},
		"loop":                {`func hold<Item>(list<Item> us): any { for (Shape s in us) { return s; } return null; } refused(func(): any { return hold([Rock()]); });`, "TypeError\n"},
		"method":              {`func hold<Item>(Item u): any { return u.hit(); } io.println(hold(Rock())); io.println(hold(Item()));`, "rock\nitem\n"},
		"instanceof":          {`func hold<Item>(Item u): any { return u instanceof Shape; } io.println(hold(Rock())); io.println(hold(Item()));`, "false\ntrue\n"},
		"imported collection": {`from shadowlib import Unrelated; func hold<Unrelated>(Unrelated u): any { list<Unrelated> xs = [u]; dict<string, Unrelated> d = {"a": u}; return xs.length() + d.length(); } class Repo<Unrelated> { list<Unrelated> kept = []; func add(Unrelated u): int { this.kept.push(u); return this.kept.length(); } func take(list<Unrelated> us, ?dict<string, list<Unrelated>> m = null): int { return us.length(); } } io.println(hold(Rock())); io.println(Repo<Rock>().add(Rock())); io.println(Repo<Rock>().take([Rock()], {"a": [Rock()]})); any wrong = [Item()]; refused(func(): any { return Repo<Rock>().take(wrong); });`, "2\n1\n1\nTypeError\n"},
		"from import":         {`from shadowlib import Unrelated; func hold<Unrelated>(Unrelated u): any { Shape s = u; return s; } refused(func(): any { return hold(Rock()); });`, "TypeError\n"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityOutputsModulesDir(t, dir, shadowPrelude+tc.body)
			if ev != tc.want || vm != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
