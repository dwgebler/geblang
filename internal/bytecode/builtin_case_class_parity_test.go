package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const builtinCaseClassSource = `import io;

class Set { string tag = "Set"; }
class Null { string tag = "Null"; }
class Callable { string tag = "Callable"; }
class Iterable { string tag = "Iterable"; }
class Any { string tag = "Any"; }
class Void { string tag = "Void"; }
class String { string tag = "String"; }

func takeSet(Set v): string { return v.tag; }
func takeNull(Null v): string { return v.tag; }
func takeCallable(Callable v): string { return v.tag; }
func takeIterable(Iterable v): string { return v.tag; }
func takeAny(Any v): string { return v.tag; }
func takeString(String v): string { return v.tag; }
func giveVoid(any v): Void { return v as any; }
func giveSet(any v): Set { return v as any; }

class Holder {
    ?Set set = null;
    ?String text = null;
}

func attempt(string label, callable body): void {
    try {
        io.println("${label}: ${body()}");
    } catch (Error e) {
        io.println("${label}: ${e.class} ${e.message}");
    }
}

any builtinSet = {1};
any text = "t";
any fn = func(): void {};
any items = [1];
any mySet = Set();
any myCallable = Callable();
attempt("set instanceof", func(): string { return "${builtinSet instanceof Set} ${builtinSet instanceof set} ${mySet instanceof Set} ${mySet instanceof set}"; });
attempt("callable instanceof", func(): string { return "${fn instanceof Callable} ${fn instanceof callable} ${myCallable instanceof Callable} ${myCallable instanceof callable}"; });
attempt("string instanceof", func(): string { return "${text instanceof String} ${text instanceof string} ${String() instanceof String} ${String() instanceof string}"; });
attempt("params", func(): string { return takeSet(Set()) + takeNull(Null()) + takeCallable(Callable()) + takeIterable(Iterable()) + takeAny(Any()) + takeString(String()); });
attempt("set param", func(): string { return takeSet(builtinSet); });
attempt("callable param", func(): string { return takeCallable(fn); });
attempt("iterable param", func(): string { return takeIterable(items); });
attempt("any param", func(): string { return takeAny(text); });
attempt("string param", func(): string { return takeString(text); });
attempt("void return", func(): string { return "${giveVoid(Void()).tag}"; });
attempt("void return builtin", func(): string { giveVoid(1); return "returned"; });
attempt("set return builtin", func(): string { giveSet(builtinSet); return "returned"; });
attempt("field", func(): string { any h = Holder(); h.set = mySet; h.text = String(); return "${h.set.tag} ${h.text.tag}"; });
attempt("field builtin", func(): string { any h = Holder(); h.text = text; return "stored"; });
attempt("cast", func(): string { return (mySet as Set).tag; });
attempt("cast builtin", func(): string { any c = builtinSet as Set; return "cast"; });
attempt("collections", func(): string { list<Set> xs = [Set()]; dict<string, String> ds = {"a": String()}; return "${xs.length()} ${ds.length()}"; });
attempt("collection builtin", func(): string { list<Set> xs = []; any xa = xs; xa.push(builtinSet); return "pushed"; });
attempt("match", func(): string { return match (builtinSet) { case Set x => "user"; case set x => "builtin"; default => "other"; } + " " + match (mySet) { case set x => "builtin"; case Set x => "user"; default => "other"; }; });
`

func TestParityClassesNamedLikeBuiltinsAreNominal(t *testing.T) {
	ev, vm := parityOutputs(t, builtinCaseClassSource)
	want := `set instanceof: false true true false
callable instanceof: false true true false
string instanceof: false true true false
params: SetNullCallableIterableAnyString
set param: TypeError takeSet expects Set for parameter 'v', got set<int>
callable param: TypeError takeCallable expects Callable for parameter 'v', got func(): void
iterable param: TypeError takeIterable expects Iterable for parameter 'v', got list<int>
any param: TypeError takeAny expects Any for parameter 'v', got string
string param: TypeError takeString expects String for parameter 'v', got string
void return: Void
void return builtin: TypeError giveVoid expects Void return, got int
set return builtin: TypeError giveSet expects Set return, got set<int>
field: Set String
field builtin: TypeError cannot assign string to ?String field Holder.text
cast: Set
cast builtin: TypeError cannot cast set to Set
collections: 1 1
collection builtin: TypeError cannot push set to list<Set>
match: builtin user
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

const builtinCaseDonor = `module casevariant.donor;

export class Set {
    string tag = "donor set";
}

export func take(Set s): string {
    return s.tag;
}

export func count(set<int> s): int {
    return s.length();
}
`

const builtinCaseImporter = `import io;
import casevariant.donor as donor;
from casevariant.donor import Set;

func local(Set s): string { return s.tag; }

func attempt(string label, callable body): void {
    try {
        io.println("${label}: ${body()}");
    } catch (Error e) {
        io.println("${label}: ${e.class} ${e.message}");
    }
}

any builtin = {1, 2};
attempt("imported", func(): string { return donor.take(Set()) + " " + local(donor.Set()); });
attempt("instanceof", func(): string { return "${Set() instanceof donor.Set} ${builtin instanceof Set} ${builtin instanceof set}"; });
attempt("donor param", func(): string { return donor.take(builtin); });
attempt("local param", func(): string { return local(builtin); });
attempt("builtin param", func(): string { return "${donor.count(builtin)}"; });
`

const builtinCaseWithoutClass = `import io;

func count(Set s): int { return s.length(); }
func label(String s): string { return s + "!"; }

any builtin = {1, 2};
io.println("${count({1})} ${label("x")} ${builtin instanceof Set} ${"x" instanceof String}");
`

func TestParityClassesNamedLikeBuiltinsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "casevariant"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "casevariant", "donor.gb"), []byte(builtinCaseDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, builtinCaseImporter)
	want := "imported: donor set donor set\n" +
		"instanceof: true false true\n" +
		"donor param: TypeError take expects Set for parameter 's', got set<int>\n" +
		"local param: TypeError local expects Set for parameter 's', got set<int>\n" +
		"builtin param: 2\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
	ev, vm = parityOutputs(t, builtinCaseWithoutClass)
	if want := "1 x! true true\n"; ev != want || vm != want {
		t.Fatalf("without a class: evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
