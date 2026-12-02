package bytecode_test

import "testing"

const aliasedOverrideBaseModule = `module ovrbase;

export class Ctx {}
export interface Named {
    func name(): string;
}
export class Thing implements Named {
    func name(): string { return "thing"; }
}

export class Base {
    func run(Ctx c): string { return "base"; }
    func label(Named n): string { return "base-" + n.name(); }
    func go(): string { return this.run(Ctx()) + "/" + this.label(Thing()); }
}
`

const aliasedOverrideFacadeModule = `module ovrfacade;
import ovrbase;

export type Ctx = ovrbase.Ctx;
export type Named = ovrbase.Named;
export type Base = ovrbase.Base;
`

const aliasedOverrideMidModule = `module ovrmid;
import ovrfacade as fc;

export class Mid extends fc.Base {
    func run(fc.Ctx c): string { return "mid"; }
}
`

const aliasedOverrideSource = `import io;
import ovrfacade as fc;
import ovrmid as m;

class Sub extends fc.Base {
    func run(fc.Ctx c): string { return "sub"; }
    func label(fc.Named n): string { return "sub-" + n.name(); }
}

class Leaf extends m.Mid {}

io.println(Sub().go());
io.println(Sub().run(fc.Ctx()));
io.println(m.Mid().go());
io.println(Leaf().go());
`

func TestParityOverrideThroughExportedTypeAlias(t *testing.T) {
	want := "sub/sub-thing\nsub\nmid/base-thing\nmid/base-thing\n"
	ev, vm := parityModuleOutputs(t, map[string]string{
		"ovrbase.gb":   aliasedOverrideBaseModule,
		"ovrfacade.gb": aliasedOverrideFacadeModule,
		"ovrmid.gb":    aliasedOverrideMidModule,
	}, aliasedOverrideSource)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
