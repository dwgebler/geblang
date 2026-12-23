package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const webCallbackModule = `module webcb;

import web;

let int hits = 0;

func countBefore(dict<string, any> req): any {
    hits = hits + 1;
    return null;
}

export class Counter {
    func before(dict<string, any> req): any {
        hits = hits + 10;
        return null;
    }
}

export class LoudCounter extends Counter {
    func after(dict<string, any> req, dict<string, any> resp): any {
        hits = hits + 100;
        if (req["path"] == "/boom") {
            throw ValueError("after boom");
        }
        return resp;
    }
}

export func makeApp(string kind): any {
    let app = web.new();
    web.get(app, "/x", func(dict<string, any> req): any {
        hits = hits + 1000;
        return {"status": 200, "body": "${hits}", "headers": {}};
    });
    web.get(app, "/boom", func(dict<string, any> req): any {
        return {"status": 200, "body": "unreached", "headers": {}};
    });
    if (kind == "closure") {
        web.before(app, func(dict<string, any> req): any {
            hits = hits + 1;
            return null;
        });
        web.after(app, func(dict<string, any> req, dict<string, any> resp): any {
            hits = hits + 100;
            if (req["path"] == "/boom") {
                throw ValueError("after boom");
            }
            return resp;
        });
    } else if (kind == "func") {
        web.before(app, countBefore);
    } else {
        let c = LoudCounter();
        web.before(app, c.before);
        web.after(app, c.after);
    }
    return app;
}

export func hitCount(): int {
    return hits;
}

export func reset(): void {
    hits = 0;
}
`

const webCallbackProgram = `import http;
import io;
import web;
import webcb;

let int localHits = 0;

func run(string label, any app): void {
    webcb.reset();
    let isolated = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
        return web.handle(app, req);
    });
    let base = "http://" + http.serverAddr(isolated);
    list<string> bodies = [];
    for (let int i = 0; i < 2; i = i + 1) {
        bodies.push(http.get(base + "/x").text());
    }
    http.close(isolated);
    let afterIsolated = webcb.hitCount();
    let shared = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
        return web.handle(app, req);
    }, {"shareHandler": true});
    let sbase = "http://" + http.serverAddr(shared);
    for (let int i = 0; i < 2; i = i + 1) {
        bodies.push(http.get(sbase + "/x").text());
    }
    let boom = http.get(sbase + "/boom");
    http.close(shared);
    let afterShared = webcb.hitCount();
    bodies.push(web.handle(app, {"method": "GET", "path": "/x", "headers": {}, "query": {}})["body"] as string);
    string thrown = "none";
    try {
        web.handle(app, {"method": "GET", "path": "/boom", "headers": {}, "query": {}});
    } catch (Error e) {
        thrown = e.message;
    }
    io.println("${label}: ${bodies.join(",")} isolated=${afterIsolated} shared=${afterShared} direct=${webcb.hitCount()} boom=${boom.status} thrown=${thrown}");
}

run("closure", webcb.makeApp("closure"));
run("func", webcb.makeApp("func"));
run("method", webcb.makeApp("method"));

let local = web.new();
web.get(local, "/x", func(dict<string, any> req): any {
    localHits = localHits + 1;
    return {"status": 200, "body": "${localHits}", "headers": {}};
});
web.before(local, func(dict<string, any> req): any {
    localHits = localHits + 10;
    return null;
});
let ls = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
    return web.handle(local, req);
});
let lb = "http://" + http.serverAddr(ls);
let first = http.get(lb + "/x").text();
let second = http.get(lb + "/x").text();
http.close(ls);
io.println("entry: ${first},${second} isolated=${localHits}");
let direct = web.handle(local, {"method": "GET", "path": "/x", "headers": {}, "query": {}})["body"] as string;
io.println("entry direct: ${direct} program=${localHits}");
`

func TestWebCallbacksUseTheCallersRequestGlobals(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "webcb.gb"), []byte(webCallbackModule), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, webCallbackProgram)

	want := "closure: 1001,1001,1001,2102,3304 isolated=0 shared=2303 direct=3505 boom=500 thrown=after boom\n" +
		"func: 1001,1001,1001,2002,3004 isolated=0 shared=2003 direct=3005 boom=200 thrown=none\n" +
		"method: 1010,1010,1010,2120,3340 isolated=0 shared=2330 direct=3550 boom=500 thrown=after boom\n" +
		"entry: 11,11 isolated=0\n" +
		"entry direct: 11 program=11\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}
