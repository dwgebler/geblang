package bytecode_test

import "testing"

func TestAsyncRun_CancelledWhileAMethodWaits_StopsTheMethod(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"workers.gb": `module workers;
import async;
import async.channel as channel;

export list<string> log = [];
export let started = channel.Channel(16);
export let gate = channel.Channel(16);

export async func work(string name): any {
    started.send(name);
    gate.recv();
    await async.sleep(1);
    log.push("ran on: " + name);
    return name;
}

func passing(callable f): callable { return func(any ...args): any { return f(...args); }; }

export class Worker {
    async func plain(): any { return finish("plain"); }
    func over(int x): any { return x; }
    async func over(): any { return finish("over"); }
    static func fixed(int x): any { return x; }
    static async func fixed(): any { return finish("fixed"); }
    @passing
    async func wrapped(): any { return finish("wrapped"); }
}

func finish(string name): any {
    started.send(name);
    gate.recv();
    await async.sleep(1);
    log.push("ran on: " + name);
    return name;
}
`}, `import async;
import io;
import reflect;
import workers;

class Local extends workers.Worker {
    async func own(): any {
        workers.started.send("own");
        workers.gate.recv();
        await async.sleep(1);
        workers.log.push("ran on: own");
        return "own";
    }
}

let local = Local();
let jobs = [workers.Worker().plain as any, local.plain, local.own, local.over, workers.Worker.fixed, Local.fixed, local.wrapped, reflect.method(local, "plain")];
for (job in jobs) {
    let task = async.run(job);
    workers.started.recv();
    task.cancel();
    workers.gate.send(1);
    try {
        await task;
        io.println("finished");
    } catch (CancelledError e) {
        io.println("cancelled");
    }
    /* A stopped method leaves its token, which would let the next one run early. */
    workers.gate.tryRecv();
}
await async.sleep(30);
io.println(workers.log);
for (job in jobs) {
    workers.gate.send(1);
    io.println(await async.run(job));
}
`)
	want := "cancelled\ncancelled\ncancelled\ncancelled\ncancelled\ncancelled\ncancelled\ncancelled\n[]\nplain\nplain\nown\nover\nfixed\nfixed\nwrapped\nplain\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestIsolatedHandler_ReturningATask_KeepsItsObjectsUntilTheTaskEnds(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"pages.gb": `module pages;
import async;
import http;
import io;

export class Session {
    string name;
    func Session(string name) { this.name = name; }
    func ~Session() { io.println("closed " + this.name); }
}

export func imported(http.Request request): any {
    let session = Session("imported");
    return async.run(func(): any {
        await async.sleep(2);
        io.println("using " + session.name);
        return http.response("ok");
    });
}
`}, `import async;
import http;
import io;
import pages;

func handle(http.Request request): any {
    let session = pages.Session("own");
    return async.run(func(): any {
        await async.sleep(2);
        io.println("using " + session.name);
        return http.response("ok");
    });
}
func failing(http.Request request): any {
    let session = pages.Session("failing");
    return async.run(func(): any {
        await async.sleep(2);
        io.println("using " + session.name);
        throw ValueError("bad");
    });
}
for (handler in [handle as any, pages.imported, failing]) {
    let server = http.listen("127.0.0.1:0", handler);
    io.println(http.get("http://" + http.serverAddr(server) + "/").status());
    http.close(server);
}
`)
	want := "using own\nclosed own\n200\nusing imported\nclosed imported\n200\nusing failing\nclosed failing\n500\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestStaticOverloads_AsCallbacks_AreChosenByWhatTheCallerPasses(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"site.gb": `module site;
import http;

export class Site {
    static func page(dict<string, any> data, int n): any { return "no"; }
    static func page(http.Request request): any { return http.response("page " + request.path); }
    static func pick(int x): any { return x; }
    static async func pick(): any { return 42; }
}
`}, `import async;
import http;
import io;
import site;
import web;

class Local {
    static func page(dict<string, any> data, int n): any { return "no"; }
    static func page(http.Request request): any { return http.response("local " + request.path); }
}
class Derived extends site.Site {}

for (handler in [Local.page as any, site.Site.page, Derived.page]) {
    let server = http.listen("127.0.0.1:0", handler);
    io.println(http.get("http://" + http.serverAddr(server) + "/a").text());
    http.close(server);
    let app = web.new();
    web.get(app, "/b", handler);
    io.println(web.handle(app, {"method": "GET", "path": "/b"})["body"]);
}
io.println(await async.run(site.Site.pick));
io.println(await async.run(Derived.pick));
`)
	want := "local /a\nlocal /b\npage /a\npage /b\npage /a\npage /b\n42\n42\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
