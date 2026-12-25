package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityDelInsideClosures(t *testing.T) {
	ev, vm := parityOutputs(t, `
import io;
class R { string n; func R(string n) { this.n = n; } func ~R() { io.println("gone ${this.n}"); } }
func attempt(callable c): void { try { c(); } catch (Error e) { io.println(e.message); } }
func literal(): void {
    let r = R("literal");
    let read = func(): void { io.println(r.n); };
    let write = func(): void { r = R("new"); };
    let drop = func(): void { del r; };
    read(); drop();
    attempt(drop); attempt(read); attempt(write);
}
func nested(): void {
    let r = R("nested");
    func drop(): void { del r; }
    drop();
    attempt(drop);
}
func inner(): void {
    let n = 1;
    let make = func(): callable { return func(): void { del n; }; };
    make()();
    attempt(make());
}
func arrow(R r): void { let drop = () => { del r; }; drop(); attempt(drop); }
class P { func m(): void { let r = R("method"); let drop = func(): void { if (true) { del r; } }; drop(); attempt(drop); } }
class C extends P {}
literal(); nested(); inner(); arrow(R("arrow")); C().m();
for (i in [1, 2]) { let q = R("loop ${i}"); let drop = func(): void { del q; }; drop(); attempt(drop); }
`)
	want := "literal\ngone literal\ndel: unknown identifier \"r\"\n\"r\" is not declared\n\"r\" is not declared\n" +
		"gone nested\ndel: unknown identifier \"r\"\n" +
		"del: unknown identifier \"n\"\n" +
		"gone arrow\ndel: unknown identifier \"r\"\n" +
		"gone method\ndel: unknown identifier \"r\"\n" +
		"gone loop 1\ndel: unknown identifier \"q\"\ngone loop 2\ndel: unknown identifier \"q\"\ngone new\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityDeletedModuleVariableIsUndeclared(t *testing.T) {
	dir := t.TempDir()
	donor := "module dvar;\nexport let v = 5;\nexport func read(): any { return v; }\nexport func write(): void { v = 6; }\nexport func drop(): void { del v; }\n"
	if err := os.WriteFile(filepath.Join(dir, "dvar.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `
import io;
import dvar;
func attempt(callable c): void { try { io.println("${c()}"); } catch (Error e) { io.println(e.message); } }
func member(): any { return dvar.v; }
attempt(member); dvar.drop();
attempt(member); attempt(dvar.read); attempt(dvar.write); attempt(dvar.drop);
let g = 1;
let show = func(): int { return g; };
let bump = func(): void { g += 1; };
let set = func(): void { g = 3; };
func drop(): void { del g; }
attempt(show); drop(); attempt(show); attempt(bump); attempt(set); attempt(drop);
let h = 1;
del h;
let h = 2;
io.println("${h}");
`)
	want := "5\nmodule dvar has no export v\n\"v\" is not declared\n\"v\" is not declared\ndel: unknown identifier \"v\"\n" +
		"1\n\"g\" is not declared\n\"g\" is not declared\n\"g\" is not declared\ndel: unknown identifier \"g\"\n2\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
