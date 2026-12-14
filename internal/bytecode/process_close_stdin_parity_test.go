package bytecode_test

import "testing"

func TestParityProcessCloseStdin_Repeated_IsNoop(t *testing.T) {
	// Arrange
	source := `import io;
import process;
import sys;

process.Process p = process.start("cat", []);
p.write("abc");
p.closeStdin();
p.closeStdin();
io.println(p.readStdout());
p.closeStdin();
io.println(p.wait());

let q = sys.start("cat", []);
sys.processCloseStdin(q);
sys.processCloseStdin(q);
io.println(sys.processWait(q));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "abc\n0\n0\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
