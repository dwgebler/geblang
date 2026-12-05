package main

import (
	"path/filepath"
	"testing"
)

const finallyExitProgram = `module main;
import io;
import sys;
import finallydonor;

class R { func __exit(): void { io.println("exit hook"); } }
func direct(): void { try { sys.exit(71); } finally { io.println("finally"); } }
func ordered(): void { defer io.println("defer"); try { sys.exit(72); } finally { io.println("finally"); } }
func withHook(): void { with (r = R()) { sys.exit(73); } }
func cross(): void { try { finallydonor.guarded(74); } finally { io.println("main finally"); } }
func again(): void { try { sys.exit(75); } finally { sys.exit(76); } }

export func main(list<string> args): int {
    try {
        match (args[0]) {
            case "direct" => direct();
            case "ordered" => ordered();
            case "with" => withHook();
            case "cross" => cross();
            case "again" => again();
            default => io.println("unknown");
        }
    } catch (any e) {
        io.println("caught");
    }
    io.println("continued");
    return 0;
}
`

const finallyExitDonorModule = `module finallydonor;
import io;
import sys;
export func guarded(int code): void { try { sys.exit(code); } finally { io.println("donor finally"); } }
`

func TestFinallyRunsOnSysExit(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, finallyExitProgram, map[string]string{"finallydonor.gb": finallyExitDonorModule})
	mainFile := filepath.Join(dir, "main.gb")
	cases := []struct {
		name, out string
		code      int
	}{
		{"direct", "finally", 71},
		{"ordered", "finally\ndefer", 72},
		{"with", "exit hook", 73},
		{"cross", "donor finally\nmain finally", 74},
		{"again", "", 76},
	}
	for _, c := range cases {
		exitLanes(t, bin, dir, app, mainFile, []string{c.name}, c.code, c.out)
	}
}
