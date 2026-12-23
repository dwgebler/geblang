package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const sourceNativeFallbackProgram = `import io;
import profiler;
import profiler as prof;
import store;
from profiler import snapshot, delta;
from store import new, get, set;

func viaFunction(): string {
    let read = profiler.memory;
    return typeof(read()) as string;
}

class Probe {
    func run(): string {
        let s = prof.snapshot();
        return typeof(prof.delta(snapshot: s)) as string;
    }
}

let reader = profiler.snapshot;
io.println(typeof(reader()));
io.println(typeof(prof.snapshot));
io.println(typeof(delta(snapshot())));
io.println(typeof(profiler.delta(snapshot: profiler.snapshot())));
io.println(viaFunction());
io.println(Probe().run());

let h = new();
set(h, "a", 1);
let incr = store.incr;
io.println(incr(h, "a", 2));
io.println(store.get(h, "a"));
io.println(get(h, "a"));

io.println(dir(profiler));
io.println(dir(prof));
io.println(dir(store).contains("incr"));

try {
    let missing = profiler.nosuch;
} catch (Error e) {
    io.println(e.message);
}
`

func TestSourceModuleNativeFallback_EveryAccessPath_MatchesEvaluator(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, sourceNativeFallbackProgram)

	want := "dict\nfunc\ndict\ndict\ndict\ndict\n3\n3\n3\n" +
		`["Profile", "Timer", "beginCapture", "captureDepth", "cpu", "delta", "endCapture", "memory", "peak", "profile", "snapshot", "timer"]` + "\n" +
		`["Profile", "Timer", "beginCapture", "captureDepth", "cpu", "delta", "endCapture", "memory", "peak", "profile", "snapshot", "timer"]` + "\n" +
		"true\nmodule profiler has no export nosuch\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("VM output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}

const sourceNativeFallbackModule = `module fallbackuser;
import profiler;
from store import new, set, get;

export func storeRoundTrip(): int {
    let h = new();
    set(h, "k", 7);
    return get(h, "k");
}

export func snapshotKind(): string {
    let read = profiler.snapshot;
    return typeof(read()) as string;
}
`

func TestSourceModuleNativeFallback_CrossModule_MatchesEvaluator(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fallbackuser.gb"), []byte(sourceNativeFallbackModule), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import fallbackuser;
io.println(fallbackuser.storeRoundTrip());
io.println(fallbackuser.snapshotKind());
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	if ev != "7\ndict\n" {
		t.Fatalf("evaluator output:\n%s", ev)
	}
	if vm != ev {
		t.Fatalf("VM output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}
