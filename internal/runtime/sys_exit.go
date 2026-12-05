package runtime

import (
	"errors"
	"fmt"
)

// SysExit is implemented by each backend's sys.exit error so the other backend can recognise it.
type SysExit interface {
	error
	SysExitCode() int
}

// SysExitCode reports the exit code when err carries a sys.exit from either backend.
func SysExitCode(err error) (int, bool) {
	var exit SysExit
	if errors.As(err, &exit) {
		return exit.SysExitCode(), true
	}
	return 0, false
}

// AsyncExitError makes a sys.exit inside an async body an ordinary failure of its task.
func AsyncExitError(err error) error {
	if code, ok := SysExitCode(err); ok {
		return fmt.Errorf("async function attempted to exit with code %d", code)
	}
	return err
}
