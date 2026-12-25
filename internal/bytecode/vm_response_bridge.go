package bytecode

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// responseBridgingHandler makes a server handler's returned stream and websocket functions callable by the server.
func (vm *VM) responseBridgingHandler(handler runtime.Value) runtime.Value {
	if target, ok := handler.(runtime.DecoratorTarget); ok && target.Callable != nil {
		target.Callable = vm.responseBridgingHandler(target.Callable)
		return target
	}
	if set, ok := handler.(runtime.OverloadedFunction); ok {
		set.Overloads = append([]runtime.Function(nil), set.Overloads...)
		for i := range set.Overloads {
			set.Overloads[i], _ = vm.responseBridgingHandler(set.Overloads[i]).(runtime.Function)
		}
		return set
	}
	fn, ok := handler.(runtime.Function)
	if !ok {
		return handler
	}
	if call := fn.Native; call != nil {
		fn.Native = func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			result, err := runtime.SettleTasks(call(this, args))
			return vm.bridgeResponse(result), err
		}
	}
	if call := fn.NativeFrom; call != nil {
		fn.NativeFrom = func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			result, err := runtime.SettleTasks(call(caller, this, args))
			return vm.bridgeResponse(result), err
		}
	}
	if call := fn.ScopedInvoke; call != nil {
		fn.ScopedInvoke = func(caller any, args []runtime.Value) (runtime.Value, error) {
			result, err := runtime.SettleTasks(call(caller, args))
			return vm.bridgeResponse(result), err
		}
	}
	return fn
}

var responseCallbackKeys = [...]string{
	native.DictKey(runtime.String{Value: "stream"}),
	native.DictKey(runtime.String{Value: "websocket"}),
}

// bridgeResponse bridges into a copy, as a shared handler may return one dict to several requests at once.
func (vm *VM) bridgeResponse(result runtime.Value) runtime.Value {
	response, ok := result.(runtime.Dict)
	if !ok {
		if instance, isObject := result.(*runtime.Instance); isObject {
			return vm.bridgeResponseObject(instance)
		}
		return result
	}
	bridged, copied := response, false
	for _, key := range responseCallbackKeys {
		entry, ok := response.GetEntry(key)
		if !ok {
			continue
		}
		switch fn := entry.Value.(type) {
		case runtime.Function:
			if vm.isolationScope != nil && fn.BridgeOrigin != nil {
				// Bridged again here, as a response built before the request is tied to the program's variables.
				entry.Value = fn.BridgeOrigin
			} else if _, needed := vm.builtinCallable(fn); !needed {
				continue
			}
		case runtime.OverloadedFunction:
			if vm.isolationScope == nil && len(fn.Overloads) > 0 && fn.Overloads[0].ScopedInvoke != nil {
				continue
			}
		case runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.DecoratorTarget:
		default:
			continue
		}
		if !copied {
			bridged, copied = runtime.NewDictHint(response.Len()), true
			response.RangeEntries(func(k string, e runtime.DictEntry) bool {
				bridged.PutEntry(k, e)
				return true
			})
		}
		entry.Value = vm.wrapStatefulNativeValue(entry.Value, false, &visitedContainers{})
		bridged.PutEntry(key, entry)
	}
	return bridged
}

func (vm *VM) bridgeResponseObject(response *runtime.Instance) runtime.Value {
	extra, ok := response.GetField(native.ResponseExtraField)
	if !ok {
		return response
	}
	fields := map[string]runtime.Value{}
	for name, value := range response.Fields() {
		fields[name] = value
	}
	fields[native.ResponseExtraField] = vm.bridgeResponse(extra)
	return runtime.NewInstance(response.Class, fields)
}
