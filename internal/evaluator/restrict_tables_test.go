package evaluator_test

import (
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// The policy is installed once per process, so the check runs in a child process.
func TestRestrictedTablesDenyEveryMember(t *testing.T) {
	const marker = "GEBLANG_RESTRICT_TABLES_CHILD"
	if os.Getenv(marker) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRestrictedTablesDenyEveryMember$", "-test.v")
		cmd.Env = append(os.Environ(), marker+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS: TestRestrictedTablesDenyEveryMember") {
			t.Fatalf("child process: %v\n%s", err, out)
		}
		return
	}

	// A registry handed out before the policy is installed must be covered too.
	early := evaluator.New(io.Discard)
	registry := native.NewBuiltinRegistry()
	policy, err := native.NewRestriction(native.RestrictPresetPure, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := native.InstallRestriction(policy); err != nil {
		t.Fatal(err)
	}
	late := evaluator.New(io.Discard)

	isDenial := func(err error, want string) bool {
		return err != nil && runtime.NewRecoverableError(err).Class == "PermissionError" && strings.Contains(err.Error(), want)
	}
	denied := 0
	for module, names := range evaluator.NativeModuleSymbols() {
		for name := range names {
			want := policy.CheckMember(module, name)
			if want == nil {
				continue
			}
			denied++
			for label, e := range map[string]*evaluator.Evaluator{"early": early, "late": late} {
				if _, err := e.CallBuiltin(module, name, nil, nil); !isDenial(err, want.Error()) && !native.IsObjectType(module, name) {
					t.Errorf("%s evaluator: %s.%s returned %v", label, module, name, err)
				}
			}
			if fn := registry.LookupKey(native.Key(module, name)); fn != nil {
				if _, err := fn(nil); !isDenial(err, want.Error()) {
					t.Errorf("registry: %s.%s returned %v", module, name, err)
				}
			}
		}
	}
	if denied < 300 {
		t.Fatalf("only %d denied members found", denied)
	}
}
