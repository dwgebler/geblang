package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const enumCastDunderSrc = `import io;

interface Named {
    func __string(): string { return "named"; }
}
enum Mode {
    On, Off;
    func __string(): string { return "mode ${this == Mode.On}"; }
    func __int(): int { return 7; }
    func __bool(): bool { return false; }
    func __float(): float { return 1.5f; }
    func __decimal(): decimal { return 2.5; }
    func __bytes(): bytes { return "b" as bytes; }
    func __eq(any other): bool { return true; }
}
enum Plain {
    P;
}
enum ViaDefault implements Named {
    V;
}
any m = Mode.Off;
io.println([Mode.On as string, m as string, Mode.On as int, Mode.On as bool, Mode.On as float, Mode.On as decimal, Mode.On as bytes]);
io.println("${Mode.On} ${ViaDefault.V} ${Plain.P}");
io.println(Mode.On);
io.print(ViaDefault.V);
io.println("");
io.println([ViaDefault.V as string, Plain.P as string, Mode.On == Mode.Off]);
try {
    io.println(Plain.P as int);
} catch (TypeError e) {
    io.println(e.message);
}
`

func TestEnumCastDundersParity(t *testing.T) {
	ev, vm := parityOutputs(t, enumCastDunderSrc)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "[\"mode true\", \"mode false\", 7, false, 1.5, 2.5, 62]\n" +
		"mode true named Plain.P\nmode true\nnamed\n" +
		"[\"named\", \"Plain.P\", false]\ncannot cast Plain to int\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s", ev)
	}
}

func TestEnumCastDundersCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	donor := `module ecdonor;

export interface Named {
    func __string(): string { return "named"; }
}
export enum Remote {
    A;
    func __string(): string { return "remote"; }
    func __int(): int { return 9; }
}
export enum ViaDefault implements Named {
    B;
}
`
	if err := os.WriteFile(filepath.Join(dir, "ecdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import ecdonor;

enum Local implements ecdonor.Named {
    L;
}
any r = ecdonor.Remote.A;
io.println([r as string, ecdonor.Remote.A as int, Local.L as string, ecdonor.ViaDefault.B as string]);
io.println("${ecdonor.Remote.A} ${Local.L}");
io.println(ecdonor.ViaDefault.B);
`
	ev, vm := parityOutputsModulesDir(t, dir, src)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "[\"remote\", 9, \"named\", \"named\"]\nremote named\nnamed\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s", ev)
	}
}
