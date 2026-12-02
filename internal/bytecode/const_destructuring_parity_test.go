package bytecode_test

import (
	"strings"
	"testing"
)

func TestConstDestructuringReassignmentRejected(t *testing.T) {
	cases := map[string]string{
		"list_assign":      "const [a, b] = [1, 2];\na = 5;\n",
		"dict_assign":      "const {a} = {\"a\": 1};\na = 3;\n",
		"bare_assign":      "const a, b = 1, 2;\na = 3;\n",
		"compound":         "const [a, b] = [1, 2];\na += 1;\n",
		"postfix":          "const [b, a] = [1, 2];\na++;\n",
		"prefix":           "const {a} = {\"a\": 1};\n--a;\n",
		"list_destructure": "const [a, b] = [1, 2];\nlet c = 0;\n[c, a] = [3, 4];\n",
		"dict_destructure": "const [a, b] = [1, 2];\n{a} = {\"a\": 4};\n",
		"multi_assign":     "const [a, b] = [1, 2];\nlet c = 0;\nc, a = 3, 4;\n",
		"function_local":   "func f(): void { const [a, b] = [1, 2]; a = 3; }\n",
		"function_global":  "const [a, b] = [1, 2];\nfunc f(): void { a *= 3; }\n",
		"hoisted_global":   "func f(): void { a = 3; }\nconst {a} = {\"a\": 1};\n",
		"closure":          "func f(): void { const [a, b] = [1, 2]; let g = func(): void { a ??= 2; }; }\n",
		"method":           "const [a, b] = [1, 2];\nclass C { func m(): void { a -= 1; } }\n",
		"nested_block":     "func f(): void { const {a} = {\"a\": 1}; while (true) { if (true) { a = 2; } } }\n",
		"block_local":      "if (true) { const [a, b] = [1, 2]; a = 0; }\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			errs := constAnalyzerErrors(t, source)
			if len(errs) != 1 || errs[0] != `cannot assign to constant "a"` {
				t.Fatalf("want one const error, got %v", errs)
			}
		})
	}
}

func TestConstDestructuringFreezesAndShadowsOnBothBackends(t *testing.T) {
	source := `import io;
const [items, meta] = [[1], {"k": 1}];
const {limit} = {"limit": 10};
const p, q = [7], 2;
func shadow(): int { let limit = 1; limit += 4; return limit; }
func localFreeze(): string {
    const [xs, n] = [[1, 2], 3];
    try { xs.push(3); } catch (Error e) { return e.message; }
    return "mutated";
}
let closure = func(): int { int limit = 2; limit++; return limit; };
try { items.push(2); } catch (Error e) { io.println(e.message); }
try { meta["z"] = 2; } catch (Error e) { io.println(e.message); }
try { p.push(8); } catch (Error e) { io.println(e.message); }
let [m, w] = [[1], 2];
m.push(3);
io.println("${shadow()} ${closure()} ${limit} ${localFreeze()} ${items} ${meta} ${p} ${q} ${m}");
`
	if errs := constAnalyzerErrors(t, source); len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	ev, vm := parityOutputs(t, source)
	want := "cannot modify frozen list\ncannot modify frozen dict\ncannot modify frozen list\n5 3 10 cannot modify frozen list [1] {\"k\": 1} [7] 2 [1, 3]"
	if ev != vm || strings.TrimSpace(ev) != want {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}
