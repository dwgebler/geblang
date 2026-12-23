package main

import (
	"path/filepath"
	"testing"
)

const callbackClosureFramesProgram = `module main;
import collections;
import cbdonor;

func viaMap(int n): int {
    if (n == 0) { throw ValueError("bottom"); }
    return [n].map(func(int x): int { return viaMap(x - 1); })[0];
}

export func main(list<string> args): int {
    if (args[0] == "local") { viaMap(1); }
    if (args[0] == "lazy") { cbdonor.lazyEach([1], func(int v): int { throw ValueError("cb"); }); }
    return 0;
}
`

const callbackClosureFramesDonorModule = `module cbdonor;
import collections;
export func lazyEach(list<int> xs, callable f): void {
    for (x in collections.lazyMap(xs, f)) {}
}
`

func TestCallbackClosureFramesAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, callbackClosureFramesProgram, map[string]string{"cbdonor.gb": callbackClosureFramesDonorModule})
	main := filepath.Join(dir, "main.gb")
	exitLanes(t, bin, dir, app, main, []string{"local"}, 1, "uncaught ValueError: bottom\n  at viaMap (line 6)\n  at <closure> (line 7)\n  at viaMap (line 7)\n  at main (line 11)\n  at <top level> (line 10)")
	exitLanes(t, bin, dir, app, main, []string{"lazy"}, 1, "uncaught ValueError: cb\n  at <closure> (line 12)\n  at lazyEach (cbdonor.gb:4)\n  at main (line 12)\n  at <top level> (line 10)")
}
