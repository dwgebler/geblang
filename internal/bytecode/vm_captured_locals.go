package bytecode

import "geblang/internal/runtime"

func assignShared(shared *runtime.SharedVar, value runtime.VMValue) error {
	if shared.Store(value) {
		return nil
	}
	deleted, _ := shared.Load().Boxed.(runtime.DeletedVariable)
	return undeclaredError(deleted.Name)
}

// sharedCapture reads a captured local that tasks may assign.
func sharedCapture(shared *runtime.SharedVar) (runtime.VMValue, error) {
	if held, ok := shared.Int(); ok {
		return runtime.VMValueSmallInt(held), nil
	}
	if held, ok := shared.Object(); ok {
		if pending, ok := held.(runtime.PendingFunction); ok {
			return runtime.VMValueNull, undeclaredError(pending.Name)
		}
		return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: held}, nil
	}
	value := shared.Load()
	switch value.Kind {
	case runtime.VMKindUnset:
		return runtime.VMValueNull, errUndefinedLocal
	case runtime.VMKindBoxed:
		switch held := value.Boxed.(type) {
		case runtime.PendingFunction:
			return runtime.VMValueNull, undeclaredError(held.Name)
		case runtime.DeletedVariable:
			return runtime.VMValueNull, undeclaredError(held.Name)
		}
	}
	return value, nil
}

func assignCell(cell *runtime.BytecodeCell, value runtime.VMValue) error {
	if shared := cell.ForWrite(); shared != nil {
		return assignShared(shared, value)
	}
	if deleted, ok := cell.Value.(runtime.DeletedVariable); ok {
		return undeclaredError(deleted.Name)
	}
	cell.Value = value.ToValue()
	return nil
}

// defineCell stores value in a captured local whatever it holds, even after del.
func defineCell(cell *runtime.BytecodeCell, value runtime.VMValue) {
	if shared := cell.ForWrite(); shared != nil {
		shared.Define(value)
		return
	}
	cell.Value = value.ToValue()
}
