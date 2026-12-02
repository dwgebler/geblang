package bytecode_test

import "testing"

func TestParityPrimitiveArgumentMessages(t *testing.T) {
	source := `import io;
func probe(callable f): void {
    try { f(); io.println("no error"); } catch (Error e) { io.println("${e.class}: ${e.message}"); }
}
any bad = 1;
any nul = null;
any s = "abc";
any xs = [1, 2, 3];
probe(func(): void { s.matchesRegex(bad); });
probe(func(): void { s.splitRegex(bad); });
probe(func(): void { s.replaceRegex(bad, "x"); });
probe(func(): void { s.replaceRegex("b", nul); });
probe(func(): void { s.splitRegex("["); });
probe(func(): void { xs.concat(bad); });
probe(func(): void { xs.chunk("x"); });
probe(func(): void { xs.windowed("x"); });
probe(func(): void { xs.windowed(2, "x"); });
io.println([s.matchesRegex("b"), s.splitRegex("b"), s.replaceRegex("b", "X"), xs.chunk(2), xs.windowed(2, 1)]);
`
	want := "RuntimeError: string.matchesRegex expects a string pattern\n" +
		"RuntimeError: string.splitRegex expects a string pattern\n" +
		"RuntimeError: string.replaceRegex expects a string pattern\n" +
		"RuntimeError: string.replaceRegex expects a string replacement\n" +
		"RuntimeError: string.splitRegex: invalid pattern: error parsing regexp: missing closing ]: `[`\n" +
		"RuntimeError: list.concat expects a list argument\n" +
		"RuntimeError: list.chunk size must be int\n" +
		"RuntimeError: list.windowed size must be int\n" +
		"RuntimeError: list.windowed step must be int\n" +
		"[true, [\"a\", \"c\"], \"aXc\", [[1, 2], [3]], [[1, 2], [2, 3]]]\n"
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
