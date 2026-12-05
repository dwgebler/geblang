package main

import (
	"path/filepath"
	"testing"
)

const tailCallDefersProgram = `module main;
import io;
import tcdonor;

func deep(int n): int {
    defer io.println("defer ${n}");
    if (n == 0) { return 0; }
    return deep(n - 1);
}

export func main(list<string> args): int {
    deep(2);
    tcdonor.countdown(1);
    return 0;
}
`

const tailCallDefersDonorModule = `module tcdonor;
import io;
export func countdown(int n): int {
    defer io.println("donor ${n}");
    if (n == 0) { return 0; }
    return countdown(n - 1);
}
`

func TestTailCallDefersAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, tailCallDefersProgram, map[string]string{"tcdonor.gb": tailCallDefersDonorModule})
	exitLanes(t, bin, dir, app, filepath.Join(dir, "main.gb"), []string{"x"}, 0, "defer 0\ndefer 1\ndefer 2\ndonor 0\ndonor 1")
}
