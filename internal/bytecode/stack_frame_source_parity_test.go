package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const frameSourceLib = `module fx.lib;

export func fail(): int {
    throw ValueError("fail");
}

export class Base {
    int x;
    func Base(int x) {
        if (x < 0) {
            throw ValueError("ctor");
        }
        this.x = x;
    }
    func m(): int {
        throw ValueError("method");
    }
    static func s(): int {
        throw ValueError("static");
    }
}

export func mapWith(list<int> xs, func f): list<any> {
    return xs.map(f);
}

export func failing(): func {
    return func(int v): int {
        throw ValueError("closure");
    };
}

export func gen(): generator<int> {
    yield 1;
    throw ValueError("gen");
}

export async func task(): int {
    throw ValueError("task");
}

export func logged(any next): any {
    return func(int x): int {
        return next(x);
    };
}

@logged
export func decorated(int x): int {
    throw ValueError("decorated");
}

export func sortWith(list<int> xs): list<int> {
    return xs.sorted(func(int a, int b): int {
        throw ValueError("cmp");
    });
}
`

const frameSourceBad = `module fx.bad;

export let value = 1;
init {
    throw ValueError("top");
}
`

const frameSourceDefaults = `module fx.fd;

func boom(): int {
    throw ValueError("default");
}

export class Holder {
    int y = boom();
}

export interface Greeter {
    func name(): string;
    func greet(): string {
        throw ValueError("iface default");
    }
}

export class Loud {
    func __string(): string {
        throw ValueError("dunder");
    }
}
`

const frameSourceTop = `module fx.topc;
import errors;
import fx.lib as lib;

export let seen = [];
func record(Error e): void {
    let parts = [];
    for (f in errors.frames(e)) {
        parts.push("${f["function"]}|${f["module"]}|${f["file"]}|${f["line"]}");
    }
    seen.push(parts.join(" > "));
    seen.push(e.stackTrace().toString());
}
init {
    try { throw ValueError("own"); } catch (Error e) { record(e); }
    try { lib.fail(); } catch (Error e) { record(e); }
    try { lib.mapWith([1], func(int v): int { throw ValueError("cb"); }); } catch (Error e) { record(e); }
}
`

const frameSourceMid = `module fx.mid;
import fx.bad;
`

const frameSourceMain = `module app;
import errors;
import io;
import fx.lib as lib;
from fx.lib import logged;

class Sub extends lib.Base {
    func Sub(int x) {
        parent(x);
    }
}

func show(string label, Error e): void {
    let parts = [];
    for (f in errors.frames(e)) {
        parts.push("${f["function"]}|${f["module"]}|${f["file"]}|${f["line"]}");
    }
    io.println(label + ": " + parts.join(" > "));
}

@logged
func entryDecorated(int x): int {
    return lib.fail();
}

func entryThrow(int v): int {
    throw ValueError("entry");
}

try { lib.fail(); } catch (Error e) { show("func", e); }
try { lib.Base(-1); } catch (Error e) { show("ctor", e); }
try { Sub(-1); } catch (Error e) { show("subctor", e); }
try { Sub(1).m(); } catch (Error e) { show("inherited", e); }
try { lib.Base.s(); } catch (Error e) { show("static", e); }
try { lib.mapWith([1], entryThrow); } catch (Error e) { show("libmap", e); }
try { [1].map(lib.failing()); } catch (Error e) { show("entrymap", e); }
try { for (v in lib.gen()) {} } catch (Error e) { show("generator", e); }
try { await lib.task(); } catch (Error e) { show("async", e); }
try { lib.decorated(1); } catch (Error e) { show("libdecorated", e); }
try { entryDecorated(1); } catch (Error e) { show("entrydecorated", e); }
try { lib.sortWith([2, 1]); } catch (Error e) { show("comparator", e); }
try {
    entryThrow(1);
} catch (Error e) {
    show("entry", e);
    io.println(e.stackTrace().first().module() + "|" + "${e.stackTrace().first().file()}");
}
try {
    Sub(1).m();
} catch (Error e) {
    io.println(e.stackTrace().first().module() + "|" + e.stackTrace().first().file());
    io.println(e.stackTrace().first().toString());
    io.println(e.stackTrace().toString());
}
try { import fx.bad; } catch (Error e) { show("moduletop", e); io.println(e.stackTrace().toString()); }
import fx.fd as fd;
class Impl implements fd.Greeter {
    func name(): string { return "x"; }
}
try { fd.Holder(); } catch (Error e) { show("fielddefault", e); }
try { Impl().greet(); } catch (Error e) { show("ifacedefault", e); }
try { io.println("${fd.Loud()}"); } catch (Error e) { show("dunder", e); }
import fx.topc as topc;
for (line in topc.seen) { io.println(line); }
try { import fx.mid; } catch (Error e) { show("nested", e); }
`

