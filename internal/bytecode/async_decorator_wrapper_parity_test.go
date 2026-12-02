package bytecode_test

import (
	"strings"
	"testing"
)

const asyncWrapperDecorators = `class AW { any n; func AW(any n) { this.n = n; } async func call(int x): int { return await (this.n)(x) + 1; } }
class SW { any n; func SW(any n) { this.n = n; } func call(int x): int { return await (this.n)(x) + 2; } }
class VW { any n; func VW(any n) { this.n = n; } async func call(any ...a): any { return await (this.n)(...a); } }
class Statics { static async func wrap(int x): int { return x * 100; } }
func boundAsync(any next): any { return AW(next).call; }
func boundSync(any next): any { return SW(next).call; }
func boundVariadic(any next): any { return VW(next).call; }
func closureAsync(any next): any { return async (int x) => (await next(x)) + 3; }
func nestedAsync(any next): any { async func inner(int x): int { return await next(x) + 4; } return inner; }
func staticAsync(any next): any { return Statics.wrap; }
`

const asyncWrapperDecorated = `class Account {
    int base = 10;
    @boundAsync async func am(int x): int { return x + this.base; }
    @boundAsync func sm(int x): int { return x + this.base; }
    @boundSync async func as2(int x): int { return x + this.base; }
    @closureAsync async func ca(int x): int { return x + this.base; }
    @nestedAsync async func na(int x): int { return x + this.base; }
    @staticAsync async func sa(int x): int { return x; }
    @boundAsync static async func st(int x): int { return x + 1000; }
    @boundVariadic async func ov(int x): int { return x + this.base; }
    @boundVariadic async func ov(int x, int y): int { return x + y + this.base; }
    @boundAsync async func boom(int x): int { throw ValueError("bad ${x}"); }
}
class Savings extends Account { func Savings() { this.base = 50; } }
@boundAsync async func top(int x): int { return x + 500; }
func nested(int x): int {
    @boundAsync async func n(int y): int { return y * 2; }
    return await n(x);
}
func report(): list<any> {
    let a = Savings();
    let mv = a.am;
    let sv = Account.st;
    let ovv = a.ov;
    let rm = reflect.method(a, "am");
    let ru = reflect.method(Account, "am");
    let out = [await Account().am(1), await a.am(1), await a.sm(1), await a.as2(1), await a.ca(1), await a.na(1), await a.sa(1), await Account.st(1)];
    out.extend([await a.ov(1), await a.ov(1, 2), await top(1), nested(3), await mv(2), await sv(2), await ovv(5, 5), await rm(3), await ru(a, 4)]);
    try { await a.boom(7); } catch (ValueError e) { out.push(e.message); }
    return out;
}
async func inTask(): list<any> { return report(); }
`

const asyncWrapperRun = `io.println(report());
io.println(await inTask());
`

const asyncWrapperLine = `[12, 52, 52, 53, 54, 55, 100, 1002, 51, 53, 502, 7, 53, 1003, 60, 54, 55, "bad 7"]` + "\n"

func exportDeclarations(source string) string {
	return strings.NewReplacer(
		"\nclass ", "\nexport class ",
		"\nfunc ", "\nexport func ",
		"\nasync func ", "\nexport async func ",
		"\n@boundAsync async func ", "\n@boundAsync export async func ",
	).Replace("\n" + source)[1:]
}

func TestAsyncDecoratorWrapperValueOnBothBackends(t *testing.T) {
	source := "import io;\nimport reflect;\n" + asyncWrapperDecorators + asyncWrapperDecorated + asyncWrapperRun
	want := asyncWrapperLine + asyncWrapperLine
	ev, vm := parityOutputs(t, source)
	if ev != vm || ev != want {
		t.Fatalf("no loader: evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
	ev, vm = parityModuleOutputs(t, map[string]string{}, source)
	if ev != vm || ev != want {
		t.Fatalf("loader: evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestAsyncDecoratorWrapperFromAnotherModuleOnBothBackends(t *testing.T) {
	modules := map[string]string{"awwrappers.gb": "module awwrappers;\n" + exportDeclarations(asyncWrapperDecorators)}
	source := "import io;\nimport reflect;\nfrom awwrappers import boundAsync, boundSync, boundVariadic, closureAsync, nestedAsync, staticAsync;\n" + asyncWrapperDecorated + asyncWrapperRun
	want := asyncWrapperLine + asyncWrapperLine
	ev, vm := parityModuleOutputs(t, modules, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestAsyncDecoratorWrapperOnImportedMembersOnBothBackends(t *testing.T) {
	modules := map[string]string{"awdecorated.gb": "module awdecorated;\nimport reflect;\n" + exportDeclarations(asyncWrapperDecorators+asyncWrapperDecorated)}
	source := `import io;
import awdecorated as d;
io.println(d.report());
io.println(await d.inTask());
let a = d.Savings();
let mv = a.am;
let sv = d.Account.st;
io.println([await a.am(1), await a.ca(1), await mv(2), await sv(2), await d.top(1), await a.ov(1, 2), d.nested(4)]);
async func viaTask(): int { return await a.am(3); }
io.println(await viaTask());
`
	want := asyncWrapperLine + asyncWrapperLine + "[52, 54, 53, 1003, 502, 53, 9]\n54\n"
	ev, vm := parityModuleOutputs(t, modules, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
