package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func compiledOps(t *testing.T, source string) map[bytecode.Op]int {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "resolution")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	ops := map[bytecode.Op]int{}
	for _, instruction := range chunk.Instructions {
		ops[instruction.Op]++
	}
	return ops
}

const instanceofLocalSource = `import io;

interface Shape {}

enum Color { Red, Green }

class Box implements Shape {}

class Crate extends Box {}

class Other {}

type BoxAlias = Box;

func check(any v): string {
    return "${v instanceof Box} ${v instanceof ?Box} ${v instanceof Shape} ${v instanceof Color} ${v instanceof Crate} ${v instanceof BoxAlias} ${v instanceof Box | Other} ${v instanceof Shape & Box}";
}

class Holder<T> {
    func test(any v): bool { return v instanceof T; }
    func local(any v): bool { return v instanceof Box; }
}

io.println(check(Box()));
io.println(check(Crate()));
io.println(check(Other()));
io.println(check(Color.Red));
io.println(check(null));
io.println(check(1));
io.println(check("Box"));
io.println(Holder<Box>().test(Crate()));
io.println(Holder<Other>().test(Crate()));
io.println(Holder<Box>().local(Crate()));
io.println(match (Crate()) {
    case Box b => "matched box";
    default => "no match";
});
`

func TestParityInstanceofLocalTargets(t *testing.T) {
	ev, vm := parityOutputs(t, instanceofLocalSource)
	want := "true true true false false true true true\ntrue true true false true true true true\nfalse false false false false false true false\nfalse false false true false false false false\nfalse true false false false false false false\nfalse false false false false false false false\nfalse false false false false false false false\ntrue\nfalse\ntrue\nmatched box\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
	if ops := compiledOps(t, instanceofLocalSource); ops[bytecode.OpInstanceOfLocal] == 0 {
		t.Fatalf("expected local instanceof, got %v", ops)
	}
}

func TestParityInstanceofLocalAcrossModules(t *testing.T) {
	dir := t.TempDir()
	donor := `module iof_donor;

export class Base {}

export func isLocalBase(any v): bool { return v instanceof Base; }
`
	if err := os.WriteFile(filepath.Join(dir, "iof_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import iof_donor;

class Base {}

class Sub extends iof_donor.Base {}

io.println("${iof_donor.isLocalBase(Sub())} ${iof_donor.isLocalBase(Base())}");
io.println("${Sub() instanceof Base} ${Base() instanceof Base} ${Sub() instanceof iof_donor.Base}");
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "true false\nfalse true true\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
