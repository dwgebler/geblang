package bytecode_test

import "testing"

const webCallbackRaceProgram = `import async;
import io;
import web;

let int seen = 0;

func logged(callable next): callable {
    return func(any ...args): any { return next(...args); };
}

class Ticker {
    int n = 0;

    @logged
    func tick(): int {
        this.n = this.n + 1;
        return this.n;
    }

    @logged
    func handleNow(any app): string {
        return web.handle(app, {"method": "GET", "path": "/x", "headers": {}, "query": {}})["body"] as string;
    }
}

let app = web.new();
web.get(app, "/x", func(dict<string, any> req): any {
    return {"status": 200, "body": "ok", "headers": {}};
});
web.before(app, func(dict<string, any> req): any {
    seen = seen + 1;
    return null;
});

async func handleAll(int n): int {
    int ok = 0;
    for (let int i = 0; i < n; i = i + 1) {
        if (web.handle(app, {"method": "GET", "path": "/x", "headers": {}, "query": {}})["body"] == "ok") {
            ok = ok + 1;
        }
    }
    return ok;
}

let task = handleAll(200);
let t = Ticker();
while (!async.done(task)) {
    t.tick();
}
io.println("ok=${await task} ticked=${t.n > 0}");
seen = 0;
io.println("from decorated method: ${t.handleNow(app)} seen=${seen}");
`

func TestWebCallbackWhileRegisteringVMRunsDecoratedMethod(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, webCallbackRaceProgram)

	want := "ok=200 ticked=true\nfrom decorated method: ok seen=1\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}
