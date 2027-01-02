package bytecode

import (
	"sync/atomic"
	"unsafe"

	"geblang/internal/runtime"
)

const keyedArguments = 6

// overloadSite is a call of an imported overloaded function.
type overloadSite struct {
	set   runtime.OverloadedFunction
	last  atomic.Pointer[overloadChoice]
	never atomic.Bool // the choice may depend on more than the argument types
}

// overloadChoice is the form that one call ran last, for these argument types.
type overloadChoice struct {
	argc  int
	types [keyedArguments]unsafe.Pointer
	index int64
}

// overloadedExport returns the named export when it is a set of functions of one module.
func (vm *VM) overloadedExport(module *runtime.Module, nameIndex int64) *overloadSite {
	if module.Env != nil || vm.moduleLoader == nil || nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
		return nil
	}
	name, ok := vm.constantValue(nameIndex).(runtime.String)
	if !ok || name.Value == "__invoke" {
		return nil
	}
	if _, variable := module.Vars[name.Value]; variable {
		return nil
	}
	exported, _ := module.ExportedValue(name.Value)
	set, ok := exported.(runtime.OverloadedFunction)
	if !ok || set.DirectCall || len(set.Callables) > 0 || len(set.TypeArguments) > 0 || len(set.Indices) < 2 {
		return nil
	}
	return &overloadSite{set: set}
}

var nullType byte

// overloadKey identifies what a choice between overloads sees of an argument; a collection counts only as a container.
func overloadKey(value runtime.VMValue) unsafe.Pointer {
	if value.IsNull() {
		return unsafe.Pointer(&nullType)
	}
	return containerType(value)
}

func (vm *VM) callOverloaded(site *callSite, known *overloadSite, d int, literals bool, args []runtime.VMValue) (runtime.VMValue, bool) {
	if literals || known.never.Load() || len(args) > keyedArguments || vm.pendingReturn.name != 0 || vm.pendingCallTypeArgs != nil {
		return runtime.VMValueNull, false
	}
	var types [keyedArguments]unsafe.Pointer
	for i, arg := range args {
		if types[i] = overloadKey(arg); types[i] == nil {
			return runtime.VMValueNull, false
		}
	}
	choice := known.last.Load()
	if choice == nil || choice.argc != len(args) || choice.types != types {
		member := vm.member(known.set.Module)
		if member == nil {
			return runtime.VMValueNull, false
		}
		index, ok := member.vm.chooseOverload(known, args)
		if !ok {
			return runtime.VMValueNull, false
		}
		choice = &overloadChoice{argc: len(args), types: types, index: index}
		known.last.Store(choice)
	}
	return vm.callReached(site, known.set.Module, choice.index, d, false, args)
}

// chooseOverload picks the form for args when every later call with the same types gets the same one, unless the form itself refuses it.
func (vm *VM) chooseOverload(known *overloadSite, args []runtime.VMValue) (int64, bool) {
	values := make([]runtime.Value, len(args))
	for i, arg := range args {
		values[i] = arg.ToValue()
	}
	index, err := vm.selectRuntimeFunctionLiterals(Instruction{}, plainOverload(known.set.Name), known.set.Indices, values, 0, nil, nil)
	if err != nil {
		return 0, false
	}
	winner := &vm.curMod.Chunk.Functions[index]
	for i, arg := range args {
		if !isCollection(arg) {
			continue
		}
		for _, other := range known.set.Indices {
			form := &vm.curMod.Chunk.Functions[other]
			least, most, variadic := bytecodeFunctionArityRange(form, 0)
			if variadic {
				known.never.Store(true)
				return 0, false
			}
			if len(args) < least || len(args) > most || form.ParamTypes[i] == winner.ParamTypes[i] {
				continue
			}
			if spec := vm.typeSpec(form.ParamTypes[i]); specHasCollection(spec) || vm.matchVMValueToTypeSpecWith(nil, nil, arg, spec) {
				known.never.Store(true)
				return 0, false
			}
		}
	}
	return index, true
}
