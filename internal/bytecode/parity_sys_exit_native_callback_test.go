package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sysExitNativeCallbackDonor = `module sys_exit_native_callback_donor;
import sys;

export func exiting(int x): int {
    sys.exit(60);
    return x;
}

export class Serialized {
    func __serialize(): dict {
        sys.exit(61);
        return {};
    }
}
`

const sysExitNativeCallbackSource = `import collections;
import io;
import json;
import yaml;
import sys;
import test;
import async.tasks;
import sys_exit_native_callback_donor as donor;

let gate = false;
let reached = 0;

func bail(int code): bool {
    if (gate) {
        sys.exit(code);
    }
    return true;
}

class Serializes {
    func __serialize(): dict {
        bail(20);
        return {};
    }
}

class Deserializes {
    static func __deserialize(dict d): Deserializes {
        bail(21);
        return Deserializes();
    }
}

class NativeCallbackSubject extends test.Test {
    @test
    func listMap(): void { [1].map(func(int x): bool { return bail(1); }); reached = reached + 1; }

    @test
    func listFilter(): void { [1].filter(func(int x): bool { return bail(2); }); reached = reached + 1; }

    @test
    func listReduce(): void { [1, 2].reduce(func(int a, int b): int { bail(3); return a; }, 0); reached = reached + 1; }

    @test
    func listSortBy(): void { [2, 1].sortBy(func(int x): int { bail(4); return x; }); reached = reached + 1; }

    @test
    func listSortComparator(): void { [2, 1].sort(func(int a, int b): int { bail(5); return 0; }); reached = reached + 1; }

    @test
    func listGroupBy(): void { [1].groupBy(func(int x): bool { return bail(6); }); reached = reached + 1; }

    @test
    func listSumBy(): void { [1].sumBy(func(int x): int { bail(7); return x; }); reached = reached + 1; }

    @test
    func listAverageBy(): void { [1].averageBy(func(int x): int { bail(8); return x; }); reached = reached + 1; }

    @test
    func listAny(): void { [1].any(func(int x): bool { return bail(9); }); reached = reached + 1; }

    @test
    func dictFilter(): void { {"a": 1}.filter(func(string k, int v): bool { return bail(10); }); reached = reached + 1; }

    @test
    func dictMapValues(): void { {"a": 1}.mapValues(func(int v): bool { return bail(11); }); reached = reached + 1; }

    @test
    func setMap(): void { set<int> s = {1}; s.map(func(int x): bool { return bail(12); }); reached = reached + 1; }

    @test
    func collectionsMap(): void { collections.map([1], func(int x): bool { return bail(13); }); reached = reached + 1; }

    @test
    func lazyMap(): void { for (x in collections.lazyMap([1], func(int x): bool { return bail(14); })) { reached = reached + 1; } }

    @test
    func nestedCallbacks(): void { [1].map(func(int x): list<bool> { return [x].map(func(int y): bool { return bail(15); }); }); reached = reached + 1; }

    @test
    func insideTryCatch(): void {
        try { [1].map(func(int x): bool { return bail(16); }); } catch (Error e) { reached = reached + 1; }
        reached = reached + 1;
    }

    @test
    func tasksRetry(): void { tasks.retry(func(): bool { return bail(17); }); reached = reached + 1; }

    @test
    func jsonSerializeHook(): void { if (gate) { json.stringify(Serializes()); reached = reached + 1; } }

    @test
    func yamlSerializeHook(): void { if (gate) { yaml.stringify({"a": Serializes()}); reached = reached + 1; } }

    @test
    func jsonDeserializeHook(): void { if (gate) { json.parseAs("{}", Deserializes); reached = reached + 1; } }

    @test
    func crossModuleCallback(): void { if (gate) { [1].map(donor.exiting); reached = reached + 1; } }

    @test
    func crossModuleSerializeHook(): void { if (gate) { json.stringify(donor.Serialized()); reached = reached + 1; } }
}

gate = true;
let r = test.run(NativeCallbackSubject);
gate = false;
io.println("${reached} ${r["total"]} ${r["failed"]}");
for (f in r["failures"]) { io.println(f); }
`

func TestParitySysExitPropagatesFromNativeCallbacks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sys_exit_native_callback_donor.gb"), []byte(sysExitNativeCallbackDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, sysExitNativeCallbackSource)
	want := "0 22 22\n" + strings.Join([]string{
		"listMap: called sys.exit(1)",
		"listFilter: called sys.exit(2)",
		"listReduce: called sys.exit(3)",
		"listSortBy: called sys.exit(4)",
		"listSortComparator: called sys.exit(5)",
		"listGroupBy: called sys.exit(6)",
		"listSumBy: called sys.exit(7)",
		"listAverageBy: called sys.exit(8)",
		"listAny: called sys.exit(9)",
		"dictFilter: called sys.exit(10)",
		"dictMapValues: called sys.exit(11)",
		"setMap: called sys.exit(12)",
		"collectionsMap: called sys.exit(13)",
		"lazyMap: called sys.exit(14)",
		"nestedCallbacks: called sys.exit(15)",
		"insideTryCatch: called sys.exit(16)",
		"tasksRetry: called sys.exit(17)",
		"jsonSerializeHook: called sys.exit(20)",
		"yamlSerializeHook: called sys.exit(20)",
		"jsonDeserializeHook: called sys.exit(21)",
		"crossModuleCallback: called sys.exit(60)",
		"crossModuleSerializeHook: called sys.exit(61)",
	}, "\n") + "\n"
	if ev != want || vm != want {
		t.Fatalf("want:\n%s\nevaluator:\n%s\nvm:\n%s", want, ev, vm)
	}
}
