package bytecode

import (
	"strings"

	"geblang/internal/runtime"
)

func functionParamWiden(function FunctionInfo) []string {
	var widen []string
	for i, typ := range function.ParamTypes {
		if to := runtime.IntWidensToName(typ); to != "" {
			if widen == nil {
				widen = make([]string, len(function.ParamTypes))
			}
			widen[i] = to
		}
	}
	return widen
}

// widenArgs converts int arguments bound to decimal or float parameters; offset is the parameter index of args[0].
func widenArgs(function *FunctionInfo, args []runtime.Value, offset int) {
	if function.paramWiden == nil {
		return
	}
	for i, arg := range args {
		to := paramWidenAt(function, i+offset)
		if to == "" || arg == nil {
			continue
		}
		if function.Variadic && i+offset >= len(function.ParamTypes)-1 {
			if list, ok := arg.(*runtime.List); ok && i+offset == len(function.ParamTypes)-1 {
				for j, elem := range list.Elements {
					if widened, ok := runtime.WidenInt(elem, to); ok {
						list.Elements[j] = widened
					}
				}
				continue
			}
		}
		if widened, ok := runtime.WidenInt(arg, to); ok {
			args[i] = widened
		}
	}
}

func widenStackArgs(function *FunctionInfo, args []runtime.VMValue) {
	if function.paramWiden == nil {
		return
	}
	for i := range args {
		to := paramWidenAt(function, i)
		if to == "" {
			continue
		}
		args[i] = widenVMValue(args[i], to)
	}
}

func widenVMValue(value runtime.VMValue, to string) runtime.VMValue {
	switch value.Kind {
	case runtime.VMKindSmallInt:
		widened, _ := runtime.WidenInt(runtime.SmallInt{Value: value.I64}, to)
		return runtime.VMValueFromValue(widened)
	case runtime.VMKindBoxed:
		if widened, ok := runtime.WidenInt(value.Boxed, to); ok {
			return runtime.VMValueFromValue(widened)
		}
	}
	return value
}

func paramWidenAt(function *FunctionInfo, i int) string {
	if i < len(function.paramWiden) {
		return function.paramWiden[i]
	}
	if function.Variadic && len(function.paramWiden) > 0 {
		return function.paramWiden[len(function.paramWiden)-1]
	}
	return ""
}

func intArgWidens(function *FunctionInfo, paramIndex int, arg runtime.Value) bool {
	return runtime.CanWidenInt(arg, paramWidenAt(function, paramIndex))
}

// widenIntTo converts an int value bound for a slot of the named type when that slot widens ints.
func (vm *VM) widenIntTo(value runtime.Value, typ string) (runtime.Value, bool) {
	switch value.(type) {
	case runtime.SmallInt, runtime.Int:
	default:
		return value, false
	}
	to, cached := vm.intWidenTargets[typ]
	if !cached {
		to = runtime.IntWidensToName(vm.expandTypeAliases(typ))
		if vm.intWidenTargets == nil {
			vm.intWidenTargets = map[string]string{}
		}
		vm.intWidenTargets[typ] = to
	}
	if to == "" {
		return value, false
	}
	return runtime.WidenInt(value, to)
}

// checkFieldWrite widens an int bound for a decimal or float field, then reports a type mismatch.
func (vm *VM) checkFieldWrite(instance *runtime.Instance, name string, value *runtime.Value) (string, bool) {
	if instance == nil || instance.Class == nil {
		return "", true
	}
	field := vm.resolveFieldType(instance.Class, name)
	if widened, ok := vm.widenFieldTo(instance, field, *value); ok {
		*value = widened
	}
	return vm.fieldWriteMismatchFor(instance, field, name, *value)
}

