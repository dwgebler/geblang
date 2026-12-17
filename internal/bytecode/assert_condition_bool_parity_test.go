package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const assertConditionBoolProgram = `import io;

class Flag {
    func __not(): bool { return false; }
}

func checkInFunction(any value): string {
    try {
        assert(value);
    } catch (TypeError e) {
        return e.message;
    }
    return "passed";
}

class Checker {
    func check(any value): string {
        try {
            assert(value, "unused");
        } catch (TypeError e) {
            return e.message;
        }
        return "passed";
    }

    func filter(list<any> flags): string {
        try {
            let kept = [f for f in flags if f];
        } catch (TypeError e) {
            return e.message;
        }
        return "kept";
    }
}

list<any> values = [1, "s", null, Flag()];
for (value in values) {
    try {
        assert(value);
    } catch (TypeError e) {
        io.println(e.message);
    }
}
io.println(checkInFunction(0));
io.println(checkInFunction(true));
io.println(Checker().check([true]));
io.println(Checker().filter([true, false]));
io.println(Checker().filter([1]));

try {
    assert(false, 5);
} catch (Error e) {
    io.println(e.message);
}

any flag = "s";
try {
    let d = {x: 1 for x in [1] if flag};
} catch (TypeError e) {
    io.println(e.message);
}
try {
    let s = {x for x in [1] for y in [2] if flag};
} catch (TypeError e) {
    io.println(e.message);
}
`

func TestAssertConditionBool_EveryContext_MatchesEvaluator(t *testing.T) {
	ev, vm := parityOutputs(t, assertConditionBoolProgram)

	want := "assert condition must be bool, got int\n" +
		"assert condition must be bool, got string\n" +
		"assert condition must be bool, got null\n" +
		"assert condition must be bool, got Flag\n" +
		"assert condition must be bool, got int\n" +
		"passed\n" +
		"assert condition must be bool, got list\n" +
		"kept\n" +
		"condition must be bool, got int\n" +
		"AssertionError message must be string\n" +
		"condition must be bool, got string\n" +
		"condition must be bool, got string\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("VM output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}

const assertConditionBoolModule = `module assertdonor;

export func guarded(any value): string {
    try {
        assert(value);
    } catch (TypeError e) {
        return e.message;
    }
    return "passed";
}

export func filtered(list<any> flags): string {
    try {
        let kept = [f for f in flags if f];
    } catch (TypeError e) {
        return e.message;
    }
    return "kept";
}
`

func TestAssertConditionBool_CrossModule_MatchesEvaluator(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "assertdonor.gb"), []byte(assertConditionBoolModule), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import assertdonor;
io.println(assertdonor.guarded(1));
io.println(assertdonor.guarded(true));
io.println(assertdonor.filtered(["x"]));
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	want := "assert condition must be bool, got int\npassed\ncondition must be bool, got string\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("VM output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}
