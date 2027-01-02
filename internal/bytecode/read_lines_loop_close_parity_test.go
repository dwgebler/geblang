package bytecode_test

import "testing"

func TestParityLoopOverReadLinesClosesTheHandle(t *testing.T) {
	// Arrange
	source := openFileSetup(t) + `
import io as i;
from io import open, readLines;
import resources;

func first(): string { for (l in file.open(P).readLines()) { return l as string; } return ""; }

for (l in file.open(P).readLines()) { show(l as string); break; }
for (l in io.readLines(io.open(P, "r"))) { show(l as string); break; }
for (l in i.readLines(i.open(P, "r"), 100)) { show("alias"); break; }
for (l in readLines(open(P, "r"))) { show("imported"); break; }
for (l in resources.withRoot(DIR).open("lines.txt").readLines()) { show("resource"); break; }
io.println(first());
io.println([l for l in file.open(P).readLines()].length());
try { for (l in file.open(P).readLines()) { throw ValueError("body"); } } catch (ValueError e) { show(e.message); }
try { for (l in io.readLines(io.open(P, "r"), 2)) { } } catch (Error e) { show("over the limit"); }
try { for (l in io.readLines(io.open(DIR, "r"))) { } } catch (Error e) { show("unreadable"); }
let f = file.open(P);
f.readLine();
for (l in f.readLines()) { break; }
f.seek(0);
io.println("${f.readLine()} ${held()}");
f.close();
let h = io.open(P, "r");
for (l in io.readLines(h)) { break; }
io.seek(h, 0);
io.println("${io.readLine(h)} ${held()}");
io.close(h);
show("end");
`
	want := "one 0\none 0\nalias 0\nimported 0\nresource 0\none\n3\nbody 0\nover the limit 0\nunreadable 0\none 1\none 1\nend 0\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
