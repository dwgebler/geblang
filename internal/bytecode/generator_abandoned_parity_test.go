package bytecode_test

import "testing"

const generatorAbandonedParitySource = `import io;
import profile;
import time;

func counter(): generator<int> {
    int i = 0;
    while (true) {
        yield i;
        i = i + 1;
    }
}

func stepAndDrop(): int {
    let g = counter();
    return g.next();
}

profile.gc();
int before = profile.memStats()["goroutines"] as int;
let kept = counter();
kept.next();
for (int n = 0; n < 200; n = n + 1) {
    stepAndDrop();
}
int after = profile.memStats()["goroutines"] as int;
for (int round = 0; round < 100 && after > before + 10; round = round + 1) {
    profile.gc();
    time.sleep(10);
    after = profile.memStats()["goroutines"] as int;
}
io.println("${after <= before + 10} ${kept.next()} ${kept.next()}");
`

func TestGeneratorAbandoned_MatchOnBothBackends(t *testing.T) {
	// Arrange
	want := "true 1 2\n"

	// Act
	evalOut, vmOut := parityOutputsStdlib(t, generatorAbandonedParitySource)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q, want %q", evalOut, want)
	}
}
