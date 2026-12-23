package main

import (
	"path/filepath"
	"testing"
)

const callDepthProgram = `module main;
import io;
import depthdonor;

func tailRec(int n): int { return tailRec(n + 1); }

export func main(list<string> args): int {
    defer io.println("main defer");
    try {
        if (args[0] == "tail") {
            tailRec(0);
        } else if (args[0] == "cross") {
            depthdonor.descend(0);
        } else {
            throw FatalError("plain");
        }
    } catch (any e) {
        io.println("caught");
    } finally {
        io.println("finally");
    }
    return 0;
}
`

const callDepthDonor = `module depthdonor;
import io;
export func descend(int n): int { defer io.println("donor defer"); return 1 + descend(n + 1); }
`

func TestCallDepthLimitIsFatalOnEveryLane(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, callDepthProgram, map[string]string{"depthdonor.gb": callDepthDonor})
	mainFile := filepath.Join(dir, "main.gb")
	depth := "uncaught FatalError: maximum call depth exceeded (10000)\n"
	cases := []struct{ name, out string }{
		{"tail", depth + "  at tailRec (line 5)\n  at tailRec (line 5) [x9998]\n  at main (line 11)\n  at <top level> (line 7)"},
		{"cross", depth + "  at descend (depthdonor.gb:3)\n  at descend (depthdonor.gb:3) [x9998]\n  at main (line 13)\n  at <top level> (line 7)"},
		{"plain", "uncaught FatalError: plain\n  at main (line 15)\n  at <top level> (line 7)"},
	}
	for _, c := range cases {
		exitLanes(t, bin, dir, app, mainFile, []string{c.name}, 1, c.out)
	}
}
