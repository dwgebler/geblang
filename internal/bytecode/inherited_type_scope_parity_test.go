package bytecode_test

import (
	"regexp"
	"strings"
	"testing"
)

const inheritedScopeBase = `
class Item { int n = 3; static func create(): Item { return Item(); } }
func passes(callable f): callable { return func(any ... a): any { return f(...a); }; }
interface Named<N> { func shown(any v): string { return "${v instanceof N}"; } }
class Holder<H> { H held; func Holder(H held) { this.held = held; } func kind(): string { return "${H}"; } }
class Pair<X, Y> implements Named<Y> {
    list<Y> all = [] as list<Y>;
    any check = func(any v): bool { return v instanceof Y; };
    func Pair(Y first) { this.all.push(first); }
    func ask(callable f): string { try { return "${f()}"; } catch (Error e) { return "refused"; } }
    func put(Y v): string { this.all.push(v); return "put ${this.all.length()}"; }
    func pick(Y v): string { return "one"; }
    func pick(Y v, int n): string { return "two"; }
    func back(any v): Y { return v; }
    func local(any v): string { Y w = v; return "local"; }
    func cast(any v): string { return "${typeof(v as Y)}"; }
    func match1(any v): string { return match (v) { case Y y => "is"; default => "not"; }; }
    func inner(any v): string { func take(Y y): string { return "${y instanceof Y}"; } return take(v); }
    func lambda(any v): string { let f = func(Y y): string { return "${y instanceof Y}"; }; return f(v); }
    func more(Y v, string s = "${Y}"): string { return s; }
    func own<G>(G g, Y v): string { return "${g instanceof G} ${v instanceof Y}"; }
    func holder(any v): string { return Holder<Y>(v).kind(); }
    func made(): string { return "${typeof(Y.create())}"; }
    @passes func wrapped(Y v): string { return "${v instanceof Y}"; }
    func each(Y v): Generator<Y> { yield v; }
    async func later(Y v): Y { return v; }
    func __add(Y v): string { return "add"; }
    func rows(any v): list<string> {
        return [this.ask(func(): any { return this.put(v); }), this.ask(func(): any { return this.pick(v); }),
            this.ask(func(): any { return this.pick(v, 1); }), this.ask(func(): any { return typeof(this.back(v)); }),
            this.ask(func(): any { return this.local(v); }), this.ask(func(): any { return this.cast(v); }),
            this.match1(v), this.ask(func(): any { return this.inner(v); }), this.ask(func(): any { return this.lambda(v); }),
            this.ask(func(): any { return this.more(v: v); }), this.ask(func(): any { return this.own("g", v); }),
            this.ask(func(): any { return this.holder(v); }), this.ask(func(): any { return this.wrapped(v); }),
            this.ask(func(): any { return typeof(this.each(v).next()); }), this.ask(func(): any { return typeof(await this.later(v)); }),
            this.ask(func(): any { return this + v; }), this.ask(func(): any { return (this.check)(v); }), this.shown(v)];
    }
}
`

const inheritedScopeMiddle = `
class Turned<S, R> extends Pair<R, S> {
    func Turned(S first, R second) { parent(first); }
    func mine(any v): string { return "${v instanceof S} ${v instanceof R} ${S} ${R}"; }
    func up(any v): string { return this.ask(func(): any { return parent.put(v); }); }
}
`

const inheritedScopeUse = `
class Third<Q> extends Turned<Q, Item> { func Third(Q q) { parent(q, Item()); } }
class End extends Third<int> { func End() { parent(1); } }
let turned = Turned<Item, string>(Item(), "s");
io.println(turned.made());
for (v in [Item(), 2, "t"] as list<any>) {
    io.println(turned.rows(v).join(","));
    io.println("${turned.mine(v)} ${turned.up(v)}");
    io.println("${End().rows(v).join(",")} ${End().mine(v)}");
}
io.println("${turned instanceof Pair<string, Item>} ${turned instanceof Pair<Item, string>}");
`

