package main

import (
	"strings"
	"testing"
)

func TestRestrictedProgramWithLimitsHasNoDataRace(t *testing.T) {
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, true)
	dir := writeProject(t, map[string]string{"app.gb": `import async;
import io;
import store;
let done = store.Store();
async func work(int n): int {
    for (i in 1..20) {
        try { io.readText("x"); } catch (PermissionError e) { done.incr("denied"); }
        io.println("line ${i}");
        io.stderrWrite("line ${i}\n");
        import json;
        json.stringify([n]);
    }
    return n;
}
for (round in 1..5) {
    let tasks = [];
    for (n in 1..12) { tasks.push(work(n)); }
    for (t in tasks) { try { await t; } catch (LimitError e) { done.incr("refused"); } }
}
io.println("finished ${(done.get("denied") as int) > 0}");
while (true) { async.run(func(): void { io.println("noise"); }); }
`})
	for _, runtimeFlag := range []string{"--vm-strict", "--disable-vm"} {
		// The race detector reserves far more address space than runBounded allows.
		out, code := runBinary(t, bin, dir, []string{"GORACE=halt_on_error=1 exitcode=66"}, runtimeFlag, "--restrict", "pure",
			"--max-tasks", "8", "--max-output", "100K", "--max-memory", "1G", "--max-cpu", "2m", "--max-time", "2m", "app.gb")

		if code != 123 || strings.Contains(out, "DATA RACE") || !strings.Contains(out, "finished true\n") || !strings.Contains(out, "geblang: output limit exceeded (100K)\n") {
			t.Fatalf("%s: exit %d\n%.6000s", runtimeFlag, code, out)
		}
	}
}
