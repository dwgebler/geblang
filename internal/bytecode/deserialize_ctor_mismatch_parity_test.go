package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const ctorMismatchAttempt = `func attempt(string label, callable f): void {
    try {
        io.println("${label}: ${f()}");
    } catch (Error e) {
        io.println("${label}: ${typeof(e)} ${e.message}");
    }
}
`

func TestDeserializeConstructorMismatchNamesParameter(t *testing.T) {
	source := `import io;
import json;
` + ctorMismatchAttempt + `
@dataclass
class Task { string title; bool done; }
@dataclass
class Opt { string title; int n = 3; }
class Plain {
    string title;
    bool done;
    func Plain(string title, bool done) { this.title = title; this.done = done; }
}
class Gen<T> {
    T v;
    func Gen(T v) { this.v = v; }
}
func decode<T>(string body): T { return json.parseAs(body, T); }

attempt("parseAs", func(): any { return json.parseAs("{\"title\": \"a\", \"done\": \"no\"}", Task); });
attempt("defaulted", func(): any { return json.parseAs("{\"title\": \"a\", \"n\": \"x\"}", Opt); });
attempt("defaultFilled", func(): any { return json.parseAs("{\"title\": \"a\"}", Opt).n; });
attempt("plain", func(): any { return json.parseAs("{\"title\": \"a\", \"done\": 1}", Plain); });
attempt("bound", func(): any { return decode<Gen<int>>("{\"v\": \"x\"}"); });
attempt("direct", func(): any { any d = "no"; return Task("a", d); });
attempt("classValue", func(): any { any d = "no"; let c = Task; return c("a", d); });
attempt("directDefaulted", func(): any { any n = "x"; return Opt("a", n); });
`
	ev, vm := parityOutputs(t, source)
	want := `parseAs: TypeError Task expects bool for parameter 'done', got string
defaulted: TypeError Opt expects int for parameter 'n', got string
defaultFilled: 3
plain: TypeError Plain expects bool for parameter 'done', got int
bound: TypeError Gen expects int for parameter 'v', got string
direct: TypeError Task expects bool for parameter 'done', got string
classValue: TypeError Task expects bool for parameter 'done', got string
directDefaulted: TypeError Opt expects int for parameter 'n', got string
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestDeserializeConstructorMismatchCrossModule(t *testing.T) {
	dir := t.TempDir()
	module := `module ctormismatchmodels;
@dataclass
export class Ticket { string title; bool done; int level = 1; }
`
	if err := os.WriteFile(filepath.Join(dir, "ctormismatchmodels.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import json;
from ctormismatchmodels import Ticket;
` + ctorMismatchAttempt + `
attempt("parseAs", func(): any { return json.parseAs("{\"title\": \"a\", \"done\": \"no\"}", Ticket); });
attempt("defaulted", func(): any { return json.parseAs("{\"title\": \"a\", \"done\": true, \"level\": \"x\"}", Ticket); });
attempt("ok", func(): any { return json.parseAs("{\"title\": \"a\", \"done\": true}", Ticket).level; });
attempt("direct", func(): any { any d = "no"; return Ticket("a", d); });
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := `parseAs: TypeError Ticket expects bool for parameter 'done', got string
defaulted: TypeError Ticket expects int for parameter 'level', got string
ok: 1
direct: TypeError Ticket expects bool for parameter 'done', got string
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
