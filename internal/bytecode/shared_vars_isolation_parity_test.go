package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeModules(t *testing.T, modules map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range modules {
		if err := os.WriteFile(filepath.Join(dir, name+".gb"), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

var countingModules = map[string]string{
	"varsinner": `module varsinner;
export int deep = 0;
list<int> kept = [];
export func dive(int step): int { deep = deep + step; kept.push(step); return deep; }
export func depth(): string { return "${deep}${kept}"; }
`,
	"varsouter": `module varsouter;
import varsinner;
import async;
export int level = 0;
export string name = "start";
int gone = 1;
export func raise(int step): string { level = level + step; name = "${name}+${step}"; varsinner.dive(step); return state(); }
export func raiseInTask(int step): string { return async.await(async.run(func(): string { return raise(step); })) as string; }
export func state(): string { return "${level} ${name} ${varsinner.depth()}"; }
export func drop(): void { del gone; }
export func dropped(): bool { try { return gone == 0; } catch (Error e) { return true; } }
`,
}

const isolatedRequestsProgram = `import async;
import async.channel as ch;
import http;
import io;
import varsouter;
import varsinner;
from varsouter import level;

int hits = 0;
string label = "program";
list<int> seen = [];
int removed = 1;
func counter(): any {
    int own = 0;
    any mixed = "none";
    return func(int step): string { own = own + step; mixed = own % 2 == 0 ? own : "odd ${own}"; return "${own}/${mixed}"; };
}
let count = counter();
let entered = ch.Channel<int>(0);
let go = ch.Channel<int>(0);

func handle(http.Request req): http.Response {
    hits = hits + 1;
    label = "${label}>${req.path}";
    seen.push(hits);
    varsouter.raise(1);
    count(1);
    let inTask = async.await(async.run(func(): string {
        hits = hits + 10;
        label = "${label}>task";
        async.await(async.run(func(): void { seen.push(hits); }));
        return "${count(1)} ${varsouter.raiseInTask(2)}";
    }));
    del removed;
    varsouter.drop();
    if (req.path == "/hold") { entered.send(1); go.recv(); }
    return http.response("${hits} ${label} ${seen} | ${inTask} | ${count(0)} ${varsouter.state()} ${varsouter.level} ${level} ${varsinner.deep} ${varsouter.dropped()}");
}
func program(): string {
    return "${hits} ${label} ${seen} ${removed} | ${count(0)} | ${varsouter.state()} ${varsouter.level} ${level} ${varsinner.deep} ${varsouter.dropped()}";
}
PRIME
let server = http.listen("127.0.0.1:0", handle);
let url = "http://" + http.serverAddr(server);
io.println(http.get(url + "/a").text());
io.println(http.get(url + "/b").text());
io.println("program: ${program()}");
let held = async.run(func(): string { return http.get(url + "/hold").text(); });
entered.recv();
io.println("while held: ${program()}");
hits = 5; label = "changed"; seen = [7]; varsouter.raise(3); count(3);
async.await(async.run(func(): void { hits = hits + 1; varsouter.raise(3); count(1); }));
io.println("changed: ${program()}");
go.send(1);
io.println("held: ${async.await(held)}");
io.println("program: ${program()}");
io.println(http.get(url + "/c").text());
http.close(server);
io.println("program: ${program()}");
`

func TestIsolatedRequest_VariablesAndTasks_StayApartFromProgramAndOtherRequests(t *testing.T) {
	const want = `11 program>/a>task [1, 11] | 2/2 3 start+1+2 3[1, 2] | 2/2 3 start+1+2 3[1, 2] 3 3 3 true
11 program>/b>task [1, 11] | 2/2 3 start+1+2 3[1, 2] | 2/2 3 start+1+2 3[1, 2] 3 3 3 true
program: 0 program [] 1 | 0/0 | 0 start 0[] 0 0 0 false
while held: 0 program [] 1 | 0/0 | 0 start 0[] 0 0 0 false
changed: 6 changed [7] 1 | 4/4 | 6 start+3+3 6[3, 3] 6 6 6 false
held: 11 program>/hold>task [1, 11] | 2/2 3 start+1+2 3[1, 2] | 2/2 3 start+1+2 3[1, 2] 3 3 3 true
program: 6 changed [7] 1 | 4/4 | 6 start+3+3 6[3, 3] 6 6 6 false
17 changed>/c>task [7, 7, 17] | 6/6 9 start+3+3+1+2 9[3, 3, 1, 2] | 6/6 9 start+3+3+1+2 9[3, 3, 1, 2] 9 9 9 true
program: 6 changed [7] 1 | 4/4 | 6 start+3+3 6[3, 3] 6 6 6 false
`
	starts := map[string]string{
		"request starts the first task": "",
		"program starts the first task": "async.await(async.run(func(): void { count(0); varsouter.state(); }));",
	}
	for name, prime := range starts {
		t.Run(name, func(t *testing.T) {
			dir := writeModules(t, countingModules)

			ev, vm := parityOutputsModulesDir(t, dir, strings.Replace(isolatedRequestsProgram, "PRIME", prime, 1))

			if ev != want {
				t.Errorf("evaluator:\n%s\nwant:\n%s", ev, want)
			}
			if vm != want {
				t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
			}
		})
	}
}

func TestIsolatedRequest_ModuleFirstImportedInside_KeepsItsVariablesPerRequest(t *testing.T) {
	dir := writeModules(t, countingModules)
	const want = `1 start+1 1[1]|3 start+1+2 3[1, 2]
1 start+1 1[1]|3 start+1+2 3[1, 2]
program: 5 start+5 5[5]
6 start+5+1 6[5, 1]|8 start+5+1+2 8[5, 1, 2]
program: 11 start+5+6 11[5, 6]
`

	ev, vm := parityOutputsModulesDir(t, dir, `import async;
import http;
import io;
func handle(http.Request req): http.Response {
    import varsouter;
    let first = varsouter.raise(1);
    return http.response("${first}|${varsouter.raiseInTask(2)}");
}
let server = http.listen("127.0.0.1:0", handle);
let url = "http://" + http.serverAddr(server);
io.println(http.get(url).text());
io.println(async.await(async.run(func(): string { return http.get(url).text(); })));
import varsouter;
io.println("program: ${varsouter.raiseInTask(5)}");
io.println(http.get(url).text());
io.println("program: ${varsouter.raise(6)}");
http.close(server);
`)

	if ev != want {
		t.Errorf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}

func TestIsolatedRequest_TaskOutlivingTheReply_ReachesNoLaterRequest(t *testing.T) {
	dir := writeModules(t, countingModules)
	const want = `1 1 start+1 1[1]
1 1 start+1 1[1]
1 1 start+1 1[1]
late: 101 21 start+1+20 21[1, 20]
late: 101 21 start+1+20 21[1, 20]
late: 101 21 start+1+20 21[1, 20]
program: 0 0 start 0[]
`

	ev, vm := parityOutputsModulesDir(t, dir, `import async;
import async.channel as ch;
import http;
import io;
import varsouter;
int hits = 0;
let go = ch.Channel<int>(0);
let done = ch.Channel<string>(0);
func handle(http.Request req): http.Response {
    async.run(func(): void {
        go.recv();
        hits = hits + 100;
        done.send("late: ${hits} ${varsouter.raise(20)}");
    });
    hits = hits + 1;
    return http.response("${hits} ${varsouter.raise(1)}");
}
let server = http.listen("127.0.0.1:0", handle);
let url = "http://" + http.serverAddr(server);
for (i in 1..3) { io.println(http.get(url).text()); }
for (i in 1..3) { go.send(i); io.println(done.recv()); }
http.close(server);
io.println("program: ${hits} ${varsouter.state()}");
`)

	if ev != want {
		t.Errorf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}
