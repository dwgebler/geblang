package bytecode_test

import (
	"strings"
	"testing"
)

func TestClassValueHeldInVariable_ReachesStaticMembersParity(t *testing.T) {
	// Arrange
	source := `import io;
class Base {
    static int count = 3;
    static func make(): string { return "made"; }
}
class Kid extends Base {}
func run(): string {
    let x = Base;
    let k = Kid;
    any z = Base;
    x.count = 5;
    return "${x.make()} ${x.count} ${k.make()} ${z.make()} ${Base.count}";
}
let top = Base;
io.println(run());
io.println("${top.make()} ${top.count}");
`

	// Act
	ev, vm := parityOutputs(t, source)

	// Assert
	if ev != vm || strings.TrimSpace(ev) != "made 5 made made 5\nmade 5" {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}
