package bytecode_test

import (
	"io"
	"path/filepath"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/runtime"
)

func requestExportsProgram(options string) string {
	return `import io;
import http;
import request_exports_donor as lib;
from request_exports_donor import items, box, tick, grow, wrapped, TOCK, dig;

func change(dict<string, any> request): dict<string, any> {
    lib.items.push(2);
    lib.table["in"].push(2);
    lib.box.bump();
    lib.Box.note();
    let calls = [lib.TOCK(), TOCK(), lib.tick(), tick(step: 2), lib.grow(), grow(step: 2), lib.live(), lib.add(3), lib.add("ab"), lib.dig(4), dig("abc")];
    return {"status": 200, "body": "${calls} ${lib.wrapped()} ${wrapped()} ${items} ${box.n} ${lib.state()}"};
}

let server = http.listen("127.0.0.1:0", change, ` + options + `);
let url = "http://" + http.serverAddr(server);
io.println(http.get(url).text());
io.println(http.get(url).text());
http.close(server);
io.println("${lib.state()} ${TOCK()} ${tick()} ${wrapped()}");
`
}

func TestParityRequestsKeepChangesToModuleExports(t *testing.T) {
	dir, err := filepath.Abs("../../tests/crossmodule")
	if err != nil {
		t.Fatal(err)
	}
	const changed = `[1, 2, 1, 3, 2, 4, 1, 4, 6, 4, 7] 7/1/1 8/2/2 [1, 2, 3] 4 [1, 2, 3] {"in": [1, 2, "ab"]} 1 4[1, 2, 4] 8 0[] 1[1] 7[1, 4]` + "\n"
	const want = changed + changed + `[1] {"in": [1]} 1 0[] 0 0[] 0[] 0[1] 1 1 1/1/1` + "\n"

	ev, vm := parityOutputsModulesDir(t, dir, requestExportsProgram("{}"))

	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParitySharedRequestsShareModuleExports(t *testing.T) {
	dir, err := filepath.Abs("../../tests/crossmodule")
	if err != nil {
		t.Fatal(err)
	}
	const want = `[1, 2, 1, 3, 2, 4, 1, 4, 6, 4, 7] 7/1/1 8/2/2 [1, 2, 3] 4 [1, 2, 3] {"in": [1, 2, "ab"]} 1 4[1, 2, 4] 8 0[] 1[1] 7[1, 4]
[3, 4, 4, 6, 6, 8, 9, 12, 14, 11, 14] 15/3/3 16/4/4 [1, 2, 3, 2, 3] 8 [1, 2, 3, 2, 3] {"in": [1, 2, "ab", 2, "ab"]} 1 8[1, 2, 4, 5, 6, 8] 16 0[] 2[1, 2] 14[1, 4, 4]
[1, 2, 3, 2, 3] {"in": [1, 2, "ab", 2, "ab"]} 1 8[1, 2, 4, 5, 6, 8] 16 0[] 2[1, 2] 14[1, 4, 4] 5 7 17/5/5
`

	ev, vm := parityOutputsModulesDir(t, dir, requestExportsProgram(`{"shareHandler": true}`))

	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}

func TestRequestsShareModulesWithOverloadedExports(t *testing.T) {
	loader := newHarnessLoader(io.Discard, evaluator.New(io.Discard))

	module, err := loader.LoadModule("web.router", "router")
	if err != nil {
		t.Fatal(err)
	}

	handle, _ := module.ExportedValue("handle")
	if _, overloaded := handle.(runtime.OverloadedFunction); !overloaded {
		t.Fatalf("web.router.handle is %T, no longer an overload set", handle)
	}
	if !runtime.CopiesAsIs(module) {
		t.Fatal("each request copies web.router, which exports only functions")
	}
}
