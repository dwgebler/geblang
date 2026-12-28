package bytecode_test

import "testing"

func TestParityStringFormat_IntegersOfEverySize(t *testing.T) {
	// Arrange
	source := `import io;
int sum = 0;
sum += 5;
for (n in [5, sum, [1, 2, 3, 4, 5].length(), 2 ** 63, 2 ** 70, -(2 ** 70)]) {
    for (spec in ["%d", "%06x", "%s", "%q", "%v", "%b", "%f"]) {
        try { io.println("${spec} " + spec.format(n)); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); }
    }
}
`
	small := "%d 5\n%06x 000005\n%s 5\n%q '\\x05'\n%v 5\n%b 101\nRuntimeError invalid string.format arguments for \"%f\"\n"
	bad := "RuntimeError invalid string.format arguments for \"%f\"\n"
	want := small + small + small +
		"%d 9223372036854775808\n%06x 8000000000000000\n%s 9223372036854775808\n%q \"9223372036854775808\"\n%v 9223372036854775808\n%b 1000000000000000000000000000000000000000000000000000000000000000\n" + bad +
		"%d 1180591620717411303424\n%06x 400000000000000000\n%s 1180591620717411303424\n%q \"1180591620717411303424\"\n%v 1180591620717411303424\n%b 10000000000000000000000000000000000000000000000000000000000000000000000\n" + bad +
		"%d -1180591620717411303424\n%06x -400000000000000000\n%s -1180591620717411303424\n%q \"-1180591620717411303424\"\n%v -1180591620717411303424\n%b -10000000000000000000000000000000000000000000000000000000000000000000000\n" + bad

	// Act
	eval, vm := parityModuleOutputs(t, map[string]string{}, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}
