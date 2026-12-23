package bytecode_test

import "testing"

const sharedHandlerRaceProgram = `import async;
import collections;
import http;
import io;
import web.websocket as ws;

func logged(callable next): callable {
    return func(any ...args): any { return next(...args); };
}

func viaNative(callable next): callable {
    return func(any ...args): any {
        list<any> out = [];
        for (v in collections.lazyMap([args[0]], func(any x): any { return next(x); })) {
            out.push(v);
        }
        return out[0];
    };
}

class Ticker {
    int n = 0;

    @logged
    func tick(): int {
        this.n = this.n + 1;
        return this.n;
    }
}

class Named {
    string name;

    func Named(string name) { this.name = name; }

    @logged
    func describe(string path): string {
        return this.name + path;
    }

    @viaNative
    func viaNativeDescribe(string path): string {
        return this.name + path;
    }

    @logged
    func serve(): any {
        return http.listen("127.0.0.1:0", func(dict<string, any> req): any {
            return {"status": 200, "body": this.describe(req["path"] as string), "headers": {}};
        }, {"shareHandler": true});
    }
}

@logged
func decoratedHandler(dict<string, any> req): any {
    return {"status": 200, "body": "decorated" + (req["path"] as string), "headers": {}};
}

let named = Named("named");
let servers = [
    http.listen("127.0.0.1:0", decoratedHandler, {"shareHandler": true}),
    http.listen("127.0.0.1:0", func(dict<string, any> req): any {
        return {"status": 200, "body": named.describe(req["path"] as string), "headers": {}};
    }, {"shareHandler": true}),
    Named("inner").serve(),
    http.listen("127.0.0.1:0", func(dict<string, any> req): any {
        return http.stream(func(http.StreamHandle handle): void {
            http.streamWrite(handle, named.describe("/stream"));
            http.streamClose(handle);
        });
    }, {"shareHandler": true})
];
let socketServer = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
    return ws.upgrade(func(ws.Connection conn): void {
        conn.sendText(named.describe("/socket"));
        conn.close();
    });
}, {"shareHandler": true});

async func fetchAll(int n): list<string> {
    list<string> seen = [];
    for (let int i = 0; i < n; i = i + 1) {
        for (s in servers) {
            let body = http.get("http://" + http.serverAddr(s) + "/p").text();
            if (!seen.contains(body)) {
                seen.push(body);
            }
        }
        let conn = ws.connect("ws://" + http.serverAddr(socketServer) + "/");
        let text = conn.readText();
        conn.close();
        if (!seen.contains(text)) {
            seen.push(text);
        }
    }
    return seen;
}

let task = fetchAll(15);
let t = Ticker();
while (!async.done(task)) {
    t.tick();
}
io.println("bodies=${(await task).join(",")} ticked=${t.n > 0}");
for (s in servers) {
    http.close(s);
}
http.close(socketServer);
io.println("same goroutine: ${Named("sync").viaNativeDescribe("/p")}");
`

func TestSharedHandlersWhileRegisteringVMRunsDecoratedMethod(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, sharedHandlerRaceProgram)

	want := "bodies=decorated/p,named/p,inner/p,named/stream,named/socket ticked=true\n" +
		"same goroutine: sync/p\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}
