package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFFIMemoryGate_FollowsTheLaunchFlagInTasksAndImports(t *testing.T) {
	// Arrange
	if runtime.GOOS != "linux" {
		t.Skip("uses libc.so.6")
	}
	bin := buildGeblangBinary(t, false)
	project := t.TempDir()
	writeFixtureFiles(t, project, map[string]string{
		"mem.gb": `module mem;
import ffi;
import bytes;
export func roundTrip(string text): string {
    let p = ffi.alloc(16);
    ffi.writeBytes(p, bytes.fromString(text));
    string out = ffi.readBytes(p, text.length()).toString();
    ffi.free(p);
    return out;
}
`,
		"main.gb": `import io;
import async;
import ffi;
import mem;
io.println(mem.roundTrip("direct"));
io.println(await async.run(func(): string { return mem.roundTrip("task"); }));
let lib = ffi.dlopen("libc.so.6");
let strlen = lib.symbol("strlen", [ffi.CSTRING], ffi.UINT64);
io.println(await async.run(func(): int { return strlen("inside") as int; }));
io.println(await async.run(func(): string { let other = ffi.dlopen("libc.so.6"); other.close(); return "dlopen in task"; }));
`,
	})
	allowed := "direct\ntask\n6\ndlopen in task\n"
	denied := "uncaught PermissionError: ffi.alloc: FFI disabled"

	for _, runtimeArgs := range [][]string{{"run"}, {"run", "--disable-vm"}} {
		for _, grant := range []bool{true, false} {
			args := append([]string{}, runtimeArgs...)
			if grant {
				args = append(args, "--allow-ffi", "libc.so.*")
			}
			args = append(args, "main.gb")

			// Act
			cmd := exec.Command(bin, args...)
			cmd.Dir = project
			cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+filepath.Join(t.TempDir(), "cache"))
			output, err := cmd.CombinedOutput()

			// Assert
			if grant && (err != nil || string(output) != allowed) {
				t.Fatalf("%v: %v, output %q, want %q", args, err, output, allowed)
			}
			if !grant && (err == nil || !strings.HasPrefix(string(output), denied)) {
				t.Fatalf("%v: %v, output %q, want prefix %q", args, err, output, denied)
			}
		}
	}
}
