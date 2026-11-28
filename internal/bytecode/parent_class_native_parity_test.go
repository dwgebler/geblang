package bytecode_test

import "testing"

func TestParityReflectParentClassResolvesNativeParent(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import reflect;
import test as t;
class Suite extends t.Test {}
class Base {}
class Sub extends Base {}
io.println(["${reflect.parentClass(Suite)}", reflect.parentClass(Suite) == t.Test, "${reflect.parentClass(Sub)}"]);
`)
	want := "[\"<class Test>\", true, \"<class Base>\"]\n"
	if ev != want || vm != want {
		t.Fatalf("parentClass native parent:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
