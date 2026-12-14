package bytecode_test

import (
	"strings"
	"testing"

	"geblang/internal/native"
)

// catalogResultAllows reports whether a runtime typeof name fits a catalogued result type.
func catalogResultAllows(result, observed string) bool {
	result = strings.TrimSpace(result)
	nullable := strings.HasPrefix(result, "?")
	if observed == "null" {
		return nullable
	}
	for _, arm := range strings.Split(strings.TrimPrefix(result, "?"), "|") {
		base, _, _ := strings.Cut(strings.TrimSpace(arm), "<")
		if base == "any" || strings.EqualFold(stripQualifier(base), stripQualifier(observed)) {
			return true
		}
	}
	return false
}

func stripQualifier(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return name
}

func TestParityCatalogResults_CorrectedNatives_MatchRuntimeValues(t *testing.T) {
	// Arrange
	source := `import io;
import uuid;
import collections;
import crypt;
import errors;
import re;
import reflect;
import store;
import vecmath;

func show(string label, any v): void {
    io.println("${label}=${typeof(v)}");
}
show("uuid.v1", uuid.v1());
show("uuid.v3", uuid.v3(uuid.namespaceDNS(), "x"));
show("uuid.v4", uuid.v4());
show("uuid.v5", uuid.v5(uuid.namespaceURL(), "x"));
show("uuid.v7", uuid.v7());
show("uuid.nil", uuid.nil());
show("uuid.parse", uuid.parse("550E8400-E29B-41D4-A716-446655440000"));
show("uuid.namespaceDNS", uuid.namespaceDNS());
show("uuid.namespaceURL", uuid.namespaceURL());
show("uuid.namespaceOID", uuid.namespaceOID());
show("uuid.namespaceX500", uuid.namespaceX500());
show("uuid.toBytes", uuid.toBytes(uuid.nil()));
show("collections.partition", collections.partition([1, 2, 3], (int x) => x > 1));
show("collections.take", collections.take([1, 2, 3], 2));
show("collections.reverse", collections.reverse("abc"));
show("collections.reverse", collections.reverse([1, 2]));
show("crypt.jwtVerify", crypt.jwtVerify("a.b.c", "k"));
show("errors.frames", errors.frames(ValueError("x")));
show("io.buffer", io.buffer());
show("io.memory", io.memory());
show("io.stdin", io.stdin());
show("io.stdout", io.stdout());
show("io.stderr", io.stderr());
string path = io.tempFile("cr");
let file = io.open(path, "r");
show("io.readLine", io.readLine(file));
io.close(file);
show("re.find", re.find("z", "abc"));
show("re.find", re.find("b", "abc"));
show("re.match", re.match("z", "abc"));
show("re.match", re.match("b", "abc"));
show("reflect.location", reflect.location(io.println));
show("reflect.class", reflect.class("NoSuchClass"));
show("reflect.interface", reflect.interface("NoSuchInterface"));
show("store.new", store.new());
show("vecmath.normalize", vecmath.normalize([3.0f, 4.0f]));
show("vecmath.normalize", vecmath.normalize([[3.0f, 4.0f]]));
try {
    throw ValueError("x");
} catch (Error e) {
    show("errors.stackTrace", errors.stackTrace(e));
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, line := range strings.Split(strings.TrimSpace(ev), "\n") {
		name, observed, _ := strings.Cut(line, "=")
		module, function, _ := strings.Cut(name, ".")
		doc, ok := native.StdlibModuleDoc(module)
		if !ok {
			t.Fatalf("no catalog for module %s", module)
		}
		fn, ok := doc.Functions[function]
		if !ok {
			t.Fatalf("no catalog entry for %s", name)
		}
		if !catalogResultAllows(fn.Result, observed) {
			t.Fatalf("%s is catalogued as %q but returned %s", name, fn.Result, observed)
		}
	}
}
