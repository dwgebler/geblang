package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const identityUsersModule = `module iusers;
export interface Retryable { func again(): bool; }
export class NotFound extends Error {}
export class ParseError extends RuntimeError {}
export class Deep extends NotFound implements Retryable { func again(): bool { return true; } }
export class Pair<T> { T first; func Pair(T first) { this.first = first; } }
export enum Color { Red, Paid(int) }
export func find(): string { throw NotFound("users"); }
export async func later(): string { throw NotFound("later"); }
export func gen(): generator<int> { yield 1; throw NotFound("gen"); }
export func tone<T implements Color>(T value): string { return "tone"; }
export func handles(func(): any body): string {
    try { body(); return "ok"; }
    catch (NotFound e) { return "own"; }
    catch (ParseError e) { return "own parse"; }
    catch (Error e) { return "other"; }
}
`

const identityOrdersModule = `module iorders;
import iusers;
export type Missing = iusers.NotFound;
export class NotFound extends Error {}
export class ParseError extends Error {}
export class Child extends iusers.NotFound {}
export class Pair<T> { T first; func Pair(T first) { this.first = first; } }
export enum Color { Red, Paid(int) }
`

func writeIdentityModules(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range map[string]string{"iusers.gb": identityUsersModule, "iorders.gb": identityOrdersModule} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestErrorIdentity_SameNamedClasses_CatchComparesDeclaringModule(t *testing.T) {
	program := `import io;
import async;
import json;
import errors;
import iusers;
import iorders as o;
from iorders import NotFound;
type Users = iusers.NotFound;
class ParseError extends Error {}
class Entry extends iusers.Deep {}
func clause(func(): any body): string {
    try { body(); return "ok"; }
    catch (NotFound e) { return "orders"; }
    catch (o.Child e) { return "child"; }
    catch (Entry e) { return "entry"; }
    catch (Users e) { return "users"; }
    catch (ParseError e) { return "entry parse"; }
    catch (iusers.ParseError | o.ParseError e) { return "module parse"; }
    catch (RuntimeError e) { return "runtime"; }
    catch (Error e) { return "error"; }
}
for (int round in 1..2) {
    io.println([
        clause(func(): any { return iusers.find(); }),
        clause(func(): any { throw NotFound("x"); }),
        clause(func(): any { throw o.Child("x"); }),
        clause(func(): any { throw Entry("x"); }),
        clause(func(): any { throw ParseError("x"); }),
        clause(func(): any { throw iusers.ParseError("x"); }),
        clause(func(): any { return json.parse("{"); }),
        clause(func(): any { return async.await(iusers.later()); }),
        clause(func(): any { for (int x in iusers.gen()) {} return 0; }),
        clause(func(): any { return [1].map(func(int x): string { return iusers.find(); }); }),
        clause(func(): any { try { return iusers.find(); } catch (Error e) { throw errors.wrap(e, "w"); } })
    ]);
}
io.println([
    iusers.handles(func(): any { return iusers.find(); }),
    iusers.handles(func(): any { throw NotFound("x"); }),
    iusers.handles(func(): any { throw ParseError("x"); }),
    iusers.handles(func(): any { return json.parse("{"); })
]);
`
	row := `["users", "orders", "child", "entry", "entry parse", "module parse", "runtime", "users", "users", "users", "users"]` + "\n"
	want := row + row + `["own", "other", "other", "other"]` + "\n"

	ev, vm := parityOutputsModulesDir(t, writeIdentityModules(t), program)

	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestErrorIdentity_TypeTestsAndCasts_AgreeWithCatch(t *testing.T) {
	program := `import io;
import json;
import errors;
import iusers;
import iorders as o;
class ParseError extends Error {}
func caught(func(): any body): any { try { body(); } catch (Error e) { return e; } return null; }
func over(o.NotFound e): string { return "orders"; }
func over(iusers.NotFound e): string { return "users"; }
func over(ParseError e): string { return "entry"; }
func attempt(func(): any body): string { try { body(); return "accepted"; } catch (Error e) { return "rejected"; } }
any mine = caught(func(): any { return iusers.find(); });
any builtin = caught(func(): any { return json.parse("{"); });
io.println([mine instanceof o.NotFound, mine instanceof iusers.NotFound, mine instanceof o.Missing, mine instanceof Error]);
io.println([builtin instanceof ParseError, builtin instanceof iusers.ParseError, builtin instanceof RuntimeError]);
io.println([over(mine), over(o.Child("x")), over(o.NotFound("x")), over(ParseError("x"))]);
io.println([
    attempt(func(): any { return over(builtin); }),
    attempt(func(): any { return builtin as ParseError; }),
    attempt(func(): any { return builtin as RuntimeError; }),
    attempt(func(): any { ParseError x = builtin; return x; }),
    attempt(func(): any { list<iusers.NotFound> xs = []; any a = xs; a.push(o.NotFound("x")); return a; }),
    attempt(func(): any { list<iusers.NotFound> xs = []; any a = xs; a.push(o.Child("x")); return a; })
]);
io.println([errors.is(mine, "NotFound"), errors.is(mine, "iusers.NotFound"), errors.is(mine, "iorders.NotFound")]);
`
	want := "[false, true, true, true]\n[false, false, true]\n" +
		`["users", "users", "orders", "entry"]` + "\n" +
		`["rejected", "rejected", "accepted", "rejected", "rejected", "accepted"]` + "\n[true, true, false]\n"

	ev, vm := parityOutputsModulesDir(t, writeIdentityModules(t), program)

	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestTypeIdentity_EnumsGenericsConstraintsAndBuiltInObjects_CompareDeclaringModule(t *testing.T) {
	program := `import io;
import html;
import iusers;
import iorders as o;
enum Color { Red, Paid(int) }
class Node {}
func render(Node n): string { return "mine"; }
func render(html.Node n): string { return "html"; }
func attempt(func(): any body): string { try { return body() as string; } catch (Error e) { return "rejected"; } }
any paid = iusers.Color.Paid(4);
io.println(match (paid) { case Color.Paid(int n) => "entry"; case o.Color.Paid(int n) => "orders"; case iusers.Color.Paid(int n) => "users ${n}"; default => "none"; });
any red = iusers.Color.Red;
io.println(match (red) { case Color.Red | o.Color.Red => "other"; case iusers.Color.Red => "users"; default => "none"; });
any pair = iusers.Pair<int>(1);
io.println([pair instanceof o.Pair<int>, pair instanceof iusers.Pair<int>, pair instanceof iusers.Pair<string>]);
any entryRed = Color.Red;
io.println([attempt(func(): any { return iusers.tone(red); }), attempt(func(): any { return iusers.tone(entryRed); })]);
any doc = html.parse("<p>x</p>");
io.println([doc instanceof Node, doc instanceof html.Node, Node() instanceof html.Node]);
io.println([render(doc), render(Node()), attempt(func(): any { any n = doc as Node; return "cast"; }), attempt(func(): any { Node n = doc; return "stored"; })]);
`
	want := "users 4\nusers\n[false, true, false]\n" + `["tone", "rejected"]` + "\n[false, true, false]\n" +
		`["html", "mine", "rejected", "rejected"]` + "\n"

	ev, vm := parityOutputsModulesDir(t, writeIdentityModules(t), program)

	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
