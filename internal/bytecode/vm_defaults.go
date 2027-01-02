package bytecode

import (
	"errors"
	"fmt"
	"strings"

	"geblang/internal/runtime"
)

func isPendingDefault(value runtime.Value) bool {
	_, ok := value.(runtime.PendingDefault)
	return ok
}

// paramMismatchMessage reports the TypeError message when arg violates parameter i's declared type.
func (vm *VM) paramMismatchMessage(function *FunctionInfo, i int, arg runtime.Value, typeParams map[string]bool, inherited map[string]string) (string, bool) {
	var matches bool
	if i < len(function.paramTypeSpecs) && function.paramTypeSpecs[i].raw != "" {
		matches = vm.matchValueToTypeSpecWith(typeParams, inherited, arg, function.paramTypeSpecs[i])
	} else {
		matches = vm.matchValueToTypeStrWith(typeParams, inherited, arg, function.ParamTypes[i])
	}
	if matches || intArgWidens(function, i, arg) || runtime.CanWidenInt(arg, vm.boundIntWiden(function.ParamTypes[i], inherited)) {
		return "", true
	}
	written := function.ParamTypes[i]
	declared := vm.paramMessageType(*function, i, vm.expandTypeAliases(written))
	var boundNames map[string]bool
	suffixType := declared
	if bound, changed := runtime.SubstituteTypeBindings(vm.castTypeRef(declared), inherited, vm.castTypeRef); changed {
		written = bound.String()
		declared = vm.expandTypeAliases(written)
		boundNames = runtime.CanonicalBindingNames(inherited)
		suffixType = declared
		if canonical, _ := runtime.SubstituteTypeBindings(vm.castTypeRef(vm.canonicalUnboundName(vm.expandTypeAliases(function.ParamTypes[i]), inherited)), inherited, vm.castTypeRef); canonical != nil {
			suffixType = canonical.String()
		}
	}
	var suffix string
	if boundNames != nil {
		vm.matchCanonical(func() bool {
			suffix = vm.collectionMismatchSuffixStr(arg, suffixType)
			return true
		})
	} else {
		suffix = vm.collectionMismatchSuffixStr(arg, suffixType)
	}
	gotName := vm.descriptiveRuntimeTypeName(arg)
	if suffix != "" {
		gotName = arg.TypeName()
	}
	declared, gotName = vm.disambiguateParamTypes(written, declared, gotName, suffix, arg, boundNames)
	declared, texts := vm.qualifyBoundMismatch(declared, boundNames, arg, gotName, suffix)
	gotName, suffix = texts[0], texts[1]
	name := vm.displayFunctionName(function.Name)
	if compiledConstructorName(name) {
		name = name[:strings.IndexByte(name, '.')]
	}
	if i < len(function.ParamNames) {
		return fmt.Sprintf("%s expects %s for parameter '%s', got %s%s", name, declared, function.displayParamName(i), gotName, suffix), false
	}
	return fmt.Sprintf("%s expects %s, got %s%s", name, declared, gotName, suffix), false
}

// boundReturnTypeName names a declared return type with its bound type parameters substituted.
func (vm *VM) boundReturnTypeName(raw string, bindings map[string]string) string {
	declared := vm.expandTypeAliases(raw)
	if bound, changed := runtime.SubstituteTypeBindings(vm.castTypeRef(declared), bindings, vm.castTypeRef); changed {
		return vm.expandTypeAliases(bound.String())
	}
	return declared
}

func (vm *VM) argSlotPending(slot int64) (bool, error) {
	value, err := vm.getLocal(slot)
	if err != nil {
		return false, err
	}
	return isPendingDefault(value), nil
}

// storeDefaultArg checks a computed default against its parameter type, as the call-entry check does for supplied arguments.
func (vm *VM) storeDefaultArg(instruction Instruction) error {
	value, err := vm.pop()
	if err != nil {
		return err
	}
	slot, funcIndex, paramIndex := instruction.Operands[0], instruction.Operands[1], int(instruction.Operands[2])
	function := &vm.curMod.Chunk.Functions[funcIndex]
	if paramIndex < len(function.ParamTypes) && function.ParamTypes[paramIndex] != "" {
		var receiver runtime.Value
		if len(function.ParamNames) > 0 && function.ParamNames[0] == "this" {
			if receiver, err = vm.getLocal(function.ParamSlots[0]); err != nil {
				return err
			}
		}
		inherited := mergedTypeBindings(vm.frames[len(vm.frames)-1].typeBindings, vm.receiverTypeBindings(function, receiver))
		if msg, ok := vm.paramMismatchMessage(function, paramIndex, value, function.matchTypeParams, inherited); !ok {
			return vmTypedError{class: "TypeError", message: runtime.DefaultMismatch(msg, vm.castTypeRef(function.ParamTypes[paramIndex]), function.matchTypeParams)}
		}
		if to := paramWidenAt(function, paramIndex); to != "" {
			value, _ = runtime.WidenInt(value, to)
		} else {
			value, _ = vm.widenBoundInt(value, function.ParamTypes[paramIndex], inherited)
		}
	}
	return vm.setLocal(slot, value)
}

