package bytecode_test

import "testing"

const overloadPrelude = `import io;
import overloadlib as o;
class Local extends o.Dog { func tag(): string { return "local"; } }
any dog = o.Dog();
any rock = o.Rock();
`

func TestParityUnknownArgumentsSelectOverloadWhileRunning(t *testing.T) {
	dir := writeShadowDonors(t)
	const pair = `func f(o.Rock v): o.Animal { return o.Animal(); } func f(o.Dog v): Local { return Local(); } `
	for name, tc := range map[string]struct{ body, want string }{
		"function":                          {pair + `o.Animal a = f(dog); io.println(a.tag()); a = f(rock); io.println(a.tag());`, "local\nanimal\n"},
		"named":                             {pair + `o.Animal a = f(v: dog); io.println(a.tag()); a = f(v: rock); io.println(a.tag());`, "local\nanimal\n"},
		"spread":                            {pair + `list<any> xs = [dog]; o.Animal a = f(...xs); io.println(a.tag());`, "local\n"},
		"default":                           {`func f(o.Rock v, int n = 3): o.Animal { return o.Animal(); } func f(o.Dog v, string s = "z"): Local { return Local(); } o.Animal a = f(dog); io.println(a.tag()); a = f(rock); io.println(a.tag()); a = f(v: dog, s: "q"); io.println(a.tag());`, "local\nanimal\nlocal\n"},
		"returned":                          {pair + `func go(any v): o.Animal { return f(v); } io.println(go(dog).tag()); io.println(go(rock).tag());`, "local\nanimal\n"},
		"async":                             {`async func f(o.Rock v): o.Animal { return o.Animal(); } async func f(o.Dog v): Local { return Local(); } o.Animal a = await f(dog); io.println(a.tag()); a = await f(v: rock); io.println(a.tag());`, "local\nanimal\n"},
		"static":                            {`class S { static func f(o.Rock v): o.Animal { return o.Animal(); } static func f(o.Dog v): Local { return Local(); } } class T extends S {} o.Animal a = S.f(dog); io.println(a.tag()); a = S.f(v: rock); io.println(a.tag()); a = T.f(dog); io.println(a.tag());`, "local\nanimal\nlocal\n"},
		"constructor":                       {`class C { string s; func C(o.Rock v) { this.s = "rock"; } func C(o.Dog v) { this.s = "dog"; } } io.println(C(dog).s); io.println(C(v: rock).s);`, "dog\nrock\n"},
		"parent constructor":                {`class C { string s; func C(o.Rock v) { this.s = "rock"; } func C(o.Dog v) { this.s = "dog"; } } class D extends C { func D(any v) { parent(v); } } class E extends C { func E(any v) { parent(v: v); } } io.println(D(dog).s); io.println(E(rock).s); io.println(E(dog).s);`, "dog\nrock\ndog\n"},
		"parent method":                     {`class C { func f(o.Rock v): string { return "rock"; } func f(o.Dog v): string { return "dog"; } } class D extends C { func f(any v): string { return parent.f(v) + parent.f(v: v); } } io.println(D().f(dog)); io.println(D().f(rock));`, "dogdog\nrockrock\n"},
		"imported parent":                   {`class D extends o.Base { func D(any v) { parent(v); } func again(any v): string { return parent.pick(v: v); } } io.println(D(dog).made); io.println(D(rock).again(dog));`, "dog\ndog\n"},
		"number literal":                    {`func f(float a, o.Rock v): string { return "${typeof(a)}rock"; } func f(float a, o.Dog v): string { return "${typeof(a)}dog"; } io.println(f(1, dog)); io.println(f(a: 1, v: rock)); class C { string s; func C(float a, o.Rock v) { this.s = "${typeof(a)}"; } func C(float a, o.Dog v) { this.s = "${typeof(a)}d"; } } class D extends C { func D(any v) { parent(a: 1, v: v); } } io.println(D(dog).s);`, "floatdog\nfloatrock\nfloatd\n"},
		"type parameter":                    {`class Item {} func pick(Item i): string { return "item"; } func pick(o.Rock r): string { return "rock"; } func choose<Item>(Item u): string { return pick(u); } io.println(choose(rock)); io.println(choose(Item()));`, "rock\nitem\n"},
		"static beside another return type": {`class S { static func p(int a): int { return a; } static func p(string a): int { return a.length(); } static func p(list<any> a): list<int> { return [1]; } } class T extends S {} func use(int n): int { return n; } func back(any v): int { return S.p(v); } any v = 5; int n = S.p(v); io.println(n); n = S.p(a: v); io.println(n); n = T.p(v); io.println(n); io.println(use(S.p(v))); io.println(back("abc"));`, "5\n5\n5\n5\n3\n"},
		"parent beside another return type": {`class C { func p(int a): int { return a; } func p(string a): int { return a.length(); } func p(list<any> a): list<int> { return [1]; } } class D extends C { func go(any v): int { int n = parent.p(v); return n + (parent.p(a: v) as int); } } io.println(D().go("abcd")); io.println(D().go(7));`, "8\n14\n"},
		"closest return breaks a tie":       {`func f(int a): int { io.println("int"); return 1; } func f(any a): any { io.println("any"); return 2; } func g(o.Dog a): Local { io.println("local"); return Local(); } func g(any a): o.Animal { io.println("animal"); return o.Animal(); } any v = 5; int n = f(v); n = f(a: v); o.Animal a = g(dog); a = g(a: dog); a = g(a: v);`, "int\nint\nanimal\nanimal\nanimal\n"},
		"nothing fits":                      {pair + `try { o.Animal a = f("s".trim() as any); } catch (Error e) { io.println(e.message); }`, "no matching overload for f\n"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityOutputsModulesDir(t, dir, overloadPrelude+tc.body)
			if ev != tc.want || vm != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
