package bytecode_test

import (
	"strings"
	"testing"
)

const importedTaskLib = `module lib;
import async; from async.channel import Channel;
export let ready = Channel(0); export let resume = Channel(0);
func wrap(callable f): callable { return func(any ... a): any { return f(...a); }; }
func awrap(callable f): callable { return async func(any ... a): any { any r = f(...a); return await r; }; }
func work(any h): any { h(); h(); ready.send(1); resume.recv(); h(); return 1; }
export async func consume(any h): any { return work(h); }
export async func over(any h): any { return work(h); }
export async func over(any h, int n): any { return work(h); }
@wrap export async func deco(any h): any { return work(h); }
@awrap export async func adeco(any h): any { return work(h); }
export class C { async func m(any h): any { return work(h); } @awrap static async func s(any h): any { return work(h); } }
export enum E { A; async func m(any h): any { return work(h); } }
export func closure(): any { int n = 0; return async func(any h): any { n = n + 1; return work(h); }; }
export func start(any h): any { return async.run(func(): any { return work(h); }); }
export let forms = [consume, over, deco, adeco, C().m, C.s, E.A.m, closure(), start];
`

const importedTaskCaller = `
int count = 0;
class H { func __invoke(): any { count = count + 1; return count; } func bump(): any { count = count + 1; return count; } }
func plain(): any { count = count + 1; return count; }
func check(any f): void {
    for (h in [H(), H().bump, plain]) {
        count = 0;
        let task = f(h);
        lib.ready.recv();
        int seen = count;
        count = count + 100;
        lib.resume.send(1);
        await task;
        if (seen != 2 || count != 103) { io.print("lost ${seen} ${count} "); }
    }
}
`

func TestImportedAsyncFunction_CallsBackWhileItsCallerRuns_SharesTheCallersVariables(t *testing.T) {
	modules := map[string]string{
		"lib.gb":  importedTaskLib,
		"home.gb": "module home;\nimport io; import lib;\n" + importedTaskCaller + "export func run(): void { for (f in lib.forms) { check(f); } check(lib.consume); }\nexport async func arun(): void { run(); }\n",
	}
	source := "import home; import io; import lib;\n" + importedTaskCaller + "for (f in lib.forms) { check(f); }\ncheck(lib.consume);\nhome.run();\nawait home.arun();\nio.println(\"done\");\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != "done\n" {
		t.Fatalf("evaluator: got %q", ev)
	}
	if vm != "done\n" {
		t.Fatalf("vm: got %q", vm)
	}
}

func TestImportedAsyncFunction_OutlivesItsCaller_WritesToTheModule(t *testing.T) {
	home := "module home;\nimport lib;\nint n = 0;\nfunc bump(): any { n = n + 1; return n; }\nexport func start(): any { n = 10; return lib.consume(bump); }\nexport func add(int k): int { n = n + k; return n; }\n"
	source := `import home; import io; import lib;
let task = home.start();
lib.ready.recv();
io.println(home.add(100));
lib.resume.send(1);
await task;
io.println(home.add(0));
`

	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": importedTaskLib, "home.gb": home}, source)

	if want := "112\n113\n"; ev != want || vm != want {
		t.Fatalf("got evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestTaskWrites_AfterTheTaskResumedItsOwnGenerator_AreKept(t *testing.T) {
	source := `import async; import io;
int seen = 0;
func gen(list<any> box): generator<int> { box[0] = step(box); yield 1; yield 2; }
async func step(list<any> box): void { await async.sleep(1); box[1].next(); seen = seen + 1; }
for (i in 0..<3) {
    list<any> box = [null, null];
    box[1] = gen(box);
    box[1].next();
    await box[0];
    io.println(seen);
}
/* Each generator's task resumes the other one. */
int left = 0; int right = 0;
func pair(list<any> box, int k): generator<int> { box[k] = cross(box, k); yield 1; yield 2; }
async func cross(list<any> box, int k): void { await async.sleep(1); box[3 - k].next(); if (k == 0) { left = left + 1; } else { right = right + 1; } }
for (i in 0..<20) {
    list<any> box = [null, null, null, null];
    box[2] = pair(box, 0); box[3] = pair(box, 1);
    box[2].next(); box[3].next();
    await box[0]; await box[1];
}
io.println("${left} ${right}");
`
	want := strings.Join([]string{"1", "2", "3", "20 20", ""}, "\n")

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
