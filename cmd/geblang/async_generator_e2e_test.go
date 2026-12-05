package main

import (
	"path/filepath"
	"testing"
)

const asyncGeneratorProgram = `module main;
import io;
import agdonor;

async func local(): generator<int> {
    yield 1;
    yield 2;
}

export func main(list<string> args): int {
    io.println(typeof(local()));
    io.println([x for x in local()]);
    io.println([x for x in agdonor.items()]);
    return 0;
}
`

const asyncGeneratorDonorModule = `module agdonor;
export async func items(): generator<string> {
    yield "a";
    yield "b";
}
`

func TestAsyncGeneratorAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, asyncGeneratorProgram, map[string]string{"agdonor.gb": asyncGeneratorDonorModule})
	exitLanes(t, bin, dir, app, filepath.Join(dir, "main.gb"), []string{"x"}, 0, "generator\n[1, 2]\n[\"a\", \"b\"]")
}
