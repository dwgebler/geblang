package runtime

import "reflect"

// Reaches reports whether target is root or is reached from it through containers, fields, enum payloads, bound receivers and closure captures, compared as `is` compares; captures lists a function value's captured variables where the value does not hold them.
func Reaches(root, target Value, captures func(Function) []Value) bool {
	targetKey := containerIdentity(target)
	seen := map[any]struct{}{}
	stack := []Value{root}
	for len(stack) > 0 {
		value := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if value == nil {
			continue
		}
		key := containerIdentity(value)
		if targetKey != nil {
			if key == targetKey {
				return true
			}
		} else if ValuesIdentical(value, target) {
			return true
		}
		switch v := value.(type) {
		case Error:
			if v.Object != nil {
				stack = append(stack, v.Object)
			}
			key = errorFieldsIdentity(v)
		case EnumVariant:
			key = sliceIdentity(v.Fields)
		case BytecodeClosure:
			key = sliceIdentity(v.Upvalues)
		case *BytecodeCell:
			key = v
		case Function:
			key = functionIdentity(v)
		case OverloadedFunction:
			key = sliceIdentity(v.Callables)
		case DecoratorTarget:
			if v.Callable != nil {
				stack = append(stack, v.Callable)
			}
		}
		if key == nil {
			continue
		}
		if _, visited := seen[key]; visited {
			continue
		}
		seen[key] = struct{}{}
		switch v := value.(type) {
		case *List:
			stack = append(stack, v.Elements...)
		case Dict:
			v.ForEachEntry(func(_ string, entry DictEntry) bool {
				stack = append(stack, entry.Key, entry.Value)
				return true
			})
		case Set:
			for _, entry := range v.Elements {
				stack = append(stack, entry.Value)
			}
		case *Instance:
			for _, field := range v.Fields() {
				stack = append(stack, field)
			}
		case Error:
			for _, field := range v.Fields {
				stack = append(stack, field)
			}
		case EnumVariant:
			stack = append(stack, v.Fields...)
		case BytecodeClosure:
			stack = append(stack, v.Upvalues...)
		case *BytecodeCell:
			stack = append(stack, v.Load())
		case Function:
			stack = append(stack, functionReferents(v, captures)...)
		case OverloadedFunction:
			stack = append(stack, v.Callables...)
		}
	}
	return false
}

// containerIdentity keys a container by the store `is` compares, or is nil for a value with nothing to walk.
func containerIdentity(value Value) any {
	switch v := value.(type) {
	case *List:
		return v
	case *Instance:
		return v
	case Set:
		if len(v.Elements) == 0 {
			return nil
		}
		return reflect.ValueOf(v.Elements).UnsafePointer()
	case Dict:
		switch {
		case v.dictHeader == nil:
			return nil
		case v.data != nil:
			return v.data
		case v.Order != nil:
			return v.Order
		case len(v.Entries) == 0:
			return nil
		}
		return reflect.ValueOf(v.Entries).UnsafePointer()
	}
	return nil
}

// errorFieldsIdentity keys a built-in error by its field store, so an error held in its own fields is walked once.
func errorFieldsIdentity(v Error) any {
	if len(v.Fields) == 0 {
		return nil
	}
	return reflect.ValueOf(v.Fields).UnsafePointer()
}

// sliceIdentity keys a value by the backing store of its fields, so a value held in its own fields is walked once.
func sliceIdentity(fields []Value) any {
	if len(fields) == 0 {
		return nil
	}
	return reflect.ValueOf(fields).UnsafePointer()
}

type closureKey struct {
	env  *Environment
	body any
}

// functionIdentity keys a function value by what it binds or captures, or is nil when it holds nothing to walk.
func functionIdentity(fn Function) any {
	switch {
	case fn.Rebinding != nil:
		return fn.Rebinding
	case fn.MethodTarget != nil:
		return fn.MethodTarget
	case fn.PrimitiveReceiver != nil || fn.BridgeOrigin != nil:
		return fn.Identity
	case fn.Env != nil && fn.Body != nil:
		return closureKey{fn.Env, fn.Body}
	}
	return nil
}

func functionReferents(fn Function, captures func(Function) []Value) []Value {
	var out []Value
	if fn.Rebinding != nil && fn.Rebinding.Receiver != nil {
		out = append(out, fn.Rebinding.Receiver)
	}
	if fn.MethodTarget != nil && fn.MethodTarget.Instance != nil {
		out = append(out, fn.MethodTarget.Instance)
	}
	if fn.PrimitiveReceiver != nil {
		out = append(out, fn.PrimitiveReceiver)
	}
	if fn.BridgeOrigin != nil {
		out = append(out, fn.BridgeOrigin)
	}
	if captures != nil && fn.Env != nil && fn.Body != nil {
		out = append(out, captures(fn)...)
	}
	return out
}
