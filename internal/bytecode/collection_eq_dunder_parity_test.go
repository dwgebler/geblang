package bytecode_test

import "testing"

const collectionEqDunderModule = `module eqmoney;

export class Money {
    int pence;
    int noise;
    func Money(int pence, int noise = 0) { this.pence = pence; this.noise = noise; }
    func __eq(any other): bool {
        any z = 0;
        if (this.pence < 0) { return (1 / z) > 0; }
        return other instanceof Money && this.pence == (other as Money).pence;
    }
}

export class Cents extends Money {
    func Cents(int pence, int noise = 0) { parent(pence, noise); }
}

export func has(list<any> xs, any v): bool { return xs.contains(v); }
`

const collectionEqDunderBody = `
func show(string name, any f) {
    try { io.println("${name}: ${f()}"); } catch (Error e) { io.println("${name}: ERR ${e.getMessage()}"); }
}
list<any> xs = [Money(1, 1), Cents(2, 1), Money(1, 2)];
show("contains", func(): any { return xs.contains(Money(1, 9)); });
show("indexOf", func(): any { return xs.indexOf(Cents(2, 9)); });
show("lastIndexOf", func(): any { return xs.lastIndexOf(Money(1, 9)); });
show("method value", func(): any { let f = xs.contains; return f(Money(2, 9)); });
show("named", func(): any { return xs.indexOf(value: Money(2, 9)); });
show("spread", func(): any { return xs.lastIndexOf(...[Money(2, 9)]); });
show("helper", func(): any { return has(xs, Money(1, 9)); });
show("collections", func(): any { return collections.contains(xs, Money(2, 9)); });
show("in", func(): any { return Money(2, 9) in xs; });
show("remove", func(): any { return xs.copy().remove(Money(1, 9)).length(); });
show("unique", func(): any { return xs.unique().length(); });
show("search", func(): any { return xs.search(Money(1, 9)); });
show("uniqueBy", func(): any { return xs.uniqueBy(func(any m): any { return Money(1, 3); }).length(); });
show("containsBy", func(): any { return xs.containsBy(Money(2), func(any m): any { return m; }); });
show("dict search", func(): any { return {"a": Money(1), "b": Money(2)}.search(Money(2, 5)); });
list<any> bad = [Money(-1)];
show("err contains", func(): any { return bad.contains(Money(1)); });
show("err indexOf", func(): any { return bad.indexOf(Money(1)); });
show("err lastIndexOf", func(): any { return bad.lastIndexOf(Money(1)); });
show("err remove", func(): any { return bad.copy().remove(Money(1)); });
show("err unique", func(): any { return [Money(1), Money(-1)].unique(); });
show("err in", func(): any { return Money(-1) in xs; });
show("err collections", func(): any { return collections.contains(bad, 1); });
show("err search", func(): any { return bad.search(Money(1)); });
show("err dict search", func(): any { return {"a": Money(-1)}.search(Money(1)); });
show("err containsBy", func(): any { return bad.containsBy(1, func(any m): any { return m; }); });
show("primitives", func(): any { return [1, 2.5, "a", null, [1]].indexOf([1]); });
show("null needle", func(): any { return xs.contains(null); });
`

const collectionEqDunderWant = `contains: true
indexOf: 1
lastIndexOf: 2
method value: true
named: 1
spread: 1
helper: true
collections: true
in: true
remove: 2
unique: 2
search: [0, 2]
uniqueBy: 1
containsBy: true
dict search: ["b"]
err contains: ERR decimal division by zero
err indexOf: ERR decimal division by zero
err lastIndexOf: ERR decimal division by zero
err remove: ERR decimal division by zero
err unique: ERR decimal division by zero
err in: ERR decimal division by zero
err collections: ERR decimal division by zero
err search: ERR decimal division by zero
err dict search: ERR decimal division by zero
err containsBy: ERR decimal division by zero
primitives: 4
null needle: false
`

func TestListMembershipHonoursEqDunderParity(t *testing.T) {
	source := "import io;\nimport collections;\n" + collectionEqDunderModule[len("module eqmoney;\n"):] + collectionEqDunderBody
	ev, vm := parityOutputs(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if ev != collectionEqDunderWant {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, collectionEqDunderWant)
	}
}

func TestListMembershipHonoursCrossModuleEqDunderParity(t *testing.T) {
	source := "import io;\nimport collections;\nfrom eqmoney import Money, Cents, has;\n" + collectionEqDunderBody
	ev, vm := parityModuleOutputs(t, map[string]string{"eqmoney.gb": collectionEqDunderModule}, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if ev != collectionEqDunderWant {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, collectionEqDunderWant)
	}
}

func TestListMembershipEqDunderCallOrderParity(t *testing.T) {
	source := `import io;
list<string> log = [];
class Tag {
    string name;
    func Tag(string name) { this.name = name; }
    func __eq(any other): bool {
        log.push(this.name + "=" + (other as Tag).name);
        return this.name == (other as Tag).name;
    }
}
list<any> xs = [Tag("a"), Tag("b"), Tag("a")];
io.println(xs.contains(Tag("b")));
io.println(xs.lastIndexOf(Tag("a")));
io.println(Tag("c") in xs);
io.println(xs.unique().length());
io.println(log.join(" "));
`
	ev, vm := parityOutputs(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "true\n2\nfalse\n2\na=b b=b a=a c=a c=b c=a b=a a=a\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
