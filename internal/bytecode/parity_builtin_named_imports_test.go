package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeShadowDonors(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range map[string]string{
		"shadowlib.gb": `module shadowlib;
export class Range { func tag(): string { return "range"; } }
export class NumRange extends Range { func tag(): string { return "num"; } }
export class Decimal {}
export class List {}
export class SubList extends List {}
export class Request {}
export class SubRequest extends Request {}
export class IoError { func tag(): string { return "mine"; } }
export class SubIoError extends IoError {}
export class Unrelated {}
export enum Dict { One }
export interface Named { func tag(): string; }
`,
		"overloadlib.gb": `module overloadlib;
export class Animal { func tag(): string { return "animal"; } }
export class Dog extends Animal { func tag(): string { return "dog"; } }
export class Rock { func tag(): string { return "rock"; } }
export class Base { string made; func Base(Dog v) { this.made = "dog"; } func Base(Rock v) { this.made = "rock"; } func pick(Dog v): string { return "dog"; } func pick(Rock v): string { return "rock"; } }
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestParityImportedTypesNamedLikeBuiltinTypes(t *testing.T) {
	dir := writeShadowDonors(t)
	const prelude = `import io;
import shadowlib;
from shadowlib import Range, NumRange, List, SubList, Request, SubRequest, IoError, SubIoError, Decimal, Dict, Unrelated;
func refused(func(): any run): void { try { run(); io.println("accepted"); } catch (Error e) { io.println(e.class); } }
func num(): NumRange { return NumRange(); }
`
	for name, tc := range map[string]struct{ body, want string }{
		"argument":   {`func f(Range r): string { return r.tag(); } io.println(f(num())); io.println(f(r: NumRange()));`, "num\nnum\n"},
		"variable":   {`Range r = num(); io.println(r.tag()); ?Range n = num(); io.println(typeof(n)); Range|int u = num(); io.println(typeof(u));`, "num\nNumRange\nNumRange\n"},
		"return":     {`func f(): Range { return num(); } io.println(f().tag());`, "num\n"},
		"collection": {`func sub(): SubList { return SubList(); } List l = sub(); io.println(typeof(l)); func f(list<Range> rs): int { return rs.length(); } list<NumRange> ns = [num()]; io.println(f(ns)); func g(Dict d): string { return "${typeof(d)}"; } io.println(g(Dict.One));`, "SubList\n1\nDict\n"},
		"native":     {`func sub(): SubRequest { return SubRequest(); } Request r = sub(); io.println(typeof(r)); func f(Request r): string { return "ok"; } io.println(f(sub()));`, "SubRequest\nok\n"},
		"error":      {`func sub(): SubIoError { return SubIoError(); } IoError r = sub(); io.println(r.tag()); func f(IoError r): string { return r.tag(); } io.println(f(sub()));`, "mine\nmine\n"},
		"overload":   {`func f(Range r): string { return "range"; } func f(int n): string { return "int"; } io.println(f(num())); io.println(f(1));`, "range\nint\n"},
		"unrelated":  {`any x = Unrelated(); refused(func(): any { Range r = x; return r; }); refused(func(): any { List r = x; return r; }); refused(func(): any { Dict r = x; return r; }); any n = 5; refused(func(): any { Decimal d = n; return d; }); refused(func(): any { List l = [1] as any; return l; });`, "TypeError\nTypeError\nTypeError\nTypeError\nTypeError\n"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityOutputsModulesDir(t, dir, prelude+tc.body)
			if ev != tc.want || vm != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
