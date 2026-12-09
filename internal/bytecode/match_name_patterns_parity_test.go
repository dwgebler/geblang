package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const matchNamePatternsSource = `import io;
const string RED = "red";
const string GREEN = "green";
class Verdict { static const string OK = "ok"; }
class Base { static const string KIND = "base"; }
class Sub extends Base {
    func classify(string v): string {
        return match (v) { case Base.KIND => "method"; default => "miss"; };
    }
}
class Foo {}
enum Color { Red, Blue }
enum Res { Ok(string), Err(string) }
const Color FAV = Color.Blue;

func local(string v): string {
    const string LOCAL = "loc";
    return match (v) { case LOCAL => "local"; default => "miss"; };
}

func captured(): string {
    const string CAP = "cap";
    any f = func(string v): string {
        return match (v) { case CAP => "closure"; default => "miss"; };
    };
    return f("cap");
}

func param(string v, string want): string {
    return match (v) { case want => "param"; default => "miss"; };
}

func gen(): Generator<string> {
    yield match ("red") { case RED => "generator"; default => "miss"; };
}

io.println(match ("red") { case RED => "const"; default => "miss"; });
io.println(match ("blue") { case RED => "miss"; default => "no false match"; });
io.println(match ("green") { case RED | GREEN => "union"; default => "miss"; });
io.println(match ("green") { case "x" | RED | GREEN => "alternates"; default => "miss"; });
io.println(match ("ok") { case Verdict.OK => "static"; default => "miss"; });
io.println(match ("base") { case Sub.KIND => "inherited static"; default => "miss"; });
io.println(Sub().classify("base"));
io.println(match (Color.Blue) { case FAV => "enum const"; default => "miss"; });
io.println(local("loc"));
io.println(captured());
io.println(param("p", "p"));
for (string s in gen()) { io.println(s); }
io.println(match (Foo()) { case Foo => "class"; default => "miss"; });
io.println(match (Foo()) { case "x" | Foo => "class alternate"; default => "miss"; });
io.println(match (Res.Ok("a")) { case Res.Ok => "payload variant"; default => "miss"; });
io.println(match (Color.Red) { case Color.Blue | Color.Red => "variant union"; default => "miss"; });
io.println(match (3) { case int | float => "builtin union"; default => "miss"; });
string s = "green";
match (s) {
    case RED: io.println("miss");
    case GREEN: io.println("statement");
    default: io.println("miss");
}
`

const matchNamePatternsWant = "const\nno false match\nunion\nalternates\nstatic\ninherited static\nmethod\nenum const\nlocal\nclosure\nparam\ngenerator\nclass\nclass alternate\npayload variant\nvariant union\nbuiltin union\nstatement\n"

func TestMatchCaseNamePatterns_ValuesCompareByEqualityAndTypesTestMembership(t *testing.T) {
	ev, vm := parityOutputs(t, matchNamePatternsSource)

	if ev != matchNamePatternsWant || vm != matchNamePatternsWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, matchNamePatternsWant)
	}
}

