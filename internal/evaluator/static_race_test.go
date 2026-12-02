package evaluator_test

import (
	"bytes"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// Run with -race: concurrent tasks share the class, so static reads and writes must be synchronised.
func TestConcurrentStaticFieldWritesAreRaceFree(t *testing.T) {
	source := `import io;
import async;
class Counter {
    static int made = 0;
    static decimal total = 0.0;
    func Counter() {
        Counter.made = Counter.made + 1;
        Counter.made += 1;
        Counter.made++;
        Counter.total = Counter.total + 1;
    }
}
class Sub extends Counter {
    func Sub() { Sub.made += 1; }
}
async func build(int n): int {
    for (int i = 0; i < n; i++) {
        Counter();
        Sub();
        any names = dir(Counter);
    }
    return n;
}
list<any> tasks = [];
for (int i = 0; i < 8; i++) {
    tasks.push(build(50));
}
await async.all(tasks);
io.println(Counter.made > 0 && Counter.made <= 8 * 50 * 7);
io.println(Counter.total > 0.0);
`
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if errs := p.Errors(); len(errs) != 0 {
		t.Fatalf("parse errors: %v", errs)
	}
	var out bytes.Buffer
	if _, err := evaluator.New(&out).Eval(program); err != nil {
		t.Fatalf("eval: %v", err)
	}
	if got, want := out.String(), "true\ntrue\n"; got != want {
		t.Fatalf("output %q, want %q", got, want)
	}
}