func (vm *VM) widenFieldTo(instance *runtime.Instance, field *fieldTypeCache, value runtime.Value) (runtime.Value, bool) {
	switch value.(type) {
	case runtime.SmallInt, runtime.Int:
	default:
		return value, false
	}
	if field.declared == "" || field.spec.kind == vmTypeInt || field.spec.kind == vmTypeAny {
		return value, false
	}
	if widened, ok := vm.widenIntTo(value, field.declared); ok {
		return widened, true
	}
	if field.typeParams != nil {
		return vm.widenBoundInt(value, field.declared, runtime.DeclaringClassBindings(instance, ancestorAt(instance.Class, field.depth)))
	}
	return value, false
}

// keepExactOverloads drops candidates that fit only by int widening when another fits as-is.
func (vm *VM) keepExactOverloads(matches []int64, ordered [][]runtime.Value, extra []int, paramOffset int) ([]int64, [][]runtime.Value, []int) {
	if len(matches) < 2 {
		return matches, ordered, extra
	}
	var keptMatches []int64
	var keptOrdered [][]runtime.Value
	var keptExtra []int
	for i, index := range matches {
		if !vm.runtimeArgumentsFit(&vm.curMod.Chunk.Functions[index], ordered[i], paramOffset, nil, false) {
			continue
		}
		keptMatches = append(keptMatches, index)
		keptOrdered = append(keptOrdered, ordered[i])
		if extra != nil {
			keptExtra = append(keptExtra, extra[i])
		}
	}
	if len(keptMatches) == 0 {
		return matches, ordered, extra
	}
	return keptMatches, keptOrdered, keptExtra
}

// boundIntWiden is the numeric type an int converts to in a slot whose type names a type parameter bound to decimal or float.
func (vm *VM) boundIntWiden(typ string, bindings map[string]string) string {
	if len(bindings) == 0 || typ == "" {
		return ""
	}
	if !strings.ContainsAny(typ, "|<") {
		name := strings.TrimPrefix(typ, "?")
		bound, ok := bindings[name]
		if !ok {
			bound, ok = bindings[strings.ToLower(name)]
		}
		if !ok || bound == "int" {
			return ""
		}
		return runtime.IntWidensToName(vm.expandTypeAliases(bound))
	}
	bound, changed := runtime.SubstituteTypeBindings(vm.castTypeRef(vm.expandTypeAliases(typ)), bindings, vm.castTypeRef)
	if !changed || bound == nil {
		return ""
	}
	return runtime.IntWidensToName(vm.expandTypeAliases(bound.String()))
}

func (vm *VM) widenBoundInt(value runtime.Value, typ string, bindings map[string]string) (runtime.Value, bool) {
	switch value.(type) {
	case runtime.SmallInt, runtime.Int:
		return runtime.WidenInt(value, vm.boundIntWiden(typ, bindings))
	}
	return value, false
}

// widenBoundArgs converts the ints of args, one per parameter, that bindings turn into decimal or float.
func (vm *VM) widenBoundArgs(function *FunctionInfo, args []runtime.Value, bindings map[string]string) {
	for i, arg := range args {
		if i >= len(function.ParamTypes) {
			return
		}
		if i < len(function.paramTypeSpecs) && function.paramTypeSpecs[i].kind == vmTypeInt {
			continue
		}
		if list, ok := arg.(*runtime.List); ok && function.Variadic && i == len(function.ParamTypes)-1 {
			for j, element := range list.Elements {
				if widened, ok := vm.widenBoundInt(element, function.ParamTypes[i], bindings); ok {
					list.Elements[j] = widened
				}
			}
			continue
		}
		if widened, ok := vm.widenBoundInt(arg, function.ParamTypes[i], bindings); ok {
			args[i] = widened
		}
	}
}

func (vm *VM) widenBoundReturn(value *runtime.VMValue, meta *frameMeta, frame *callFrame) bool {
	if meta.typeParams == nil {
		return false
	}
	widened, ok := vm.widenBoundInt(value.ToValue(), meta.returnSpec.raw, frame.returnCheckBindings())
	if ok {
		*value = runtime.VMValueFromValue(widened)
	}
	return ok
}