// fieldDefaultValue runs a computed field default inline so its frame sits under the instantiation site.
func (vm *VM) fieldDefaultValue(funcIndex int64, instance *runtime.Instance, line int32) (runtime.Value, error) {
	saved := vm.hofCallLine
	vm.hofCallLine = int(line)
	prev := vm.pendingTypeBindings
	// A closure or instanceof T in the default resolves T against the instance being built.
	vm.pendingTypeBindings = vm.instanceBindingsFor(&vm.curMod.Chunk.Functions[funcIndex], instance)
	defer func() { vm.hofCallLine, vm.pendingTypeBindings = saved, prev }()
	return vm.callBytecodeInline(funcIndex, []runtime.Value{instance})
}

func (vm *VM) checkFieldDefault(instruction Instruction) error {
	classInfo := vm.curMod.Chunk.Classes[instruction.Operands[0]]
	value, err := vm.peek()
	if err != nil {
		return err
	}
	instance, err := vm.getLocal(0)
	if err != nil {
		return err
	}
	owner, _ := instance.(*runtime.Instance)
	if msg, ok := vm.checkFieldWrite(owner, classInfo.FieldNames[instruction.Operands[1]], &value); !ok {
		return vmTypedError{class: "TypeError", message: msg}
	}
	return nil
}

// initializeForeignFieldDefaults fills fields declared by an ancestor compiled in another module.
func (vm *VM) initializeForeignFieldDefaults(instance *runtime.Instance, class *runtime.Class, depth int, skipped map[runtime.FieldAt]bool, line int32) error {
	if class.Parent != nil {
		if err := vm.initializeForeignFieldDefaults(instance, class.Parent, depth+1, skipped, line); err != nil {
			return err
		}
	}
	for _, field := range class.Fields {
		if skipped != nil && skipped[runtime.FieldAt{Depth: depth, Name: field.Name}] {
			continue
		}
		value := field.DefaultValue
		initialised := value != nil || field.DefaultFunc != nil
		if field.DefaultFunc != nil {
			saved := vm.hofCallLine
			vm.hofCallLine = int(line)
			computed, err := field.DefaultFunc(vm, instance)
			vm.hofCallLine = saved
			if err != nil {
				return vm.boundaryError(err, int(line))
			}
			value = computed
		} else if value == nil {
			value = runtime.Null{}
		} else {
			value = cloneContainerDefault(value)
		}
		if initialised && len(field.DecoratorMeta) > 0 && vm.moduleLoader != nil {
			transformed, err := vm.moduleLoader.ApplyModuleFieldDecorators(class.Module, class.Name, field.Name, value, vm)
			if err != nil {
				return vm.boundaryError(err, int(line))
			}
			value = transformed
		}
		if !runtime.IsNull(value) {
			if msg, ok := vm.checkFieldWrite(instance, field.Name, &value); !ok {
				return runtime.ClassifiedError{Class: "TypeError", Message: msg}
			}
		}
		instance.SetField(field.Name, value)
	}
	return nil
}

// foreignFieldDefault lets another module's VM compute this module's field default on an exclusive worker.
func (vm *VM) foreignFieldDefault(funcIndex int64) func(caller any, instance *runtime.Instance) (runtime.Value, error) {
	if loader := vm.moduleLoader; loader != nil {
		function := runtime.BytecodeFunction{Module: vm.moduleName, Index: funcIndex}
		owner := vm.curMod.Chunk.Classes[vm.curMod.Chunk.Functions[funcIndex].owner-1].Name
		return func(caller any, instance *runtime.Instance) (runtime.Value, error) {
			invoker, _ := caller.(*VM)
			bound := function
			bound.TypeBindings = instance.BindingsInClass(function.Module, owner)
			return loader.CallModuleFunction(bound, []runtime.Value{instance}, invoker)
		}
	}
	vm.noteEscape()
	return func(caller any, instance *runtime.Instance) (runtime.Value, error) {
		return vm.CallFunctionBound(funcIndex, []runtime.Value{instance}, vm.instanceBindingsFor(&vm.curMod.Chunk.Functions[funcIndex], instance), true)
	}
}

// boundaryError splices this VM's frames onto an error raised on another module's worker.
func (vm *VM) boundaryError(err error, line int) error {
	var thrown vmThrownError
	if errors.As(err, &thrown) {
		return vmThrownError{err: vm.mergeBoundaryFrames(boundaryErrorLine(thrown.err, line), line)}
	}
	var rt *vmRuntimeError
	if errors.As(err, &rt) {
		return vmThrownError{err: vm.mergeBoundaryFrames(boundaryErrorLine(rt.toRuntimeError(), line), line)}
	}
	return err
}

// undefinedGlobalError names a global read before its declaration runs, matching the evaluator.
func (vm *VM) undefinedGlobalError(slot int64) error {
	if names := vm.curMod.Chunk.GlobalNames; int(slot) < len(names) && names[slot] != "" {
		return fmt.Errorf("%q is not declared", names[slot])
	}
	return fmt.Errorf("global is undefined")
}

// ModuleImportError re-raises a module's failed top-level run as a throw with a module frame; nil leaves err as is.
func ModuleImportError(module, path string, err error) error {
	var thrown vmThrownError
	if errors.As(err, &thrown) {
		return vmThrownError{err: runtime.WithModuleFrame(thrown.err, module, path)}
	}
	var rt *vmRuntimeError
	if errors.As(err, &rt) {
		return vmThrownError{err: runtime.WithModuleFrame(rt.toRuntimeError(), module, path)}
	}
	return nil
}
