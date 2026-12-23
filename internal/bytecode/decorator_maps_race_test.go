package bytecode_test

import (
	"fmt"
	"strings"
	"testing"
)

const decoratorMapsRaceHead = `import async;
import http;
import io;

func logged(callable next): callable {
    return func(any ...args): any { return next(...args); };
}

class Named {
    string name;

    func Named(string name) { this.name = name; }

    @logged
    func describe(string path): string {
        return this.name + path;
    }
}

@logged
func greet(string path): string {
    return "greet" + path;
}

let named = Named("named");
let shared = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
    return {"status": 200, "body": named.describe(req["path"] as string), "headers": {}};
}, {"shareHandler": true});
let isolated = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
    return {"status": 200, "body": greet(req["path"] as string) + named.describe(""), "headers": {}};
});

async func fetchAll(int n): list<string> {
    list<string> seen = [];
    for (let int i = 0; i < n; i = i + 1) {
        for (s in [shared, isolated]) {
            let body = http.get("http://" + http.serverAddr(s) + "/p").text();
            if (!seen.contains(body)) {
                seen.push(body);
            }
        }
    }
    return seen;
}

let task = fetchAll(40);
`

const decoratorMapsRaceTail = `
io.println("bodies=${(await task).join(",")} late=${Late149().get() + late149()}");
http.close(shared);
http.close(isolated);
`

// Declarations after the servers start are decorated while requests already share the module's call maps.
func decoratorMapsRaceProgram() string {
	var b strings.Builder
	b.WriteString(decoratorMapsRaceHead)
	for i := 0; i < 150; i++ {
		fmt.Fprintf(&b, "\nclass Late%d {\n    int v = %d;\n\n    @logged\n    func get(): int {\n        return this.v;\n    }\n}\n\n@logged\nfunc late%d(): int {\n    return %d;\n}\n", i, i, i, i)
	}
	b.WriteString(decoratorMapsRaceTail)
	return b.String()
}

func TestDecoratorsAppliedWhileRequestsShareCallMaps(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, decoratorMapsRaceProgram())

	want := "bodies=named/p,greet/pnamed late=298\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}