const inheritedScopeWant = `Item
put 2,one,two,Item,local,Item,is,true,true,<class Item>,true true,<class Item>,true,Item,Item,add,true,true
true false <class Item> string put 3
refused,refused,refused,refused,refused,refused,not,refused,refused,refused,refused,refused,refused,refused,refused,refused,false,false false true int <class Item>
refused,refused,refused,refused,refused,refused,not,refused,refused,refused,refused,refused,refused,refused,refused,refused,false,false
false false <class Item> string refused
put 2,one,two,int,local,int,is,true,true,int,true true,int,true,int,int,add,true,true true false int <class Item>
refused,refused,refused,refused,refused,refused,not,refused,refused,refused,refused,refused,refused,refused,refused,refused,false,false
false true <class Item> string refused
refused,refused,refused,refused,refused,refused,not,refused,refused,refused,refused,refused,refused,refused,refused,refused,false,false false false int <class Item>
true false
`

// scopeNamed writes the type parameters X, Y, S, R, Q and G of source as names.
func scopeNamed(source string, names [6]string) string {
	return regexp.MustCompile(`\b[XYSRQG]\b`).ReplaceAllStringFunc(source, func(param string) string {
		return names[strings.Index("XYSRQG", param)]
	})
}

func TestInheritedTypeParameters_EachClassSeesItsOwn(t *testing.T) {
	exported := strings.NewReplacer("\nclass ", "\nexport class ", "\nfunc ", "\nexport func ", "\ninterface ", "\nexport interface ")
	cases := map[string][6]string{
		"unique names":              {"X", "Y", "S", "R", "Q", "G"},
		"the same names":            {"A", "B", "A", "B", "A", "G"},
		"swapped names":             {"B", "A", "A", "B", "B", "G"},
		"one shared name":           {"K", "T", "T", "U", "U", "G"},
		"a method's type parameter": {"A", "B", "C", "D", "E", "C"},
	}
	for name, names := range cases {
		base, middle, use := scopeNamed(inheritedScopeBase, names), scopeNamed(inheritedScopeMiddle, names), scopeNamed(inheritedScopeUse, names)
		t.Run(name, func(t *testing.T) {
			ev, vm := parityOutputs(t, "import io;"+base+middle+use)
			if ev != inheritedScopeWant || vm != inheritedScopeWant {
				t.Fatalf("one file: evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, inheritedScopeWant)
			}

			modules := map[string]string{
				"pairs.gb":  "module pairs;" + exported.Replace(base),
				"turned.gb": "module turned;\nfrom pairs import Pair;" + exported.Replace(middle),
			}
			ev, vm = parityModuleOutputs(t, modules, "import io;\nfrom pairs import Item;\nfrom turned import Turned;\nimport pairs;"+strings.ReplaceAll(use, "Pair<", "pairs.Pair<"))
			if ev != inheritedScopeWant || vm != inheritedScopeWant {
				t.Fatalf("three modules: evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, inheritedScopeWant)
			}
		})
	}
}

func TestInheritedTypeParameters_DoNotHideTypesOfOtherClasses(t *testing.T) {
	const uses = `
    func has(any v): bool { return v instanceof Item; }
    func take(Item v): string { return "taken"; }
    func back(any v): Item { return v; }
    func list1(list<Item> v): int { return v.length(); }
    func cast(any v): bool { return (v as Item) == v; }
`
	const report = `
func attempt(callable f): string { try { return "${f()}"; } catch (Error e) { return "refused"; } }
for (v in [MADE, 5] as list<any>) {
    io.println([attempt(func(): any { return made.has(v); }), attempt(func(): any { return made.take(v); }),
        attempt(func(): any { return made.back(v) == v; }), attempt(func(): any { return made.list1([v]); }),
        attempt(func(): any { return made.cast(v); }), attempt(func(): any { return made.own(v); })].join(","));
}
`
	const want = "true,taken,true,1,true,refused\nfalse,refused,refused,refused,refused,own\n"
	kinds := map[string][2]string{
		"class":     {"class Item { }", "Item()"},
		"interface": {"interface Item { }\nclass Real implements Item { }", "Real()"},
		"enum":      {"enum Item { On; }", "Item.On"},
		"alias":     {"class Real { }\ntype Item = Real;", "Real()"},
	}
	for name, kind := range kinds {
		t.Run(name, func(t *testing.T) {
			below := "class Below<Item> extends Plain { func own(Item v): string { return \"own\"; } }\nlet made = Below<int>();"
			plain := "class Plain {" + uses + "}\n"
			above := "class Above<Item> { func own(Item v): string { return \"own\"; } }\n"
			child := "class Child extends Above<int> {" + uses + "}\nlet made = Child();"
			end := strings.ReplaceAll(report, "MADE", kind[1])

			for order, source := range map[string]string{"below": kind[0] + "\n" + plain + below, "above": kind[0] + "\n" + above + child} {
				ev, vm := parityOutputs(t, "import io;\n"+source+end)
				if ev != want || vm != want {
					t.Fatalf("parameter %s, one file: evaluator\n%s\nvm\n%s\nwant\n%s", order, ev, vm, want)
				}
			}

			exported := regexp.MustCompile(`(?m)^(class|interface|enum|type) `)
			modules := map[string]string{
				"plains.gb": "module plains;\n" + exported.ReplaceAllString(kind[0]+"\n"+plain, "export $1 "),
				"aboves.gb": "module aboves;\n" + exported.ReplaceAllString(above, "export $1 "),
			}
			far := regexp.MustCompile(`(Item|Real)`).ReplaceAllString(kind[1], "plains.$1")
			ev, vm := parityModuleOutputs(t, modules, "import io;\nimport plains;\n"+strings.ReplaceAll(below, "extends Plain", "extends plains.Plain")+strings.ReplaceAll(report, "MADE", far))
			if ev != want || vm != want {
				t.Fatalf("imported parent: evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
			}
			ev, vm = parityModuleOutputs(t, modules, "import io;\nimport aboves;\n"+kind[0]+"\n"+strings.ReplaceAll(child, "extends Above", "extends aboves.Above")+end)
			if ev != want || vm != want {
				t.Fatalf("imported generic parent: evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
			}
		})
	}
}

func TestInheritedTypeParameters_OpenParentStaysOpen(t *testing.T) {
	const program = `
import io;
class Box<T> { func put(T v): string { return "put"; } func has(any v): string { return "${v instanceof T}"; } }
class Open<T> extends Box { func mine(T v): string { return "mine"; } }
class Middle extends Open { }
func attempt(callable f): string { try { return "${f()}"; } catch (Error e) { return "refused"; } }
let open = Open<int>();
any word = "w";
io.println("${open.put(word)} ${open.has(word)} ${open.mine(1)}");
io.println(attempt(func(): any { return open.mine(word); }));
io.println("${Middle().put(word)} ${Middle().mine(word)}");
`
	const want = "put true mine\nrefused\nput mine\n"

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
	}
}

func TestInheritedTypeParameters_ConstructorsAndLiterals(t *testing.T) {
	const program = `
import io;
class Top<T> { string seen = ""; T last; func Top() { this.seen = "${1 instanceof T} ${"s" instanceof T}"; } func put(T v): any { this.last = v; return this.last; } }
class Mid<T> extends Top<int> { string own = ""; func Mid() { this.own = "${"s" instanceof T}"; } func mine(T v): any { return v; } }
class Low<U, T> extends Mid<T> { func Low() { parent(); } }
class Last extends Mid { }
class Scaled<T> extends Top<float> { func up(): any { return parent.put(2); } }
class Over<T> { func pick(T v): any { return v; } func pick(T v, string s): any { return v; } }
class Under<T> extends Over<float> { }
class First<T> { string first = ""; func First() { this.first = "${[[1]] as list<list<int>> instanceof T} ${[1] as list<int> instanceof T}"; } }
class Second<T> extends First<list<T>> { func Second() { } }
class Final<T> extends Second<list<T>> { func Final() { } }
func attempt(callable f): string { try { return "${f()}"; } catch (Error e) { return "refused"; } }
any word = "w";
let low = Low<bool, string>();
io.println("${low.seen} ${low.own} ${low.put(1)} ${low.mine("m")}");
io.println("${attempt(func(): any { return low.put(word); })}");
let last = Last();
io.println("${last.mine(word)} ${last.put(3)} ${attempt(func(): any { return last.put(word); })}");
let scaled = Scaled<string>();
any dynamic = scaled;
io.println("${typeof(scaled.put(1))} ${typeof(scaled.put(v: 1))} ${typeof(dynamic.put(1))} ${typeof(scaled.up())}");
io.println("${typeof(Under<decimal>().pick(1))} ${typeof(Under<decimal>().pick(s: "", v: 1))} ${Final<int>().first}");
`
	const want = "true false true 1 m\nrefused\nw 3 refused\nfloat float float float\nfloat float true false\n"

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
	}
}
