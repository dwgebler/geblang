package bytecode_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// openFileSetup writes a three-line file and declares held, which counts this process's descriptors on that file.
func openFileSetup(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("open descriptors are counted through /proc/self/fd")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "lines.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return `import io;
import file;
import streams;
import async;

const P = "` + path + `";
const DIR = "` + dir + `";
func held(): int {
    int n = 0;
    for (fd in io.listDir("/proc/self/fd")) {
        try { if (io.readLink("/proc/self/fd/${fd}") == P) { n = n + 1; } } catch (Error e) { }
    }
    return n;
}
func show(string name): void { io.println("${name} ${held()}"); }
`
}

func TestParityLoopClosesTheFileItOpens(t *testing.T) {
	// Arrange
	source := openFileSetup(t) + `
import file as ff;
from file import open, File as Opened;
from streams import open as openStream;

func first(): string { for (l in file.open(P)) { return l as string; } return ""; }
func guarded(): int { for (l in file.open(P)) { try { return 1; } finally { show("in finally"); } } return 0; }
func deep(int n): void { if (n > 0) { deep(n - 1); return; } for (l in file.open(P)) { throw ValueError("body"); } }
func deferred(): void { defer show("in defer"); for (l in file.open(P)) { throw ValueError("deferred"); } }
func lines(): generator<string> { for (l in file.open(P)) { yield l as string; } }
func refuse(any l): bool { throw ValueError("filter"); }
func scoped(): void { from file import open as inner; for (l in inner(P)) { break; } }
async func inTask(): int { for (l in file.open(P)) { throw ValueError("task"); } return 0; }

for (l in file.open(P)) { show("inside"); break; }
show("break");
for (l in file.open(P)) { }
show("full");
io.println(first());
show("return");
guarded();
show("return in try");
try { deep(3); } catch (ValueError e) { show(e.message); }
try { deferred(); } catch (ValueError e) { show(e.message); }
for (l in file.open(P)) { try { throw ValueError("x"); } catch (ValueError e) { show("caught inside"); } }
show("caught inside, then the end");
for (i in 1..3) { for (a in file.open(P)) { for (b in file.open(P, mode: "r")) { if (i == 2) { break; } show("nested"); break; } break; } }
show("after nested");
for (l in file.open(P).lines()) { io.println(l); break; }
show("lines");
for (l in file.File(P)) { break; }
for (l in file.File(P).lines()) { break; }
show("constructor");
for (l in ff.open(P)) { break; }
for (l in open(P)) { break; }
for (l in Opened(P).lines()) { break; }
scoped();
show("import forms");
for (l in streams.open(P)) { break; }
for (l in streams.open(P).lines()) { break; }
for (l in openStream(P)) { break; }
show("streams");
io.println([l for l in file.open(P)]);
io.println({l for l in file.open(P).lines()}.length());
io.println({(l as string): 1 for l in streams.open(P)}.length());
try { io.println([l for l in file.open(P) if (refuse(l))]); } catch (ValueError e) { show(e.message); }
show("comprehensions");
for (l in lines()) { break; }
show("generator");
try { await inTask(); } catch (ValueError e) { show(e.message); }
try { for (a, b in file.open(P)) { } } catch (Error e) { show("destructuring"); }
try { for (l in file.open(DIR)) { } } catch (Error e) { show("unreadable"); }
try { for (l in file.open("/no/such/file")) { } } catch (Error e) { show(typeof(e) as string); }
`
	want := "inside 1\nbreak 0\nfull 0\none\nreturn 0\nin finally 1\nreturn in try 0\nbody 0\nin defer 0\ndeferred 0\n" +
		"caught inside 1\ncaught inside 1\ncaught inside 1\ncaught inside, then the end 0\nnested 2\nnested 2\nafter nested 0\n" +
		"one\nlines 0\nconstructor 0\nimport forms 0\nstreams 0\n[\"one\", \"two\", \"three\"]\n3\n3\nfilter 0\ncomprehensions 0\n" +
		"generator 0\ntask 0\ndestructuring 0\nunreadable 0\nIOError 0\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityLoopKeepsAFileHeldElsewhere(t *testing.T) {
	// Arrange
	setup := openFileSetup(t)
	dir := t.TempDir()
	donor := `module file_donor;
import file;

export let kept = [] as list<file.File>;
export class Store {
    ?file.File last = null;
    func open(string path): file.File { let f = file.open(path); this.last = f; return f; }
    func first(string path): string { for (l in file.open(path)) { return l as string; } return ""; }
    func fail(string path): void { for (l in file.open(path)) { throw ValueError("donor"); } }
}
export func open(string path): file.File { let f = file.open(path); kept.push(f); return f; }
`
	if err := os.WriteFile(filepath.Join(dir, "file_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := setup + `
import file_donor;
from file_donor import open;

class Mine extends file_donor.Store { }
class Sub extends file.File {
    func Sub(string path) { parent(path); }
}
let subs = [] as list<Sub>;
func File(string path): Sub { let f = Sub(path); subs.push(f); return f; }
func resume(string name, file.File f): void { io.println("${name} ${f.readLine()} ${held()}"); f.close(); }

let f = file.open(P);
for (l in f) { break; }
resume("variable", f);
let listed = [file.open(P)];
for (l in listed[0].lines()) { break; }
resume("list", listed[0]);
for (l in file_donor.open(P)) { break; }
resume("module function", file_donor.kept[0]);
for (l in open(P)) { break; }
resume("imported function", file_donor.kept[1]);
let store = Mine();
for (l in store.open(P)) { break; }
resume("method", store.last as file.File);
for (l in File(P)) { break; }
resume("own function", subs[0]);
io.println(store.first(P));
show("donor return");
try { store.fail(P); } catch (ValueError e) { show(e.message); }
func shadowed(): void {
    let file = store;
    for (l in file.open(P)) { break; }
    resume("shadowed name", store.last as file.File);
}
shadowed();
let s = streams.open(P);
for (l in s) { break; }
io.println(s.readLine());
s.close();
show("end");
`
	want := "variable two 1\nlist two 1\nmodule function two 1\nimported function two 1\nmethod two 1\nown function two 1\n" +
		"one\ndonor return 0\ndonor 0\nshadowed name two 1\ntwo\nend 0\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityLoopClosesItsFileOnAFatalError(t *testing.T) {
	// Arrange
	source := openFileSetup(t) + `
import http;

func deep(int n): int { return 1 + deep(n + 1); }
let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    for (l in file.open(P)) { return http.response("${deep(0)}"); }
    return http.response("none");
});
io.println(http.get("http://" + http.serverAddr(server)).status());
show("fatal error in a request");
http.close(server);
`
	want := "500\nfatal error in a request 0\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
