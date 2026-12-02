package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const qualifiedDecoratorAspectsDonor = `module qd_aspects;

list<string> calls = [];

export func shout(any target): any {
    calls.push("shout");
    return func(any ... args): string { return "SHOUTED"; };
}

export func callsMade(): list<string> { return calls; }
`

func TestParityQualifiedDecoratorsStayMetadata(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "qd_aspects.gb"), []byte(qualifiedDecoratorAspectsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import reflect;
import qd_aspects as aspects;
from qd_aspects import shout;
@aspects.shout
func plain(): string { return "plain"; }
@aspects.shout
class Kept {
    @aspects.shout
    func Kept() {}
    @aspects.shout
    func name(): string { return "kept"; }
    @aspects.shout
    static func make(): string { return "made"; }
}
class Sub extends Kept {}
@shout
func applied(): string { return "applied"; }
io.println(plain());
io.println(Kept().name());
io.println(Sub().name());
io.println(Kept.make());
io.println(reflect.decorators(plain)[0]["name"]);
io.println(applied());
io.println(aspects.callsMade());
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "plain\nkept\nkept\nmade\naspects.shout\nSHOUTED\n[\"shout\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
