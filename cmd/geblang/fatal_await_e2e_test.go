package main

import (
	"path/filepath"
	"testing"
)

const fatalAwaitProgram = `module main;
import fadonor;

async func fatal(): int {
    throw FatalError("boom");
}

export func main(list<string> args): int {
    if (args[0] == "cross") {
        await fadonor.fatal();
    }
    await fatal();
    return 0;
}
`

const fatalAwaitDonorModule = `module fadonor;
export async func fatal(): int { throw FatalError("donor"); }
`

func TestFatalErrorAcrossAwaitAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, fatalAwaitProgram, map[string]string{"fadonor.gb": fatalAwaitDonorModule})
	mainFile := filepath.Join(dir, "main.gb")
	exitLanes(t, bin, dir, app, mainFile, []string{"local"}, 1, "uncaught FatalError: boom\n  at fatal (line 5)\n  at main (line 12)\n  at <top level> (line 8)")
	exitLanes(t, bin, dir, app, mainFile, []string{"cross"}, 1, "uncaught FatalError: donor\n  at fatal (fadonor.gb:2)\n  at main (line 10)\n  at <top level> (line 8)")
}
