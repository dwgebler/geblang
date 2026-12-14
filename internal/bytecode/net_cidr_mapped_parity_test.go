package bytecode_test

import "testing"

func TestParityCIDRContainsTreatsIPv4MappedAddressesAsIPv4(t *testing.T) {
	// Arrange
	source := `import io;
import net;

list<list<string>> cases = [
    ["10.0.0.0/8", "10.0.0.1"],
    ["10.0.0.0/8", "::ffff:10.0.0.1"],
    ["127.0.0.0/8", "::ffff:127.0.0.1"],
    ["::ffff:10.0.0.0/104", "10.1.2.3"],
    ["10.0.0.0/8", "::ffff:11.0.0.1"],
    ["::/0", "10.0.0.1"],
    ["2001:db8::/32", "2001:db8::1"]
];
for (c in cases) {
    io.println("${c[0]} ${c[1]} ${net.cidrContains(c[0], c[1])}");
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "10.0.0.0/8 10.0.0.1 true\n10.0.0.0/8 ::ffff:10.0.0.1 true\n127.0.0.0/8 ::ffff:127.0.0.1 true\n" +
		"::ffff:10.0.0.0/104 10.1.2.3 true\n10.0.0.0/8 ::ffff:11.0.0.1 false\n::/0 10.0.0.1 false\n2001:db8::/32 2001:db8::1 true\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
