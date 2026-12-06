package evaluator

import "geblang/internal/runtime"

const cloneHookName = "__clone"

// copyHooks runs __clone on the copies clone.deep and deepCopy() make and tracks destructible copies.
func (e *Evaluator) copyHooks() *runtime.CopyHooks {
	return &runtime.CopyHooks{
		Inspect: func(sample *runtime.Instance) (bool, bool) {
			_, hook := lookupMethod(sample.Class, cloneHookName)
			return hook, sample.Class.Destructor != nil
		},
		Invoke: func(copy, original *runtime.Instance) error {
			method, ok := lookupMethod(copy.Class, cloneHookName)
			if !ok {
				return nil
			}
			var args []runtime.Value
			if len(method.CallParameters()) > 0 {
				args = []runtime.Value{original}
			}
			_, _, err := e.invokeInstanceMethod(copy, cloneHookName, args)
			return err
		},
		Track: func(copy *runtime.Instance) {
			e.destructibleInstances = append(e.destructibleInstances, copy)
		},
	}
}
