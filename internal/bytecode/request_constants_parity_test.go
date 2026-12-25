package bytecode_test

import (
	"path/filepath"
	"testing"
)

func TestParityConstantsStayFrozenInsideARequest(t *testing.T) {
	dir, err := filepath.Abs("../../tests/crossmodule")
	if err != nil {
		t.Fatal(err)
	}
	const source = `import http;
import io;
import request_constants_donor as lib;

const list<int> OWN = [1];

func attempt(callable change): string {
    try { change(); return "changed"; } catch (Error error) { return error.message; }
}

func answer(dict<string, any> request): dict<string, any> {
    return {"status": 200, "body": attempt(() => OWN.push(2)) + "; " + attempt(() => lib.SIZES.push(2)) + "; " + attempt(() => lib.CODES.add(1))};
}

let server = http.listen("127.0.0.1:0", answer);
io.println(http.get("http://" + http.serverAddr(server)).text());
http.close(server);
io.println(attempt(() => OWN.push(2)) + "; " + attempt(() => lib.SIZES.push(2)) + "; " + attempt(() => lib.CODES.add(1)));
`
	const line = "cannot modify frozen list; cannot modify frozen list; cannot modify frozen set\n"

	ev, vm := parityOutputsModulesDir(t, dir, source)

	if ev != line+line {
		t.Fatalf("evaluator:\n%s", ev)
	}
	if vm != line+line {
		t.Fatalf("vm:\n%s", vm)
	}
}
