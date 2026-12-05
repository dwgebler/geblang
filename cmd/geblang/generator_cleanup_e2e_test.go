package main

import (
	"path/filepath"
	"testing"
)

const generatorCleanupProgram = `module main;
import io;
import sys;
import gendonor;

func steps(): generator<int> {
    defer io.println("defer");
    try {
        yield 1;
        sys.exit(72);
        yield 2;
    } finally {
        io.println("finally");
    }
}

export func main(list<string> args): int {
    if (args[0] == "breakLocal") {
        for (x in steps()) { io.println("x ${x}"); break; }
    } else if (args[0] == "breakImported") {
        for (x in gendonor.items()) { io.println("x ${x}"); break; }
    } else if (args[0] == "exitConsumer") {
        for (x in gendonor.items()) { io.println("x ${x}"); sys.exit(71); }
    } else {
        for (x in steps()) { io.println("x ${x}"); }
    }
    io.println("end");
    return 0;
}
`

const generatorCleanupDonorModule = `module gendonor;
import io;
export func items(): generator<int> {
    defer io.println("donor defer");
    yield 1;
    yield 2;
}
`

func TestGeneratorCleanupAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, generatorCleanupProgram, map[string]string{"gendonor.gb": generatorCleanupDonorModule})
	mainFile := filepath.Join(dir, "main.gb")
	cases := []struct {
		name, out string
		code      int
	}{
		{"breakLocal", "x 1\nfinally\ndefer\nend", 0},
		{"breakImported", "x 1\ndonor defer\nend", 0},
		{"exitConsumer", "x 1\ndonor defer", 71},
		{"exitBody", "x 1\nfinally\ndefer", 72},
	}
	for _, c := range cases {
		exitLanes(t, bin, dir, app, mainFile, []string{c.name}, c.code, c.out)
	}
}
