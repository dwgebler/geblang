package bytecode_test

import "testing"

func TestParityFFIMemoryPrimitivesRequireTheFFIPolicy(t *testing.T) {
	// Arrange
	source := `import io;
import ffi;
import bytes;

dict<string, any> calls = {
    "alloc": func(): any { return ffi.alloc(8); },
    "readBytes": func(): any { return ffi.readBytes(4194304, 4); },
    "writeBytes": func(): any { return ffi.writeBytes(4194304, bytes.fromString("x")); },
    "cString": func(): any { return ffi.cString("x"); }
};
for (name in calls.keys()) {
    try {
        (calls[name] as callable)();
        io.println("${name}: allowed");
    } catch (PermissionError e) {
        io.println("${name}: ${e.message}");
    }
}
io.println("sizeOf: ${ffi.sizeOf(ffi.INT64)}");
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := ""
	for _, name := range []string{"alloc", "readBytes", "writeBytes", "cString"} {
		want += name + ": ffi." + name + ": FFI disabled (no permissions.ffi block in geblang.yaml; add one or pass --allow-ffi)\n"
	}
	want += "sizeOf: 8\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
