package main

import (
	"path/filepath"
	"testing"
)

const topLevelFrameSourceImportFail = `module main;
import topbad;

export func main(list<string> args): int {
    return 0;
}
`

const topLevelFrameSourceProgram = `module main;
import io;
import errors;
import topcaught;

export func main(list<string> args): int {
    io.println(topcaught.seen);
    try { throw ValueError("e"); } catch (Error e) {
        let last = errors.frames(e)[-1];
        io.println("${last["function"]}|${last["module"]}|${last["line"]}");
        io.println(e.stackTrace().toString());
    }
    return 0;
}
`

const topLevelFrameSourceBad = `module topbad;

export let value = 1;
init {
    throw ValueError("init");
}
`

const topLevelFrameSourceCaught = `module topcaught;
import errors;

export string seen = "";
func boom(): int {
    throw ValueError("x");
}
init {
    try {
        boom();
    } catch (Error e) {
        let last = errors.frames(e)[-1];
        seen = "${last["function"]}|${last["module"]}|${last["line"]}\n" + e.stackTrace().toString();
    }
}
`

func TestTopLevelFrameSourceAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	modules := map[string]string{"topbad.gb": topLevelFrameSourceBad, "topcaught.gb": topLevelFrameSourceCaught}
	failDir, failApp := buildExitApp(t, bin, topLevelFrameSourceImportFail, modules)
	dir, app := buildExitApp(t, bin, topLevelFrameSourceProgram, modules)

	exitLanes(t, bin, failDir, failApp, filepath.Join(failDir, "main.gb"), nil, 1, "uncaught ValueError: init\n  at <module topbad> (topbad.gb:5)\n  at <top level> (line 2)")
	exitLanes(t, bin, dir, app, filepath.Join(dir, "main.gb"), nil, 0, "<top level>|topcaught|10\n  at boom (topcaught.gb:6)\n  at <top level> (topcaught.gb:10)\n<top level>|main|6\n  at main (line 8)\n  at <top level> (line 6)")
}
