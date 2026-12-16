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
		return runtime.CloneValueChecked(args[0])
	})
}

// DeepCopy is clone.deep and deepCopy(): a deep copy finished by the backend's copy hooks.
func DeepCopy(ctx ConversionContext, value runtime.Value) (runtime.Value, error) {
	if ctx.CopyHooks == nil {
		return runtime.CloneValueChecked(value)
	}
	return runtime.DeepCopy(value, ctx.CopyHooks)
}
