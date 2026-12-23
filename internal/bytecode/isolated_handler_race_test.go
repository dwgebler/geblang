package bytecode_test

import "testing"

const isolatedHandlerRaceProgram = `import async;
import http;
import io;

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
}

class Named {
    string name;

    func Named(string name) { this.name = name; }

    @logged
    func describe(string path): string {
        return this.name + path;
    }

    @logged
    func serve(): any {
        return http.listen("127.0.0.1:0", func(dict<string, any> req): any {
            return {"status": 200, "body": this.describe(req["path"] as string), "headers": {}};
        });
    }
}

@logged
func decoratedHandler(dict<string, any> req): any {
    return {"status": 200, "body": "decorated" + (req["path"] as string), "headers": {}};
}

let named = Named("named");
let servers = [
    http.listen("127.0.0.1:0", decoratedHandler),
    http.listen("127.0.0.1:0", func(dict<string, any> req): any {
        return {"status": 200, "body": named.describe(req["path"] as string), "headers": {}};
    }),
    Named("inner").serve()
];

async func fetchAll(int n): list<string> {
    list<string> seen = [];
    for (let int i = 0; i < n; i = i + 1) {
        for (s in servers) {
            let body = http.get("http://" + http.serverAddr(s) + "/p").text();
            if (!seen.contains(body)) {
                seen.push(body);
            }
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
`

func TestIsolatedHandlersWhileRegisteringVMRunsDecoratedMethod(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, isolatedHandlerRaceProgram)

	want := "bodies=decorated/p,named/p,inner/p ticked=true\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}