const frameSourceWant = `func: fail|fx.lib|DIR/fx/lib.gb|4 > <top level>|app|null|30
ctor: Base.Base|fx.lib|DIR/fx/lib.gb|11 > <top level>|app|null|31
subctor: Base.Base|fx.lib|DIR/fx/lib.gb|11 > Sub.Sub|app|null|9 > <top level>|app|null|32
inherited: Base.m|fx.lib|DIR/fx/lib.gb|16 > <top level>|app|null|33
static: Base.s|fx.lib|DIR/fx/lib.gb|19 > <top level>|app|null|34
libmap: entryThrow|app|null|27 > mapWith|fx.lib|DIR/fx/lib.gb|24 > <top level>|app|null|35
entrymap: <closure>|fx.lib|DIR/fx/lib.gb|29 > <top level>|app|null|36
generator: gen|fx.lib|DIR/fx/lib.gb|35 > <top level>|app|null|37
async: task|fx.lib|DIR/fx/lib.gb|39 > <top level>|app|null|38
libdecorated: decorated|fx.lib|DIR/fx/lib.gb|50 > decorated|fx.lib|DIR/fx/lib.gb|44 > <top level>|app|null|39
entrydecorated: fail|fx.lib|DIR/fx/lib.gb|4 > entryDecorated|app|null|23 > entryDecorated|fx.lib|DIR/fx/lib.gb|44 > <top level>|app|null|40
comparator: <closure>|fx.lib|DIR/fx/lib.gb|55 > sortWith|fx.lib|DIR/fx/lib.gb|54 > <top level>|app|null|41
entry: entryThrow|app|null|27 > <top level>|app|null|43
app|null
fx.lib|DIR/fx/lib.gb
at Base.m (lib.gb:16)
  at Base.m (lib.gb:16)
  at <top level> (line 49)
moduletop: <module fx.bad>|fx.bad|DIR/fx/bad.gb|5 > <top level>|app|null|55
  at <module fx.bad> (bad.gb:5)
  at <top level> (line 55)
fielddefault: boom|fx.fd|DIR/fx/fd.gb|4 > Holder|fx.fd|DIR/fx/fd.gb|8 > <top level>|app|null|60
ifacedefault: Impl.greet|fx.fd|DIR/fx/fd.gb|14 > <top level>|app|null|61
dunder: Loud.__string|fx.fd|DIR/fx/fd.gb|20 > <top level>|app|null|62
<top level>|fx.topc|DIR/fx/topc.gb|15
  at <top level> (topc.gb:15)
fail|fx.lib|DIR/fx/lib.gb|4 > <top level>|fx.topc|DIR/fx/topc.gb|16
  at fail (lib.gb:4)
  at <top level> (topc.gb:16)
<closure>|fx.topc|DIR/fx/topc.gb|17 > mapWith|fx.lib|DIR/fx/lib.gb|24 > <top level>|fx.topc|DIR/fx/topc.gb|17
  at <closure> (topc.gb:17)
  at mapWith (lib.gb:24)
  at <top level> (topc.gb:17)
nested: <module fx.bad>|fx.bad|DIR/fx/bad.gb|5 > <module fx.mid>|fx.mid|DIR/fx/mid.gb|2 > <top level>|app|null|65
`

func TestStackFramesCarryModuleAndFileOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "fx"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{"fx/lib.gb": frameSourceLib, "fx/bad.gb": frameSourceBad, "fx/fd.gb": frameSourceDefaults, "fx/topc.gb": frameSourceTop, "fx/mid.gb": frameSourceMid} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	evOut, vmOut := parityOutputsModulesDir(t, dir, frameSourceMain)

	if evOut != vmOut {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", evOut, vmOut)
	}
	if got := strings.ReplaceAll(vmOut, dir, "DIR"); got != frameSourceWant {
		t.Fatalf("frames:\n%s\nwant:\n%s", got, frameSourceWant)
	}
}
