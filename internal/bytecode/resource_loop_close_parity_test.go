package bytecode_test

import "testing"

func TestParityLoopClosesAResourceItOpens(t *testing.T) {
	// Arrange
	source := openFileSetup(t) + `
import resources;

let root = resources.withRoot(DIR);
func first(): string { for (l in root.open("lines.txt")) { return l as string; } return ""; }

for (l in resources.withRoot(DIR).open("lines.txt")) { io.println(l); break; }
show("break");
for (l in resources.withRoot(DIR).open("lines.txt").lines()) { }
show("lines");
io.println(first());
show("return");
try { for (l in root.open("lines.txt")) { throw ValueError("body"); } } catch (ValueError e) { show(e.message); }
io.println([l for l in root.open("lines.txt")].length());
show("comprehension");
let kept = root.open("lines.txt");
for (l in kept) { break; }
io.println("${kept.readLine()} ${held()}");
kept.close();
show("end");
`
	want := "one\nbreak 0\nlines 0\none\nreturn 0\nbody 0\n3\ncomprehension 0\ntwo 1\nend 0\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
