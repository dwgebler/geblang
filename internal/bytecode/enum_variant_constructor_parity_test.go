package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const enumVariantConstructorSource = `import io;
enum Res { Ok(string), Err(string), Empty }

func build(any ctor, string v): any {
    return ctor(v);
}

class Factory {
    func make(): any {
        any ctor = Res.Err;
        return ctor("method");
    }
}

io.println(typeof(Res.Ok));
any ctor = Res.Ok;
io.println(ctor("var"));
io.println(build(Res.Err, "arg"));
io.println(["a", "b"].map(Res.Ok));
io.println(Factory().make());
io.println(Res.Empty);
`

const enumVariantConstructorWant = "func\nRes.Ok(var)\nRes.Err(arg)\n[Res.Ok(a), Res.Ok(b)]\nRes.Err(method)\nRes.Empty\n"

func TestEnumPayloadVariantWithoutCall_IsConstructorOnBothBackends(t *testing.T) {
	ev, vm := parityOutputs(t, enumVariantConstructorSource)

	if ev != enumVariantConstructorWant || vm != enumVariantConstructorWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, enumVariantConstructorWant)
	}
}

func TestEnumPayloadVariantWithoutCall_CrossModule_IsConstructorOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	donor := "module evc_donor;\nexport enum Res { Ok(string), Err(string), Empty }\n"
	if err := os.WriteFile(filepath.Join(dir, "evc_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import evc_donor;
io.println(typeof(evc_donor.Res.Ok));
any ctor = evc_donor.Res.Ok;
io.println(ctor("var"));
io.println(["a"].map(evc_donor.Res.Err));
io.println(evc_donor.Res.Empty);
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	want := "func\nRes.Ok(var)\n[Res.Err(a)]\nRes.Empty\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
