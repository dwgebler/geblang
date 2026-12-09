package bytecode_test

import (
	"runtime"
	"testing"
)

func TestSysHomedir_FollowsHomeVariableOnBothBackends(t *testing.T) {
	name := "HOME"
	if runtime.GOOS == "windows" {
		name = "USERPROFILE"
	}
	t.Setenv(name, "/tmp/geblang-home-parity")

	ev, vm := parityOutputs(t, "import io;\nimport sys;\nio.println(sys.homedir());\n")

	if want := "/tmp/geblang-home-parity\n"; ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
