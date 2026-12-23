package main

import (
	"path/filepath"
	"testing"
)

const uncaughtFaultProgram = `module main;
import io;
import faultdonor;

func steps(): generator<int> {
    defer io.println("gen defer");
    try {
        yield 1;
        yield 2;
    } finally {
        io.println("gen finally");
    }
}

export func main(list<string> args): int {
    defer io.println("main defer");
    for (x in steps()) {
        if (args[0] == "cross") {
            faultdonor.fault();
        }
        int zero = 0;
        io.println(x // zero);
    }
    return 0;
}
`

const uncaughtFaultDonorModule = `module faultdonor;
import io;
export func fault(): int {
    defer io.println("donor defer");
    list<int> empty = [];
    return empty[2];
}
`

func TestUncaughtFaultCleanupAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, uncaughtFaultProgram, map[string]string{"faultdonor.gb": uncaughtFaultDonorModule})
	mainFile := filepath.Join(dir, "main.gb")
	cases := []struct{ name, out string }{
		{"local", "gen finally\ngen defer\nmain defer\nuncaught RuntimeError: integer division by zero\n  at main (line 22)\n  at <top level> (line 15)"},
		{"cross", "donor defer\ngen finally\ngen defer\nmain defer\nuncaught ValueError: list index out of range\n  at fault (faultdonor.gb:6)\n  at main (line 19)\n  at <top level> (line 15)"},
	}
	for _, c := range cases {
		exitLanes(t, bin, dir, app, mainFile, []string{c.name}, 1, c.out)
	}
}
