package main

import "testing"

func TestListMatchEqualityE2E(t *testing.T) {
	runValueKeyCase(t, valueKeyCase{
		modules: map[string]string{"cash.gb": `module cash;

export class Money {
    int cents;
    string note;
    func Money(int cents, string note) { this.cents = cents; this.note = note; }
    func __eq(any other): bool { return other instanceof Money && other.cents == this.cents; }
}

export func remaining(list<any> values, list<any> drop): list<any> { return values.difference(drop); }
`},
		imports: "import io;\nimport cash as m;\nfrom cash import Money;\n\nclass Pound extends Money {\n    func Pound(int cents) { parent(cents, \"gbp\"); }\n}\n\n",
		body: `    let gone = m.remaining([Money(1, "a"), Money(2, "b")], [Money(1, "z")]).length();
    let counts = [Pound(3), Pound(3), Money(4, "x")].frequencies().length();
    io.println("${gone} ${counts} ${[1].difference([1.0]).length()}");
`,
		want: "1 2 0",
	})
}

func TestForeignFieldTypeScopeE2E(t *testing.T) {
	runValueKeyCase(t, valueKeyCase{
		modules: map[string]string{
			"home.gb":  "module home;\n\nexport class Q {\n    int x;\n    func Q(int x) { this.x = x; }\n}\n",
			"twin.gb":  "module twin;\n\nexport class Q {\n    int x;\n    func Q(int x) { this.x = x; }\n}\n",
			"owner.gb": "module owner;\n\nfrom home import Q;\n\nexport class Box {\n    Q q = Q(1);\n    list<Q> qs = [];\n}\n",
		},
		imports: "import io;\nimport home;\nimport twin;\nimport owner;\n\nfunc twinQ(): any { return twin.Q(1); }\n\n",
		body: `    let b = owner.Box();
    b.q = home.Q(7);
    b.qs = [home.Q(8)];
    try {
        b.q = twinQ();
    } catch (TypeError e) {
        io.println(e.message);
    }
    io.println("${b.q.x} ${b.qs.length()}");
`,
		want: "cannot assign twin.Q to home.Q field Box.q\n7 1",
	})
}

func TestForeignFieldMessageE2E(t *testing.T) {
	runValueKeyCase(t, valueKeyCase{
		modules: map[string]string{
			"home.gb":  "module home;\n\nexport class Q {\n    int x;\n    func Q(int x) { this.x = x; }\n}\n",
			"twin.gb":  "module twin;\n\nexport class Q {\n    int x;\n    func Q(int x) { this.x = x; }\n}\n",
			"owner.gb": "module owner;\n\nfrom home import Q;\n\nexport class Box {\n    list<Q> qs = [];\n}\n",
		},
		imports: "import io;\nimport twin;\nimport owner;\n\nclass SubBox extends owner.Box {}\n\n",
		body: `    let s = SubBox();
    list<any> xs = [twin.Q(1)];
    try {
        s.qs = xs;
    } catch (TypeError e) {
        io.println(e.message);
    }
`,
		want: "cannot assign list to list<home.Q> field SubBox.qs (element at index 0 is twin.Q)",
	})
}

func TestCyclicKeyE2E(t *testing.T) {
	runValueKeyCase(t, valueKeyCase{
		modules: map[string]string{
			"loops.gb": "module loops;\n\nexport func looped(): list<any> {\n    list<any> l = [1];\n    l.push(l);\n    return l;\n}\n",
		},
		imports: "import io;\nimport loops;\n\n",
		body: `    try {
        set<any> s = {loops.looped()};
    } catch (ValueError e) {
        io.println(e.message);
    }
    dict<any, int> m = {"x": 1};
    io.println(m.contains(loops.looped()));
`,
		want: "cannot use a value that contains itself as a dict key or set element\nfalse",
	})
}
