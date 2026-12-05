package main

import (
	"path/filepath"
	"testing"
)

const deferErrorsProgram = `module main;
import io;
import sys;
import derrdonor;

func boom(string m): void { throw ValueError(m); }
func fatalBoom(): void { throw FatalError("fatal defer"); }

func exiting(): void {
    defer io.println("exiting last");
    defer boom("exiting defer");
    sys.exit(5);
}

func deferredExit(): void {
    defer sys.exit(4);
    defer boom("before deferred exit");
}

func fatalDefer(): void {
    defer io.println("never printed");
    defer fatalBoom();
}

func failing(): void {
    defer io.println("failing other");
    defer boom("failing defer");
    throw TypeError("original");
}

func first(): void {
    defer io.println("first other");
    defer boom("second error");
    defer boom("first error");
}

export func main(list<string> args): int {
    defer io.println("main defer");
    let modes = {"exit": exiting, "deferred-exit": deferredExit, "fatal": fatalDefer, "inflight": failing, "first": first, "donor": derrdonor.exiting, "fatal-closure": fatalClosure};
    modes[args[0]]();
    return 0;
}

func fatalClosure(): void {
    defer io.println("never printed");
    defer (func(): void { throw FatalError("fatal closure"); })();
}
`

const deferErrorsDonorModule = `module derrdonor;
import io;
import sys;
export func exiting(): void {
    defer io.println("donor last");
    defer (func(): void { throw ValueError("donor defer"); })();
    sys.exit(6);
}
`

func TestDeferErrorsAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, deferErrorsProgram, map[string]string{"derrdonor.gb": deferErrorsDonorModule})
	mainFile := filepath.Join(dir, "main.gb")
	cases := []struct {
		mode, out string
		code      int
	}{
		{"exit", "exiting last\nmain defer", 5},
		{"deferred-exit", "main defer", 4},
		{"fatal-closure", "uncaught FatalError: fatal closure\n  at <closure> (line 46)\n  at fatalClosure (line 46)\n  at main (line 40)\n  at <top level> (line 37)", 1},
		{"fatal", "uncaught FatalError: fatal defer\n  at fatalBoom (line 7)\n  at fatalDefer (line 22)\n  at main (line 40)\n  at <top level> (line 37)", 1},
		{"inflight", "failing other\nmain defer\nuncaught TypeError: original\n  at failing (line 28)\n  at main (line 40)\n  at <top level> (line 37)", 1},
		{"first", "first other\nmain defer\nuncaught ValueError: first error\n  at boom (line 6)\n  at first (line 34)\n  at main (line 40)\n  at <top level> (line 37)", 1},
		{"donor", "donor last\nmain defer", 6},
	}
	for _, tc := range cases {
		exitLanes(t, bin, dir, app, mainFile, []string{tc.mode}, tc.code, tc.out)
	}
}
