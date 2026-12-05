package main

import (
	"path/filepath"
	"testing"
)

const destructorExitProgram = `module main;
import io;
import sys;
import dtordonor;

class Local { func ~Local() { io.println("local"); sys.exit(81); } }
let keep = [];

export func main(list<string> args): int {
    if (args[0] == "mainFails") {
        keep.push(Local());
        return 4;
    }
    match (args[0]) {
        case "local" => keep.push(Local());
        case "cross" => keep.push(dtordonor.Closer());
        default => io.println("unknown");
    }
    io.println("end");
    return 0;
}
`

const destructorExitDonorModule = `module dtordonor;
import io;
import sys;
export class Closer { func ~Closer() { io.println("closer"); sys.exit(82); } }
`

func TestDestructorExitAtProgramEnd(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, destructorExitProgram, map[string]string{"dtordonor.gb": destructorExitDonorModule})
	mainFile := filepath.Join(dir, "main.gb")
	cases := []struct {
		name, out string
		code      int
	}{
		{"local", "end\nlocal", 81},
		{"cross", "end\ncloser", 82},
		{"mainFails", "local", 4},
	}
	for _, c := range cases {
		exitLanes(t, bin, dir, app, mainFile, []string{c.name}, c.code, c.out)
	}
}
