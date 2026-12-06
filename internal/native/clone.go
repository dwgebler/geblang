package native

import (
	"fmt"

	"geblang/internal/runtime"
)

func registerClone(r *Registry) {
	r.Register("clone", "deep", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("clone.deep expects one argument")
		}
		return runtime.CloneValue(args[0]), nil
	})
}

// DeepCopy is clone.deep and deepCopy(): a deep copy finished by the backend's copy hooks.
func DeepCopy(ctx ConversionContext, value runtime.Value) (runtime.Value, error) {
	if ctx.CopyHooks == nil {
		return runtime.CloneValue(value), nil
	}
	return runtime.DeepCopy(value, ctx.CopyHooks)
}
