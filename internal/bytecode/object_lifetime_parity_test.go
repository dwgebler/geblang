package bytecode_test

import (
	"strings"
	"testing"
)

const lifetimeProgram = `import async; import async.channel as channel; import http; import io;
let events = channel.Channel(50);
class R {
    string n; bool open = true;
    func R(string n) { this.n = n; }
    func ~R() { this.open = false; events.send("closed ${this.n}"); }
}
func show(int count): void { for (i in 0..<count) { io.println(events.recv()); } }
async func make(string n): R { return R(n); }
func get(any v, string p): string { return http.get("http://" + http.serverAddr(v) + p).text(); }
`

func TestObjectLifetime_IsolatedServer_EndsWithTheRequestOrTask(t *testing.T) {
	source := lifetimeProgram + `
let gate = channel.Channel(1);
let v = http.listen("127.0.0.1:0", func(http.Request q): any {
    let own = R("own");
    if (q.path == "/task") { let t = await make("awaited"); return http.response("task ${t.open}"); }
    if (q.path == "/async") {
        return (async func(): any { let t = await make("inner"); return http.response("async ${t.open} ${own.open}"); })();
    }
    async.run(func(): void {
        let b = R("background");
        gate.recv();
        let made = await make("nested");
        events.send("background ${b.open} ${made.open}");
    });
    return http.response("started");
});
io.println(get(v, "/task"));
show(2);
io.println(get(v, "/async"));
show(2);
io.println(get(v, "/background"));
show(1);
gate.send(true);
show(3);
http.close(v);
`
	want := "task true\nclosed awaited\nclosed own\nasync true true\nclosed inner\nclosed own\nstarted\nclosed own\nbackground true true\nclosed nested\nclosed background\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestObjectLifetime_IsolatedStream_EndsWithTheCallback(t *testing.T) {
	source := lifetimeProgram + `
let v = http.listen("127.0.0.1:0", func(http.Request q): any {
    return http.stream(func(any s): void {
        let c = R("stream");
        let t = await make("streamtask");
        http.streamWrite(s, "${c.open} ${t.open}");
    });
});
io.println(get(v, "/"));
show(2);
http.close(v);
`
	want := "true true\nclosed streamtask\nclosed stream\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestObjectLifetime_KeptBySharedServer_EndsWithTheProgram(t *testing.T) {
	source := strings.Replace(lifetimeProgram, "events.send(", "io.println(", 1) + `
dict<string, any> cache = {};
let v = http.listen("127.0.0.1:0", func(http.Request q): any {
    if (!cache.contains("c")) { cache["c"] = R("cached"); }
    let c = cache["c"] as R;
    return http.stream(func(any s): void {
        if (!cache.contains("s")) { cache["s"] = R("stream"); }
        http.streamWrite(s, "${c.open} ${(cache["s"] as R).open}");
    });
}, {"shareHandler": true});
io.println(get(v, "/"));
io.println(get(v, "/"));
http.close(v);
io.println("end");
`
	want := "true true\ntrue true\nend\nclosed stream\nclosed cached\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestObjectLifetime_MadeByAModuleOrTask_EndsWithTheProgram(t *testing.T) {
	modules := map[string]string{"res.gb": `module res;
import io;
export class Base { func ~Base() { io.println("closed base"); } }
export class R extends Base {
    string n; bool open = true;
    func R(string n) { this.n = n; }
    func ~R() { this.open = false; io.println("closed ${this.n}"); }
}
export let shared = R("module");
export async func make(string n): R { return R(n); }
`}
	source := `import async; import io; import res;
class Local extends res.R { func Local() { parent("local"); } func ~Local() { io.println("closed local"); } }
func items(): generator<res.R> { yield res.R("generated"); }
let task = await res.make("task");
let run = await async.run(func(): any { return Local(); });
for (r in items()) { io.println("item ${r.open}"); }
let gone = await res.make("deleted");
del gone;
io.println("${res.shared.open} ${task.open} ${run.open}");
io.println("end");
`
	want := "item true\nclosed deleted\nclosed base\ntrue true true\nend\nclosed generated\nclosed base\nclosed local\nclosed local\nclosed base\nclosed task\nclosed base\nclosed module\nclosed base\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestObjectLifetime_StreamCallbackReturningATask_EndsAfterTheTask(t *testing.T) {
	source := lifetimeProgram + `
let v = http.listen("127.0.0.1:0", func(http.Request q): any {
    return http.stream(func(any s): any {
        let c = R(q.path);
        return async.run(func(): any {
            await async.sleep(5);
            return async.run(func(): void {
                await async.sleep(5);
                http.streamWrite(s, "${c.open}");
                if (q.path == "/fail") { throw ValueError("late"); }
            });
        });
    });
});
for (path in ["/ok", "/fail"]) {
    io.println(get(v, path));
    show(1);
}
http.close(v);
`
	want := "true\nclosed /ok\ntrue\nclosed /fail\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
