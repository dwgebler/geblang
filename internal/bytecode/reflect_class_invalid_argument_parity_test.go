package bytecode_test

import "testing"

func TestParityReflectClassInvalidArgumentMessage(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import reflect;

func f(): int { return 1; }

for (any v in [1, true, null, [1], {"a": 1}, f, 1.5]) {
    try {
        reflect.class(v);
    } catch (Error e) {
        io.println("${typeof(e)}: ${e.message}");
    }
}
`)
	want := "RuntimeError: reflect.class expects class, instance, or name string, got int\n" +
		"RuntimeError: reflect.class expects class, instance, or name string, got bool\n" +
		"RuntimeError: reflect.class expects class, instance, or name string, got null\n" +
		"RuntimeError: reflect.class expects class, instance, or name string, got list\n" +
		"RuntimeError: reflect.class expects class, instance, or name string, got dict\n" +
		"RuntimeError: reflect.class expects class, instance, or name string, got func\n" +
		"RuntimeError: reflect.class expects class, instance, or name string, got decimal\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
