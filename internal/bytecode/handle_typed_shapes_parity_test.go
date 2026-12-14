package bytecode_test

import (
	"strings"
	"testing"
)

const handleShapesPrelude = `import io;
import io as fsx;
import db;
import net;

let h = io.open(io.tempFile("hs"), "r");
let conn = db.open("sqlite", ":memory:");
func attempt(string label, func body): void {
    try {
        io.println("${label}: ${body()}");
    } catch (TypeError e) {
        io.println("${label}: TypeError ${e.message}");
    }
}
`

func TestParityHandleTypes_InsideCollections_AcceptMatchingKinds(t *testing.T) {
	// Arrange
	source := handleShapesPrelude + `
func takesList(list<io.FileHandle> hs): int { return hs.length(); }
func takesDict(dict<string, io.FileHandle> hs): int { return hs.length(); }
func takesSet(set<io.FileHandle> hs): int { return hs.length(); }
func takesNested(list<list<io.FileHandle>> hs): int { return hs[0].length(); }
func takesAliased(list<fsx.FileHandle> hs): int { return hs.length(); }
func variadic(io.FileHandle ...hs): int { return hs.length(); }

io.println(takesList([h, h]));
io.println(takesDict({"a": h}));
io.println(takesSet({h}));
io.println(takesNested([[h]]));
io.println(takesAliased([h]));
io.println(variadic(h, h, h));
list<io.FileHandle> pushed = [];
pushed.push(h);
pushed[0] = h;
dict<string, db.ConnectionHandle> pool = {};
pool["main"] = conn;
set<io.FileHandle> unique = {};
unique.add(h);
io.println("${pushed.length()} ${pool.length()} ${unique.length()}");
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "2\n1\n1\n1\n1\n3\n1 1 1\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityHandleTypes_InUnionsAndNullables_AcceptHandles(t *testing.T) {
	// Arrange
	source := handleShapesPrelude + `
func left(io.FileHandle|string v): string { return "${typeof(v)}"; }
func right(int|io.FileHandle v): string { return "${typeof(v)}"; }
func either(io.FileHandle|db.ConnectionHandle v): string { return "${typeof(v)}"; }
func maybe(?io.FileHandle v): string { return "${typeof(v)}"; }
func pick(bool b): io.FileHandle|string {
    if (b) { return h; }
    return "none";
}

io.println("${left(h)} ${right(h)} ${either(conn)} ${maybe(h)} ${maybe(null)} ${typeof(pick(true))}");
list<io.FileHandle|int> mixed = [h, 1];
io.println(mixed.length());
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "FileHandle FileHandle ConnectionHandle FileHandle null FileHandle\n2\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityHandleTypes_InFieldsReturnsAndGenerics_OnBaseAndSubclass(t *testing.T) {
	// Arrange
	source := handleShapesPrelude + `
class Pool {
    list<io.FileHandle> items = [];
    ?io.FileHandle current = null;
    func add(io.FileHandle handle): Pool {
        this.items.push(handle);
        this.current = handle;
        return this;
    }
    func all(): list<io.FileHandle> { return this.items; }
}
class NamedPool extends Pool {
    func NamedPool(io.FileHandle first) { this.add(first); }
}
class Box<T> {
    T value;
    func Box(T value) { this.value = value; }
}
func first<T>(list<T> xs): T { return xs[0]; }

let base = Pool().add(h);
let sub = NamedPool(h).add(h);
Box<io.FileHandle> boxed = Box<io.FileHandle>(h);
Box<list<io.FileHandle>> listed = Box<list<io.FileHandle>>([h]);
io.println("${base.all().length()} ${sub.all().length()} ${typeof(sub.current)}");
io.println("${typeof(boxed.value)} ${listed.value.length()} ${typeof(first([h]))}");
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "1 2 FileHandle\nFileHandle 1 FileHandle\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityHandleTypes_InstanceofCollections_MatchByKind(t *testing.T) {
	// Arrange
	source := handleShapesPrelude + `
list<fsx.FileHandle> declared = [h];
io.println([
    [h] instanceof list<io.FileHandle>,
    [h] instanceof list<fsx.FileHandle>,
    {"a": h} instanceof dict<string, io.FileHandle>,
    declared instanceof list<io.FileHandle>,
    [h, 1] instanceof list<io.FileHandle|int>,
    [h] instanceof list<net.SocketHandle>,
    [h] instanceof list<int>,
    [conn] instanceof list<io.FileHandle>
]);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "[true, true, true, true, true, false, false, false]\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityHandleTypes_WrongKindsInCollections_AreRejected(t *testing.T) {
	// Arrange
	source := handleShapesPrelude + `
any anyHandle = h;
any anyConn = conn;
func sockets(list<net.SocketHandle> xs): int { return xs.length(); }
func socketsVariadic(net.SocketHandle ...xs): int { return xs.length(); }
func socketOrInt(net.SocketHandle|int v): string { return "${typeof(v)}"; }
attempt("push", func(): any { list<net.SocketHandle> xs = []; xs.push(anyHandle); return xs; });
attempt("int list", func(): any { list<int> xs = []; xs.push(anyHandle); return xs; });
attempt("assign", func(): any { any raw = [anyHandle]; list<io.FileHandle> ok = raw; list<db.ConnectionHandle> bad = raw; return bad; });
attempt("dict", func(): any { dict<string, io.FileHandle> d = {}; d["k"] = anyConn; return d; });
attempt("param", func(): any { return sockets([anyHandle]); });
attempt("variadic", func(): any { return socketsVariadic(anyHandle); });
attempt("union", func(): any { return socketOrInt(anyHandle); });
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, label := range []string{"push", "int list", "assign", "dict", "param", "variadic", "union"} {
		if !strings.Contains(ev, "\n"+label+": TypeError ") && !strings.HasPrefix(ev, label+": TypeError ") {
			t.Fatalf("%s was not rejected:\n%s", label, ev)
		}
	}
}
