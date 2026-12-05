package bytecode_test

import (
	"fmt"
	"os"
	"testing"

	"geblang/internal/tmpenv"
)

// Programs under test create temp files through io.tempDir; keep them out of the real temp dir.
func TestMain(m *testing.M) {
	removeTemp, err := tmpenv.Isolate("geblang-bytecode-tmp-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	removeTemp()
	os.Exit(code)
}
