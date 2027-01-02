package bytecode_test

import "testing"

func TestParityDroppedGeneratorClosesItsLoopsFile(t *testing.T) {
	// Arrange
	source := openFileSetup(t) + `
import profile;
import time;
func lines(): generator<string> { for (l in file.open(P)) { yield l as string; } }
func peek(): string { let g = lines(); return g.next(); }
let kept = lines();
kept.next();
for (i in 1..20) { peek(); }
int open = held();
for (int round = 0; round < 200 && open > 1; round++) {
    profile.gc();
    time.sleep(10);
    open = held();
}
show("dropped");
io.println(kept.next());
kept.next();
for (l in kept) { }
show("finished");
`
	want := "dropped 1\ntwo\nfinished 0\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q", ev, vm)
	}
}