func TestMatchCaseNamePatterns_CrossModule(t *testing.T) {
	dir := t.TempDir()
	donor := `module mnp_donor;
export const string REQUEST_CHANGES = "rc";
export class Finding {}
export class Verdicts { static const string APPROVE = "ok"; }
export enum Res { Ok(string), Err(string) }
export func verdict(string v): string {
    return match (v) { case REQUEST_CHANGES => "own const"; default => "miss"; };
}
`
	if err := os.WriteFile(filepath.Join(dir, "mnp_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import mnp_donor;
from mnp_donor import Finding;
io.println(match ("rc") { case mnp_donor.REQUEST_CHANGES => "imported const"; default => "miss"; });
io.println(match ("ok") { case mnp_donor.Verdicts.APPROVE => "imported static"; default => "miss"; });
io.println(match (mnp_donor.Finding()) { case mnp_donor.Finding => "imported class"; default => "miss"; });
io.println(match (Finding()) { case "x" | Finding => "from-import class"; default => "miss"; });
io.println(match (mnp_donor.Res.Ok("z")) { case mnp_donor.Res.Ok => "imported variant"; default => "miss"; });
io.println(match (mnp_donor.Res.Err("z")) { case mnp_donor.Res.Ok => "miss"; default => "other variant"; });
io.println(mnp_donor.verdict("rc"));
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	want := "imported const\nimported static\nimported class\nfrom-import class\nimported variant\nother variant\nown const\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestMatchCaseNamePatterns_TypeOnlyExportsAndFromImports(t *testing.T) {
	dir := t.TempDir()
	donor := `module mnp_types;
export type Num = int | float;
export const string GO = "go";
class Hidden {}
export func hidden(): any { return Hidden(); }
`
	if err := os.WriteFile(filepath.Join(dir, "mnp_types.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import datetime;
import json;
import mnp_types;
from datetime import Instant;
from mnp_types import Num, GO;
any d = datetime.Instant(0);
io.println(match (d) { case datetime.Instant => "native class"; default => "miss"; });
io.println(match (d) { case Instant => "from-import native class"; default => "miss"; });
io.println(match (d) { case "x" | datetime.Instant => "native class alternate"; default => "miss"; });
io.println(match (3) { case mnp_types.Num => "imported alias"; default => "miss"; });
io.println(match (3) { case Num => "from-import alias"; default => "miss"; });
io.println(match ("s") { case Num => "miss"; default => "alias rejects string"; });
io.println(match ("s") { case json.JsonReader => "miss"; default => "native object type"; });
io.println(match (mnp_types.hidden()) { case mnp_types.Hidden => "unexported class"; default => "miss"; });
io.println(match ("go") { case GO => "from-import const"; default => "miss"; });
io.println(match ("go") { case "x" | GO => "from-import const alternate"; default => "miss"; });
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	want := "native class\nfrom-import native class\nnative class alternate\nimported alias\nfrom-import alias\nalias rejects string\nnative object type\nunexported class\nfrom-import const\nfrom-import const alternate\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestMatchCaseNamePatterns_ValueNamesWinOverAliasesAndShadowedModules(t *testing.T) {
	dir := t.TempDir()
	donor := `module mnp_scope;
export const string GO = "go";
export type Num = int | float;
export class Box {}
`
	if err := os.WriteFile(filepath.Join(dir, "mnp_scope.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import mnp_scope;
type Status = string;
const string STATUS = "open";
class Holder { string GO = "field"; }

func param(string v, string status): string {
    return match (v) { case status => "param hit"; default => "param miss"; };
}

func shadow(Holder mnp_scope): string {
    return match ("field") { case mnp_scope.GO => "shadowing parameter"; default => "module"; };
}

func scopedImport(any v): string {
    import mnp_scope;
    return match (v) { case mnp_scope.Box => "scoped import"; default => "miss"; };
}

func scopedFrom(any v): string {
    from mnp_scope import Box, Num, GO;
    return match (v) { case Box => "scoped from class"; case Num => "scoped from alias"; case GO => "scoped from const"; default => "miss"; };
}

io.println(match ("closed") { case STATUS => "miss"; default => "constant not alias"; });
io.println(match ("open") { case STATUS => "constant hit"; default => "miss"; });
io.println(param("closed", "open"));
io.println(param("open", "open"));
io.println(match ("x") { case Status => "alias"; default => "miss"; });
io.println(shadow(Holder()));
io.println(scopedImport(mnp_scope.Box()));
io.println(scopedFrom(mnp_scope.Box()));
io.println(scopedFrom(3));
io.println(scopedFrom("go"));
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	want := "constant not alias\nconstant hit\nparam miss\nparam hit\nalias\nshadowing parameter\nscoped import\nscoped from class\nscoped from alias\nscoped from const\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestMatchCaseNamePatterns_ClosuresCaptureCaseNames(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
class Cfg { string OK = "ok"; }
func direct(string want): string {
    any f = func(string v): string { return match (v) { case want => "hit"; default => "miss"; }; };
    return f("x") + "," + f(want);
}
func alternate(string want): string {
    any f = func(string v): string { return match (v) { case "zz" | want => "hit"; default => "miss"; }; };
    return f("x") + "," + f(want);
}
func union(string a, string b): string {
    any f = func(string v): string { return match (v) { case a | b => "hit"; default => "miss"; }; };
    return f("x") + "," + f(b);
}
func selector(Cfg cfg): string {
    any f = func(string v): string { return match (v) { case cfg.OK => "hit"; default => "miss"; }; };
    return f("x") + "," + f("ok");
}
func nested(string want): string {
    any f = func(string v): string {
        any g = func(string w): string { return match (w) { case want => "hit"; default => "miss"; }; };
        return g(v);
    };
    return f("x") + "," + f(want);
}
func callback(string want): list<string> {
    return ["a", want, "b"].filter(func(string v): bool { return match (v) { case want => true; default => false; }; });
}
io.println(direct("y"));
io.println(alternate("y"));
io.println(union("p", "q"));
io.println(selector(Cfg()));
io.println(nested("y"));
io.println(callback("y"));
`)

	want := "miss,hit\nmiss,hit\nmiss,hit\nmiss,hit\nmiss,hit\n[\"y\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestMatchCaseNamePatterns_ScopedFromImportStaysInItsScope(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mnp_leak.gb"), []byte("module mnp_leak;\nexport const string GO = \"go\";\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
string GO = "mine";
func scoped(): string {
    from mnp_leak import GO;
    return match ("go") { case GO => "scoped import"; default => "miss"; };
}
func other(): string {
    return match ("mine") { case GO => "other function global"; default => "miss"; };
}
io.println(scoped());
io.println(match ("mine") { case GO => "top-level global"; default => "miss"; });
io.println(other());
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	want := "scoped import\ntop-level global\nother function global\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
