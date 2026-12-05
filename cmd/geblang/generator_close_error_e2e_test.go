package main

import (
	"path/filepath"
	"testing"
)

const generatorCloseErrorProgram = `module main;
import io;
import sys;
import gcdonor;

func steps(string mode): generator<int> {
    try {
        yield 1;
        yield 2;
    } finally {
        io.println("finally");
        if (mode == "exit") {
            sys.exit(44);
        }
        throw ValueError("cleanup");
    }
}

export func main(list<string> args): int {
    string m = args[0];
    if (m == "closeExit") {
        let g = steps("exit");
        g.next();
        g.close();
    } else if (m == "breakExit") {
        for (x in steps("exit")) {
            break;
        }
    } else if (m == "crossExit") {
        for (x in gcdonor.items()) {
            break;
        }
    } else {
        for (x in steps("throw")) {
            break;
        }
    }
    io.println("after");
    return 0;
}
`

const generatorCloseErrorDonorModule = `module gcdonor;
import sys;
export func items(): generator<int> {
    defer sys.exit(45);
    yield 1;
    yield 2;
}
`

func TestGeneratorCloseErrorAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, generatorCloseErrorProgram, map[string]string{"gcdonor.gb": generatorCloseErrorDonorModule})
	mainFile := filepath.Join(dir, "main.gb")
	cases := []struct {
		name, out string
		code      int
	}{
		{"closeExit", "finally", 44},
		{"breakExit", "finally", 44},
		{"crossExit", "", 45},
		{"breakThrow", "finally\nuncaught ValueError: cleanup\n  at steps (line 15)\n  at main (line 35)\n  at <top level> (line 19)", 1},
	}
	for _, c := range cases {
		exitLanes(t, bin, dir, app, mainFile, []string{c.name}, c.code, c.out)
	}
}
