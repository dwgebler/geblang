package main

import (
	"path/filepath"
	"testing"
)

// No classes or generators here: they move deferred closures off the inline call path.
const deferredClosureTraceProgram = `module main;
import io;
import errors;
import dctlib;

func viaClosure(): void {
    defer (func(): void { throw ValueError("closure"); })();
}

func viaCapture(string m): void {
    defer (func(): void { throw ValueError(m); })();
}

func viaBound(): void {
    let b = dctlib.Box().boom;
    defer b();
}

func fatalClosure(): void {
    defer io.println("skipped");
    defer (func(): void { throw FatalError("fatal closure"); })();
}

func outer(string mode): void {
    if (mode == "closure") {
        viaClosure();
    } else if (mode == "capture") {
        viaCapture("captured");
    } else if (mode == "bound") {
        viaBound();
    } else if (mode == "method") {
        dctlib.Holder().run();
    } else if (mode == "generator") {
        dctlib.drain();
    } else if (mode == "imported") {
        dctlib.deferClosure();
    } else if (mode == "fatal") {
        fatalClosure();
    } else {
        try {
            viaClosure();
        } catch (ValueError e) {
            io.println(errors.frames(e).map(func(dict<string, any> f): string { return "${f["function"]}@${f["line"]}"; }).join(" "));
        }
    }
}

export func main(list<string> args): int {
    outer(args[0]);
    return 0;
}
`

const deferredClosureTraceLib = `module dctlib;
export class Box {
    func boom(): void { throw ValueError("box"); }
}
export class Holder {
    func run(): void {
        defer (func(): void { throw ValueError("method"); })();
    }
}

func rows(): generator<int> {
    defer (func(): void { throw ValueError("generator"); })();
    yield 1;
}

export func drain(): void {
    for (v in rows()) {
    }
}

export func deferClosure(): void {
    defer (func(): void { throw ValueError("lib closure"); })();
}
`

func TestDeferredClosureTraceAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, deferredClosureTraceProgram, map[string]string{"dctlib.gb": deferredClosureTraceLib})
	mainFile := filepath.Join(dir, "main.gb")
	cases := []struct {
		mode, out string
		code      int
	}{
		{"caught", "<closure>@7 viaClosure@7 outer@41 main@49 <top level>@48", 0},
		{"closure", "uncaught ValueError: closure\n  at <closure> (line 7)\n  at viaClosure (line 7)\n  at outer (line 26)\n  at main (line 49)\n  at <top level> (line 48)", 1},
		{"capture", "uncaught ValueError: captured\n  at <closure> (line 11)\n  at viaCapture (line 11)\n  at outer (line 28)\n  at main (line 49)\n  at <top level> (line 48)", 1},
		{"bound", "uncaught ValueError: box\n  at Box.boom (dctlib.gb:3)\n  at viaBound (line 16)\n  at outer (line 30)\n  at main (line 49)\n  at <top level> (line 48)", 1},
		{"method", "uncaught ValueError: method\n  at <closure> (dctlib.gb:7)\n  at Holder.run (dctlib.gb:7)\n  at outer (line 32)\n  at main (line 49)\n  at <top level> (line 48)", 1},
		{"generator", "uncaught ValueError: generator\n  at <closure> (dctlib.gb:12)\n  at rows (dctlib.gb:12)\n  at drain (dctlib.gb:17)\n  at outer (line 34)\n  at main (line 49)\n  at <top level> (line 48)", 1},
		{"imported", "uncaught ValueError: lib closure\n  at <closure> (dctlib.gb:22)\n  at deferClosure (dctlib.gb:22)\n  at outer (line 36)\n  at main (line 49)\n  at <top level> (line 48)", 1},
		{"fatal", "uncaught FatalError: fatal closure\n  at <closure> (line 21)\n  at fatalClosure (line 21)\n  at outer (line 38)\n  at main (line 49)\n  at <top level> (line 48)", 1},
	}
	for _, tc := range cases {
		exitLanes(t, bin, dir, app, mainFile, []string{tc.mode}, tc.code, tc.out)
	}
}
