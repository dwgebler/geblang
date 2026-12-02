package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityOverrideDecoratedWithVariadicWrapper(t *testing.T) {
	dir := t.TempDir()
	donor := `module vw_donor;

export class Base {
    func m1(): string { return "a1"; }
    func m2(int x): string { return "a2:${x}"; }
}
`
	if err := os.WriteFile(filepath.Join(dir, "vw_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import vw_donor;

func wrap(any target): any {
    return func(any ...args): any {
        return "w(" + target(...args) + ")";
    };
}

class A {
    func m1(): string { return "a1"; }
    func m3(int x): string { return "ai:${x}"; }
    func m3(string x): string { return "as:${x}"; }
}

class B extends A {
    @wrap
    func m1(): string { return "b1"; }
    @wrap
    func m3(int x): string { return "bi:${x}"; }
    @wrap
    func m3(string x): string { return "bs:${x}"; }
}

class R extends vw_donor.Base {
    @wrap
    func m1(): string { return "r1"; }
    @wrap
    func m2(int x): string { return "r2:${x}"; }
}

A a = B();
io.println(B().m1());
io.println(a.m1());
io.println(B().m3(1));
io.println(B().m3("s"));
io.println(R().m1());
io.println(R().m2(2));
`)
	want := "w(b1)\nw(b1)\nw(bi:1)\nw(bs:s)\nw(r1)\nw(r2:2)\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
