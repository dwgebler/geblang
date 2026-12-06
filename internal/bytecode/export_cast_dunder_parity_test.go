package bytecode_test

import "testing"

func TestExportedClassCastDunderParity(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
export class Money {
    func __string(): string { return "5 EUR"; }
    func __int(): int { return 5; }
}
io.println(Money() as string);
io.println(Money() as int);
`)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if ev != "5 EUR\n5\n" {
		t.Fatalf("unexpected output:\n%s", ev)
	}
}
