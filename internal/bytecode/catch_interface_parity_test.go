package bytecode_test

import (
	"strings"
	"testing"
)

const catchInterfaceExpected = `coded 1
retryable 3
local l
tagged t
error ValueError
first match wins 1
union x
intersection x
builtin not coded
from function 1 true
wrong generic skipped
method 1
`

const catchInterfaceBody = `
func classify(Error e): string {
    try {
        throw e;
    } catch (RETRYABLE r) {
        return "retryable ${r.attempts()}";
    } catch (Local l) {
        return "local ${l.local()}";
    } catch (CODED c) {
        return "coded ${c.code()}";
    } catch (TAGGED<string> t) {
        return "tagged ${t.tag()}";
    } catch (Error other) {
        return "error ${other.class}";
    }
}
io.println(classify(CODEDERROR("a")));
io.println(classify(RETRYERROR("b")));
io.println(classify(LocalError("c")));
io.println(classify(TAGGEDERROR("d")));
io.println(classify(ValueError("e")));
try {
    throw RETRYERROR("x");
} catch (CODED c) {
    io.println("first match wins ${c.code()}");
} catch (RETRYABLE r) {
    io.println("wrong");
}
try {
    throw CODEDERROR("x");
} catch (IOError | CODED e) {
    io.println("union ${e.message}");
}
try {
    throw RETRYERROR("x");
} catch (CODED & RETRYABLE e) {
    io.println("intersection ${e.message}");
}
try {
    try {
        throw RuntimeError("builtin");
    } catch (CODED c) {
        io.println("wrong: builtin matched interface");
    }
} catch (RuntimeError e) {
    io.println("builtin not coded");
}
func thrower(): void { throw RETRYERROR("deep"); }
try {
    thrower();
} catch (CODED c) {
    io.println("from function ${c.code()} ${c instanceof RETRYERROR}");
}
try {
    throw TAGGEDERROR("x");
} catch (TAGGED<int> t) {
    io.println("wrong generic");
} catch (TAGGED<string> t) {
    io.println("wrong generic skipped");
}
class Service {
    func run(): string {
        try {
            throw CODEDERROR("m");
        } catch (CODED c) {
            return "method ${c.code()}";
        }
    }
}
io.println(Service().run());
`

const catchInterfaceDecls = `interface Coded { func code(): int; }
interface Retryable extends Coded { func attempts(): int; }
interface Tagged<T> { func tag(): T; }
class CodedError extends RuntimeError implements Coded { func code(): int { return 1; } }
class RetryError extends CodedError implements Retryable { func attempts(): int { return 3; } }
class TaggedError extends ValueError implements Tagged<string> { func tag(): string { return "t"; } }
`

func catchInterfaceSource(prefix, errPrefix string) string {
	return strings.NewReplacer(
		"RETRYABLE", prefix+"Retryable",
		"CODEDERROR", errPrefix+"CodedError",
		"RETRYERROR", errPrefix+"RetryError",
		"TAGGEDERROR", errPrefix+"TaggedError",
		"TAGGED", prefix+"Tagged",
		"CODED", prefix+"Coded",
	).Replace(catchInterfaceBody)
}

func TestCatchMatchesInterfacesSingleModule(t *testing.T) {
	src := "import io;\n" + catchInterfaceDecls +
		"interface Local { func local(): string; }\nclass LocalError extends CodedError implements Local { func local(): string { return \"l\"; } }\n" +
		catchInterfaceSource("", "")
	eval, vm := parityOutputs(t, src)
	if eval != catchInterfaceExpected || vm != catchInterfaceExpected {
		t.Fatalf("eval:\n%s\nvm:\n%s", eval, vm)
	}
}

func TestCatchMatchesInterfacesAcrossModules(t *testing.T) {
	modules := map[string]string{
		"ifaces.gb": "module ifaces;\nexport interface Coded { func code(): int; }\nexport interface Retryable extends Coded { func attempts(): int; }\nexport interface Tagged<T> { func tag(): T; }\n",
		"errs.gb":   "module errs;\nimport ifaces;\nexport class CodedError extends RuntimeError implements ifaces.Coded { func code(): int { return 1; } }\nexport class RetryError extends CodedError implements ifaces.Retryable { func attempts(): int { return 3; } }\nexport class TaggedError extends ValueError implements ifaces.Tagged<string> { func tag(): string { return \"t\"; } }\n",
	}
	src := "import io;\nimport ifaces;\nimport errs;\n" +
		"interface Local { func local(): string; }\nclass LocalError extends errs.CodedError implements Local { func local(): string { return \"l\"; } }\n" +
		catchInterfaceSource("ifaces.", "errs.")
	eval, vm := parityModuleOutputs(t, modules, src)
	if eval != catchInterfaceExpected || vm != catchInterfaceExpected {
		t.Fatalf("eval:\n%s\nvm:\n%s", eval, vm)
	}
	fromSrc := "import io;\nimport errs;\nfrom ifaces import Coded, Retryable, Tagged;\n" +
		"interface Local { func local(): string; }\nclass LocalError extends errs.CodedError implements Local { func local(): string { return \"l\"; } }\n" +
		catchInterfaceSource("", "errs.")
	eval, vm = parityModuleOutputs(t, modules, fromSrc)
	if eval != catchInterfaceExpected || vm != catchInterfaceExpected {
		t.Fatalf("from-import eval:\n%s\nvm:\n%s", eval, vm)
	}
}

func TestCatchUnionMatchesOnlyItsArms(t *testing.T) {
	src := `import io;
try {
    throw ValueError("x");
} catch (IOError | TypeError e) {
    io.println("wrong");
} catch (Error e) {
    io.println("fell through ${e.class}");
}
try {
    throw TypeError("y");
} catch (IOError | TypeError e) {
    io.println("arm ${e.class}");
}
`
	want := "fell through ValueError\narm TypeError\n"
	eval, vm := parityOutputs(t, src)
	if eval != want || vm != want {
		t.Fatalf("eval %q, vm %q", eval, vm)
	}
}
