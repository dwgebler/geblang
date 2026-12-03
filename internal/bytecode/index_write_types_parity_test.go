package bytecode_test

import "testing"

// Pins the runtime index-write messages that geblang check reports statically.
func TestParityIndexWriteElementMessages(t *testing.T) {
	source := `import io;
class Box {
    list<string> items = ["a"];
    dict<string, list<int>> nested = {"k": [1]};
    func put(): void {
        this.items[0] = 1;
    }
}
func probe(string label, func body): void {
    try {
        body();
        io.println(label + ": ok");
    } catch (TypeError e) {
        io.println(label + ": " + e.message);
    }
}
func param(list<string> p): void {
    p[0] = 1;
}
probe("list", func(): void {
    list<string> l = ["x"];
    l[0] = 1;
});
probe("dict", func(): void {
    dict<string, string> d = {};
    d["a"] = 1;
});
probe("key", func(): void {
    dict<string, int> d = {};
    d[1] = 1;
});
probe("compound", func(): void {
    list<int> l = [1];
    l[0] += 1.5;
});
probe("coalesce", func(): void {
    list<?string> l = [null];
    l[0] ??= 1;
});
probe("nested", func(): void {
    Box().nested["k"][0] = "s";
});
probe("field", func(): void {
    Box().put();
});
probe("param", func(): void {
    param(["x"]);
});
probe("float", func(): void {
    list<float> l = [1.0f];
    l[0] = 2;
});
probe("decimal", func(): void {
    dict<string, decimal> d = {};
    d["a"] = 2;
});
probe("null", func(): void {
    list<string> l = ["a"];
    l[0] = null;
});
probe("nullable", func(): void {
    list<?string> l = ["a"];
    l[0] = null;
});
probe("union", func(): void {
    list<int | string> l = [1];
    l[0] = "s";
    l[0] = 1.5;
});
probe("ternary", func(): void {
    list<string> l = ["a"];
    bool c = false;
    l[0] = c ? "x" : 2;
});
probe("untyped", func(): void {
    let l = ["x"];
    l[0] = 1;
});
`
	want := "list: cannot assign int to list<string>\n" +
		"dict: cannot assign int to dict<string, string>\n" +
		"key: cannot use int key in dict<string, int>\n" +
		"compound: cannot assign decimal to list<int>\n" +
		"coalesce: cannot assign int to list<?string>\n" +
		"nested: cannot assign string to list<int>\n" +
		"field: cannot assign int to list<string>\n" +
		"param: cannot assign int to list<string>\n" +
		"float: cannot assign int to list<float>\n" +
		"decimal: cannot assign int to dict<string, decimal>\n" +
		"null: cannot assign null to list<string>\n" +
		"nullable: ok\n" +
		"union: cannot assign decimal to list<int | string>\n" +
		"ternary: cannot assign int to list<string>\n" +
		"untyped: ok\n"
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
