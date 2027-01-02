package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const deepTraceRelay = `module deeprelay;
import errors;
export func calls(any f): any { return f(); }
export func size(): int { try { throw ValueError("x"); } catch (ValueError e) { return errors.frames(e).length(); } }
export func fails(): int { throw ValueError("x"); }
`

const deepTraceProgram = `import io; import errors; import deeprelay;
func dive(int n, any last): any {
  if (n == 0) { return last(); }
  return [n].map(func(int i): any { return deeprelay.calls(func(): any { return dive(i - 1, last); }); })[0];
}
for (n in [10, 200, 600]) {
  io.println("caught inside ${dive(n, deeprelay.size)}");
  try { dive(n, deeprelay.fails); } catch (ValueError e) { io.println("caught outside ${errors.frames(e).length()}"); }
}
`

func TestTraceCrossingHundredsOfModuleCallsKeepsEveryCallerParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "deeprelay.gb"), []byte(deepTraceRelay), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	evOut, vmOut := parityOutputsModulesDir(t, dir, deepTraceProgram)

	// Assert
	want := "caught inside 43\ncaught outside 43\ncaught inside 803\ncaught outside 803\ncaught inside 2403\ncaught outside 2403\n"
	if evOut != want || vmOut != want {
		t.Fatalf("want:\n%s\nevaluator:\n%s\nvm:\n%s", want, evOut, vmOut)
	}
}
