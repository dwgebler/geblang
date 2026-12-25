package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestErrorIdentity_SwappedImportAliases_NameTheImportedModule(t *testing.T) {
	program := `import io;
import iusers as iorders;
import iorders as iusers;
any red = iorders.Color.Red;
any paid = iorders.Color.Paid(4);
any pair = iorders.Pair<int>(1);
func caught(): string {
    try { iorders.find(); }
    catch (iusers.NotFound e) { return "real orders"; }
    catch (iorders.NotFound e) { return "real users"; }
    return "none";
}
io.println(caught());
io.println(match (red) { case iusers.Color.Red => "real orders"; case iorders.Color.Red => "real users"; default => "none"; });
io.println(match (paid) { case iusers.Color.Paid(int n) => "real orders"; case iorders.Color.Paid(int n) => "real users ${n}"; default => "none"; });
io.println([red instanceof iusers.Color.Red, red instanceof iorders.Color.Red, red instanceof iusers.Color, red instanceof iorders.Color]);
io.println([pair instanceof iusers.Pair<int>, pair instanceof iorders.Pair<int>]);
`
	want := "real users\nreal users\nreal users 4\n[false, true, false, true]\n[false, true]\n"

	ev, vm := parityOutputsModulesDir(t, writeIdentityModules(t), program)

	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestErrorIdentity_ClassNamedLikeBuiltIn_BoundInAnotherModule(t *testing.T) {
	dir := t.TempDir()
	module := `module iscope;
export class ParseError extends RuntimeError {}
export func isT<T>(any x): bool { return x instanceof T; }
export func catchT<T>(func(): any f): string { try { f(); } catch (T e) { return "T"; } catch (Error e) { return "other"; } return "ok"; }
export func asT<T>(any x): T { return x as T; }
export func pushT<T>(any x): int { list<T> xs = []; any a = xs; a.push(x); return xs.length(); }
export func only<T implements ParseError>(T x): string { return "own"; }
`
	if err := os.WriteFile(filepath.Join(dir, "iscope.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	program := `import io;
import json;
import reflect;
import iscope;
class ParseError extends iscope.ParseError {}
class Box<T> { T v; func Box(T v) { this.v = v; } }
func takes(ParseError e): int { return 1; }
func attempt(func(): any body): any { try { return body(); } catch (Error e) { return e.message; } }
func builtin(): any { try { json.parse("{"); } catch (Error e) { return e; } return null; }
any theirs = builtin();
any mine = ParseError("mine");
io.println([iscope.isT<ParseError>(mine), iscope.isT<ParseError>(theirs), iscope.isT<ParseError>(iscope.ParseError("x"))]);
io.println([iscope.catchT<ParseError>(func(): any { throw mine; }), iscope.catchT<ParseError>(func(): any { return json.parse("{"); })]);
io.println(iscope.only(mine));
io.println(reflect.typeBindings(Box<ParseError>(ParseError("b"))));
io.println(attempt(func(): any { return iscope.asT<ParseError>(theirs); }));
io.println(attempt(func(): any { return iscope.pushT<ParseError>(theirs); }));
io.println(attempt(func(): any { return takes(theirs); }));
io.println(attempt(func(): any { return theirs as ParseError; }));
`
	want := "[true, false, false]\n[\"T\", \"other\"]\nown\n{\"T\": \"ParseError\"}\n" +
		"cannot cast built-in ParseError to ParseError\n" +
		"cannot push built-in ParseError to list<ParseError>\n" +
		"takes expects ParseError for parameter 'e', got built-in ParseError\n" +
		"cannot cast built-in ParseError to ParseError\n"

	ev, vm := parityOutputsModulesDir(t, dir, program)

	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestErrorIdentity_ModuleClassNamedFatalError_IsAnOrdinaryError(t *testing.T) {
	dir := t.TempDir()
	module := `module ifatal;
export class FatalError extends Error {}
export func raise(): int { throw FatalError("x"); }
`
	if err := os.WriteFile(filepath.Join(dir, "ifatal.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	program := `import io;
import ifatal;
func clause(): string {
    try { ifatal.raise(); } catch (ifatal.FatalError e) { return "own"; } catch (Error e) { return "error"; }
    return "none";
}
io.println(clause());
try { ifatal.raise(); } catch (Error e) { io.println(e instanceof Error); }
`
	want := "own\ntrue\n"

	ev, vm := parityOutputsModulesDir(t, dir, program)

	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestTypeIdentity_BuiltInObjectsAndInferredTypeArguments(t *testing.T) {
	dir := t.TempDir()
	module := `module iinfer;
export func same<T>(T x, any y): bool { return y instanceof T; }
export class Box<T> { T v; func Box(T v) { this.v = v; } func set(any y): string { this.v = y; return "set"; } func is(any x): bool { return x instanceof T; } }
`
	if err := os.WriteFile(filepath.Join(dir, "iinfer.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	program := `import io;
import log;
import iinfer;
class Logger {}
class Plain {}
enum Store { A }
func same<T>(T x, any y): bool { return y instanceof T; }
func only(Logger l): string { return "mine"; }
func attempt(func(): any body): any { try { return body(); } catch (Error e) { return e.message; } }
any native = log.stderr({"level": "info"});
let values = [native, Plain, typeof(1), Logger(), Store.A];
io.println(values.map(func(any v): any { return same(v, v) && iinfer.same(v, v); }));
io.println(values.map(func(any v): any { return iinfer.Box(v).set(v); }));
io.println([native instanceof Logger, native instanceof log.Logger, same(native, Logger()), same(Logger(), native)]);
io.println([iinfer.Box<Logger>(Logger()).is(native), iinfer.Box<Logger>(Logger()).is(Logger()), iinfer.Box<Store>(Store.A).is(Store.A)]);
io.println(attempt(func(): any { return iinfer.Box<Logger>(Logger()).set(native); }) != "set");
io.println(only(Logger()));
io.println(attempt(func(): any { return only(native); }) != "mine");
`
	want := "[true, true, true, true, true]\n[\"set\", \"set\", \"set\", \"set\", \"set\"]\n" +
		"[false, true, false, false]\n[false, true, true]\ntrue\nmine\ntrue\n"

	ev, vm := parityOutputsModulesDir(t, dir, program)

	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestEnumPattern_LocalAliasOfAnImportedEnum_BindsThePayload(t *testing.T) {
	program := `import io;
import iusers;
import iorders;
type Mine = iusers.Color;
type Theirs = iorders.Color;
any paid = iusers.Color.Paid(4);
io.println(match (paid) { case Theirs.Paid(int n) => "orders ${n}"; case Mine.Paid(int n) => "users ${n}"; default => "none"; });
`
	want := "users 4\n"

	ev, vm := parityOutputsModulesDir(t, writeIdentityModules(t), program)

	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
