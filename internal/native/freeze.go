package native

import (
	"fmt"

	"geblang/internal/runtime"
)

func init() {
	runtime.ElementKey = DictKey
}

func registerFreeze(r *Registry) {
	r.Register("freeze", "shallow", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("freeze.shallow expects one argument")
		}
		// No caller context here, so a request's freeze also waits out a request copy; freezing is rare.
		locked := runtime.LockProgramWrite()
		defer runtime.UnlockProgramWrite(locked)
		return runtime.ShallowFreeze(args[0]), nil
	})

	r.Register("freeze", "deep", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("freeze.deep expects one argument")
		}
		locked := runtime.LockProgramWrite()
		defer runtime.UnlockProgramWrite(locked)
		return runtime.DeepFreezeChecked(args[0])
	})

	r.Register("freeze", "isFrozen", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("freeze.isFrozen expects one argument")
		}
		return runtime.Bool{Value: runtime.IsFrozen(args[0])}, nil
	})
}
