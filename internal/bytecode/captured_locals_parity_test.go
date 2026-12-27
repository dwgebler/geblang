package bytecode_test

import (
	"testing"
)

const capturedLocalsPrelude = `import async;
import async.channel as ch;
import http;
import io;
int turns = 4000;
/* Assigns values of every kind in turn; look must only ever find one of them whole. */
func churn(callable assign): void {
    for (int i = 0; i < turns; i++) { assign(7); assign("abc"); assign([1]); assign(null); assign(1.5f); assign("de"); assign(true); }
}
func whole(any v): bool {
    return v == null || v == 7 || v == "abc" || v == "de" || v == 1.5f || v == true || (v instanceof list && (v as list<any>).length() == 1);
}
func contend(callable assign, callable look): string {
    let a = async.run(func(): void { churn(assign); });
    let b = async.run(func(): void { churn(assign); });
    int bad = 0;
    while (!a.done() || !b.done()) { if (!whole(look())) { bad++; } }
    async.await(a); async.await(b);
    async.await(async.run(func(): void { assign("task"); }));
    let fromTask = look();
    assign("program");
    let seen = async.await(async.run(func(): any { return look(); }));
    return "${bad} ${fromTask} ${seen}";
}
`

func TestCapturedLocals_AssignedByTasks_AreNeverTornAndAreSharedAtOnce(t *testing.T) {
	const want = "0 task program\n"
	cases := map[string]string{
		"closures over one local": `
func go(): string { any x = 7; return contend(func(any v): void { x = v; }, func(): any { return x; }); }
io.println(go());`,
		"through nested closures": `
func go(): string { any x = 7; let make = func(): any { return func(any v): void { let deep = func(): void { x = v; }; deep(); }; }; return contend(make() as callable, func(): any { return x; }); }
io.println(go());`,
		"stored in a container first": `
func go(): string { any x = 7; let kept = {"assign": func(any v): void { x = v; }, "look": func(): any { return x; }}; kept["assign"](null); return contend(kept["assign"] as callable, kept["look"] as callable); }
io.println(go());`,
		"stored in an object first": `
class Holder { callable assign; callable look; func Holder(callable a, callable l) { this.assign = a; this.look = l; } }
func go(): string { any x = 7; let h = Holder(func(any v): void { x = v; }, func(): any { return x; }); return contend(func(any v): void { let f = h.assign; f(v); }, func(): any { let f = h.look; return f(); }); }
io.println(go());`,
		"parameter": `
func go(any x): string { return contend(func(any v): void { x = v; }, func(): any { return x; }); }
io.println(go(7));`,
		"loop variable": `
func go(): string { string got = ""; for (item in [7]) { any x = item; got = contend(func(any v): void { x = v; }, func(): any { return x; }); } return got; }
io.println(go());`,
		"generator body": `
func gen(): generator<string> { any x = 7; let f = func(any v): void { x = v; }; yield "skip"; yield contend(f, func(): any { return x; }); }
for (s in gen()) { if (s != "skip") { io.println(s); } }`,
		"read and assigned by the declaring function": `
func go(): string {
    any x = 7;
    let t = async.run(func(): void { churn(func(any v): void { x = v; }); });
    int bad = 0;
    while (!t.done()) { any now = x; if (!whole(now)) { bad++; } x = "abc"; x = 7; }
    async.await(t);
    async.await(async.run(func(): void { x = "task"; }));
    let fromTask = x;
    x = "program";
    return "${bad} ${fromTask} ${async.await(async.run(func(): any { return x; }))}";
}
io.println(go());`,
		"isolated request": `
func handle(http.Request r): http.Response { any x = 7; return http.response(contend(func(any v): void { x = v; }, func(): any { return x; })); }
let server = http.listen("127.0.0.1:0", handle);
io.println(http.get("http://" + http.serverAddr(server)).text());
http.close(server);`,
		"module variable": `
any x = 7;
io.println(contend(func(any v): void { x = v; }, func(): any { return x; }));`,
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityOutputsModulesDir(t, t.TempDir(), capturedLocalsPrelude+source)

			if ev != want {
				t.Errorf("evaluator: %q, want %q", ev, want)
			}
			if vm != want {
				t.Fatalf("vm: %q, want %q", vm, want)
			}
		})
	}
}

func TestCapturedLocals_AfterTasksEnded_BehaveLikePlainVariables(t *testing.T) {
	const want = "1 2 [4, 4] error\n[\"0:0\", \"1:1\", \"2:2\"]\n3\n"

	ev, vm := parityOutputsModulesDir(t, t.TempDir(), `import async;
import io;
func go(): void {
    int n = 0; any gone = 1;
    let bump = func(): int { n = n + 1; return n; };
    async.await(async.run(func(): void { bump(); }));
    let first = n;
    bump();
    list<callable> later = [];
    for (int i = 0; i < 4; i++) { if (i < 2) { later.push(func(): int { return i; }); } }
    let drop = func(): void { del gone; };
    async.await(async.run(drop));
    string left = "kept";
    try { left = "${gone}"; } catch (Error e) { left = "error"; }
    io.println("${first} ${n} ${[f() for f in later]} ${left}");
    list<any> tasks = [];
    for (v in 0..2) { int own = v; tasks.push(async.run(func(): string { own = own + 0; return "${v}:${own}"; })); }
    io.println("${[async.await(t) as string for t in tasks]}");
}
go();
func counter(): callable { int c = 0; return func(): int { c++; return c; }; }
let c = counter();
c(); async.await(async.run(c));
io.println("${c()}");
`)

	if ev != want {
		t.Errorf("evaluator: %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: %q, want %q", vm, want)
	}
}
