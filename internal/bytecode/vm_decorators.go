package bytecode

import (
	"errors"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/runtime"
	"slices"
	"sort"
	"strings"
)

func (vm *VM) ensureCallableDecorators() error {
	if vm.decoratorsApplied || vm.applyingDecorators {
		return nil
	}
	return vm.applyCallableDecorators(false)
}

// applyCallableDecorators with deferMembers leaves source-order functions to their OpDecorateFunction site.
func (vm *VM) applyCallableDecorators(deferMembers bool) error {
	defer vm.resumeExpectation(vm.holdExpectation())
	vm.applyingDecorators = true
	defer func() {
		vm.applyingDecorators = false
	}()
	vm.prepareDecoratedFuncMaps()
	if deferMembers {
		vm.markSourceOrderDecorations()
	}
	for index, function := range vm.curMod.Chunk.Functions {
		if function.UpvalueCount > 0 || vm.pendingDecorations[int64(index)] {
			continue
		}
		if err := vm.decorateChunkFunction(int64(index), function); err != nil {
			return err
		}
	}
	vm.decoratorMu.Lock()
	vm.decoratorsApplied = true
	vm.decoratorMu.Unlock()
	return nil
}

// markSourceOrderDecorations defers function and class member decorators to their OpDecorateFunction site.
func (vm *VM) markSourceOrderDecorations() {
	vm.decoratorMu.Lock()
	vm.decoratorSnapshot = nil
	defer vm.decoratorMu.Unlock()
	for index, function := range vm.curMod.Chunk.Functions {
		if !function.SourceOrderDecorated {
			continue
		}
		if vm.pendingDecorations == nil {
			vm.pendingDecorations = map[int64]bool{}
		}
		vm.pendingDecorations[int64(index)] = true
	}
}

// decorateInSourceOrder runs one function's decorators when execution reaches its declaration.
func (vm *VM) decorateInSourceOrder(index int64) error {
	if !vm.pendingDecorations[index] || index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return nil
	}
	vm.decoratorMu.Lock()
	vm.decoratorSnapshot = nil
	delete(vm.pendingDecorations, index)
	vm.decoratorMu.Unlock()
	vm.prepareDecoratedFuncMaps()
	return vm.decorateChunkFunction(index, vm.curMod.Chunk.Functions[index])
}

// LiveFunctionDecoratorState snapshots this VM's current decorator results for a worker sharing its module state.
func (vm *VM) LiveFunctionDecoratorState() FunctionDecoratorState {
	vm.decoratorMu.Lock()
	defer vm.decoratorMu.Unlock()
	if vm.decoratorSnapshot == nil {
		state := vm.FunctionDecoratorState()
		state.applied = true
		vm.decoratorSnapshot = &state
	}
	return *vm.decoratorSnapshot
}

func (vm *VM) prepareDecoratedFuncMaps() {
	vm.decoratorMu.Lock()
	vm.decoratorSnapshot = nil
	defer vm.decoratorMu.Unlock()
	vm.unshareCallMaps()
	// Restore leaves these nil for an undecorated module; lazy decorator application (this path) writes them.
	if vm.decoratedFuncs == nil {
		vm.decoratedFuncs = map[int64]runtime.Value{}
	}
	if vm.methodReceiverFuncs == nil {
		vm.methodReceiverFuncs = map[int64]bool{}
	}
}

func (vm *VM) decorateChunkFunction(index int64, function FunctionInfo) error {
	current, decorated, err := vm.applyCallableDecoratorsForFunction(index, function)
	if err != nil || !decorated {
		return err
	}
	vm.decoratorMu.Lock()
	vm.decoratorSnapshot = nil
	defer vm.decoratorMu.Unlock()
	vm.unshareCallMaps()
	if raw, ok := current.(runtime.BytecodeFunction); ok && raw.Raw && raw.Index == index {
		delete(vm.decoratedFuncs, index)
		return nil
	}
	vm.decoratedFuncs[index] = vm.ownDecoration(vm.boundFunctionValue(index, current))
	return nil
}

func (vm *VM) decorateClass(classIndex int64) error {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return nil
	}
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	vm.decoratorMu.Lock()
	if vm.decoratingClasses == nil {
		vm.decoratingClasses = map[int64]bool{}
	}
	vm.decoratingClasses[classIndex] = true
	vm.decoratorMu.Unlock()
	defer func() {
		vm.decoratorMu.Lock()
		delete(vm.decoratingClasses, classIndex)
		vm.decoratorMu.Unlock()
	}()
	classValue, decorated, err := vm.applyCallableDecoratorsForClass(classIndex, &*classInfo)
	if err != nil || !decorated {
		return err
	}
	vm.decoratorMu.Lock()
	vm.decoratorSnapshot = nil
	vm.unshareCallMaps()
	vm.decoratedClasses[classIndex] = vm.ownDecoration(classValue)
	vm.decoratorMu.Unlock()
	return nil
}

func (vm *VM) applyCallableDecoratorsForClass(index int64, classInfo *ClassInfo) (runtime.Value, bool, error) {
	if len(classInfo.Decorators) == 0 {
		return nil, false, nil
	}
	methodMetadata := vm.classFunctionMetadata(classInfo.Methods, "method", 1)
	staticMetadata := vm.classFunctionMetadata(classInfo.StaticMethods, "staticMethod", 0)
	initial := runtime.BytecodeClass{
		Module:              vm.moduleName,
		Name:                classInfo.Name,
		Doc:                 classInfo.Doc,
		Index:               index,
		Parent:              classInfo.ParentName,
		Fields:              append([]string(nil), classInfo.FieldNames...),
		Interfaces:          append([]string(nil), classInfo.Implements...),
		Decorators:          classInfo.ReflectionDecorators(),
		MethodDecorators:    classInfo.MethodDecorators,
		StaticDecorators:    classInfo.StaticDecorators,
		MethodMetadata:      methodMetadata,
		StaticMetadata:      staticMetadata,
		ConstructorMetadata: vm.constructorFunctionMetadata(classInfo.ConstructorIndices),
		Raw:                 true,
	}
	var current runtime.Value = initial
	decorated := false
	for i := len(classInfo.Decorators) - 1; i >= 0; i-- {
		decorator := classInfo.Decorators[i]
		if decorator.Name == "" {
			continue
		}
		if decoratorHasThunk(decorator) {
			if !vm.decoratorIsCallable(decorator.Name) {
				continue
			}
			resolved, err := vm.resolveDecorator(decorator, vm.moduleName)
			if err != nil {
				return nil, false, vm.decoratorFault(classInfo.DefLine, "decorator @"+decorator.Name+": ", err)
			}
			decorator = resolved
		}
		args, names, err := decoratorCallArguments(current, decorator)
		if err != nil {
			return nil, false, vm.decoratorFault(classInfo.DefLine, "decorator @"+decorator.Name+": ", err)
		}
		result, found, err := vm.callDecorator(decorator.Name, args, names)
		if !found {
			continue
		}
		var bind *decoratorBindError
		if errors.As(err, &bind) {
			return nil, false, vm.decoratorFault(classInfo.DefLine, "decorator @"+decorator.Name+" cannot be called for class "+classInfo.Name+": ", bind.err)
		}
		if err != nil {
			return nil, false, vm.decoratorFault(classInfo.DefLine, "decorator @"+decorator.Name+": ", err)
		}
		result = vm.unbridgedHomeValue(result)
		switch result.(type) {
		case runtime.BytecodeClass, runtime.BytecodeClosure, runtime.Function, runtime.OverloadedFunction, runtime.BytecodeFunction, runtime.DecoratorTarget:
			current = result
			decorated = true
		default:
			return nil, false, vm.decoratorFault(classInfo.DefLine, fmt.Sprintf("decorator @%s must return class or callable, got %s", decorator.Name, result.TypeName()), nil)
		}
	}
	return current, decorated, nil
}

func (vm *VM) applyCallableDecoratorsForFunction(index int64, function FunctionInfo) (runtime.Value, bool, error) {
	if len(function.Decorators) == 0 {
		return nil, false, nil
	}
	return vm.applyFunctionDecorators(function, vm.bytecodeFunctionValue(index, true))
}

func (vm *VM) applyFunctionDecorators(function FunctionInfo, current runtime.Value) (runtime.Value, bool, error) {
	original := current
	decorated := false
	for i := len(function.Decorators) - 1; i >= 0; i-- {
		decorator := function.Decorators[i]
		if decorator.Target != "function" && decorator.Target != "method" && decorator.Target != "staticMethod" {
			continue
		}
		if decorator.Target == "method" {
			if raw, ok := current.(runtime.BytecodeFunction); ok {
				vm.decoratorMu.Lock()
				vm.decoratorSnapshot = nil
				vm.unshareCallMaps()
				vm.methodReceiverFuncs[raw.Index] = true
				vm.decoratorMu.Unlock()
			}
		}
		if decoratorHasThunk(decorator) {
			if !vm.decoratorIsCallable(decorator.Name) {
				continue
			}
			resolved, err := vm.resolveDecorator(decorator, vm.moduleName)
			if err != nil {
				return nil, false, vm.decoratorFault(function.DefLine, "decorator @"+decorator.Name+": ", err)
			}
			decorator = resolved
		}
		args, names, err := decoratorCallArguments(current, decorator)
		if err != nil {
			return nil, false, vm.decoratorFault(function.DefLine, "decorator @"+decorator.Name+": ", err)
		}
		result, found, err := vm.callDecorator(decorator.Name, args, names)
		if !found {
			continue
		}
		var bind *decoratorBindError
		if errors.As(err, &bind) {
			return nil, false, vm.decoratorFault(function.DefLine, "decorator @"+decorator.Name+" cannot be called for "+bareFunctionName(function.Name)+": ", bind.err)
		}
		if err != nil {
			return nil, false, vm.decoratorFault(function.DefLine, "decorator @"+decorator.Name+": ", err)
		}
		result = vm.unbridgedHomeValue(singleNestedCallable(vm.unbridgedHomeValue(result)))
		if closure, ok := result.(runtime.BytecodeClosure); ok && closure.Name == "<closure>" {
			// An anonymous wrapper takes the decorated name, as on the evaluator, so its trace frame is labelled.
			closure.Name = bareFunctionName(function.Name)
			result = closure
		}
		switch result.(type) {
		case runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.Function:
			if !sameBytecodeCallable(result, original) && !vm.decoratorWrapperCompatible(function, decorator.Target, result) {
				return nil, false, vm.decoratorFault(function.DefLine, fmt.Sprintf("decorator @%s returned incompatible wrapper for %s", decorator.Name, bareFunctionName(function.Name)), nil)
			}
			current = result
			decorated = true
		default:
			return nil, false, vm.decoratorFault(function.DefLine, fmt.Sprintf("decorator @%s must return function, got %s", decorator.Name, result.TypeName()), nil)
		}
	}
	return current, decorated, nil
}

// unbridgedHomeValue recovers the bytecode callable a bridge wrapper was made from; an unqualified one is only meaningful in its own module.
func (vm *VM) unbridgedHomeValue(value runtime.Value) runtime.Value {
	fn, ok := value.(runtime.Function)
	if !ok || fn.BridgeOrigin == nil {
		return value
	}
	switch origin := fn.BridgeOrigin.(type) {
	case runtime.BytecodeFunction:
		if origin.Module != "" || vm.moduleName == "" {
			return origin
		}
	case runtime.BytecodeClosure:
		if origin.Module != "" || vm.moduleName == "" {
			return origin
		}
	case runtime.OverloadedFunction:
		if origin.Module != "" || vm.moduleName == "" {
			return origin
		}
	}
	return value
}

// OwnBridgedValue hands back the original of a bridge wrapper around a callable of this VM's own module.
func (vm *VM) OwnBridgedValue(value runtime.Value) runtime.Value {
	fn, ok := value.(runtime.Function)
	if vm == nil || !ok || fn.BridgeOrigin == nil {
		return value
	}
	switch origin := fn.BridgeOrigin.(type) {
	case runtime.BytecodeFunction:
		if origin.Module == vm.moduleName {
			return origin
		}
	case runtime.BytecodeClosure:
		if origin.Module == vm.moduleName {
			return origin
		}
	case runtime.OverloadedFunction:
		if origin.Module == vm.moduleName {
			return origin
		}
	}
	return value
}

func sameBytecodeCallable(a, b runtime.Value) bool {
	switch x := a.(type) {
	case runtime.BytecodeFunction:
		y, ok := b.(runtime.BytecodeFunction)
		return ok && x.Index == y.Index && x.Module == y.Module
	case runtime.BytecodeClosure:
		y, ok := b.(runtime.BytecodeClosure)
		if !ok || x.FunctionIndex != y.FunctionIndex || x.Module != y.Module || x.Identity != y.Identity || len(x.Upvalues) != len(y.Upvalues) {
			return false
		}
		return len(x.Upvalues) == 0 || &x.Upvalues[0] == &y.Upvalues[0]
	}
	return false
}

func (vm *VM) decoratorWrapperCompatible(original FunctionInfo, target string, wrapper runtime.Value) bool {
	originalOffset := int(original.UpvalueCount)
	if target == "method" && len(original.ParamNames) > 0 {
		originalOffset = 1
	}
	origMin, origMax, origVariadic := bytecodeFunctionArityRange(&original, originalOffset)
	wrapMin, wrapMax, wrapVariadic, ok := vm.callableArityRange(wrapper)
	if !ok {
		return false
	}
	if wrapMin > origMin {
		return false
	}
	if origVariadic {
		return wrapVariadic
	}
	return wrapVariadic || wrapMax >= origMax
}

// singleNestedCallable unwraps a named nested function, which the VM binds as a one-member overload set.
func singleNestedCallable(value runtime.Value) runtime.Value {
	if set, ok := value.(runtime.OverloadedFunction); ok && len(set.Callables) == 1 && set.Callables[0] != nil {
		return set.Callables[0]
	}
	return value
}

func (vm *VM) callableArityRange(value runtime.Value) (int, int, bool, bool) {
	switch callable := value.(type) {
	case runtime.Function:
		if callable.BridgeOrigin != nil {
			return vm.callableArityRange(callable.BridgeOrigin)
		}
		if callable.Metadata != nil {
			return metadataArityRange(callable.Metadata.Parameters)
		}
		return astArityRange(callable.Parameters)
	case runtime.BytecodeFunction:
		info, ok := vm.functionInfoIn(callable.Module, callable.Index)
		if !ok {
			return 0, 0, false, false
		}
		min, max, variadic := bytecodeFunctionArityRange(&info, 0)
		return min, max, variadic, true
	case runtime.BytecodeClosure:
		info, ok := vm.functionInfoIn(callable.Module, callable.FunctionIndex)
		if !ok {
			return 0, 0, false, false
		}
		min, max, variadic := bytecodeFunctionArityRange(&info, int(info.UpvalueCount))
		return min, max, variadic, true
	default:
		return 0, 0, false, false
	}
}

// functionInfoIn finds a function declaration in its home chunk, which differs from the current one for a callable from another module.
func (vm *VM) functionInfoIn(module string, index int64) (FunctionInfo, bool) {
	if module != vm.moduleName && vm.moduleLoader != nil {
		info, err := vm.moduleLoader.ModuleFunctionInfo(module, index)
		return info, err == nil
	}
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return FunctionInfo{}, false
	}
	return vm.curMod.Chunk.Functions[index], true
}

func metadataArityRange(params []runtime.ParameterMetadata) (int, int, bool, bool) {
	variadic := len(params) > 0 && params[len(params)-1].Variadic
	min := len(params)
	if variadic {
		min--
	}
	for min > 0 && params[min-1].HasDefault {
		min--
	}
	return min, len(params), variadic, true
}

func astArityRange(params []ast.Parameter) (int, int, bool, bool) {
	variadic := len(params) > 0 && params[len(params)-1].Variadic
	min := len(params)
	if variadic {
		min--
	}
	for min > 0 && params[min-1].Default != nil {
		min--
	}
	return min, len(params), variadic, true
}

func bytecodeFunctionArityRange(function *FunctionInfo, offset int) (int, int, bool) {
	if offset > len(function.ParamNames) {
		offset = len(function.ParamNames)
	}
	max := len(function.ParamNames) - offset
	variadic := function.Variadic && max > 0
	min := max
	if variadic {
		// The variadic slot is always optional; defaults may sit before it.
		min--
	}
	for min > 0 {
		paramIndex := offset + min - 1
		if paramIndex >= len(function.DefaultConstants) || function.DefaultConstants[paramIndex] < 0 {
			break
		}
		min--
	}
	return min, max, variadic
}

// decoratorBindError marks a decorator whose arguments match none of its signatures, as opposed to one that failed while running.
type decoratorBindError struct{ err error }

func (e *decoratorBindError) Error() string { return e.err.Error() }

// callDecorator calls the function a decorator name resolves to (local or `from`-imported); found is false for a metadata-only decorator.
func (vm *VM) callDecorator(name string, args []runtime.Value, names []string) (runtime.Value, bool, error) {
	if indices := vm.decoratorFunctionIndices(name); len(indices) > 0 {
		functionIndex, ordered, err := vm.selectRuntimeNamedFunction(Instruction{}, plainOverload(name), indices, args, names, 0)
		if err != nil {
			return nil, true, &decoratorBindError{err}
		}
		result, err := vm.CallFunctionRaw(functionIndex, ordered)
		return result, true, err
	}
	imported, err := vm.importedDecorator(name)
	if err != nil || imported == nil {
		return nil, err != nil, err
	}
	ordered, err := vm.reorderCallableNamedArgs(Instruction{}, imported, args, names)
	if err != nil {
		return nil, true, &decoratorBindError{err}
	}
	result, err := vm.callCallable(imported, ordered)
	return result, true, err
}

func (vm *VM) decoratorIsCallable(name string) bool {
	if len(vm.decoratorFunctionIndices(name)) > 0 {
		return true
	}
	imported, err := vm.importedDecorator(name)
	return err != nil || imported != nil
}

// importedDecorator resolves a name bound by `from m import f` to m's exported callable, loading m if needed.
func (vm *VM) importedDecorator(name string) (runtime.Value, error) {
	target, ok := vm.curMod.Chunk.FromImports[name]
	if !ok || vm.moduleLoader == nil {
		return nil, nil
	}
	dot := strings.LastIndexByte(target, '.')
	if dot < 0 {
		return nil, nil
	}
	module, err := vm.loadImport(target[:dot], "")
	if err != nil {
		return nil, err
	}
	value, ok := module.ExportedValue(target[dot+1:])
	if !ok || !vm.isCallableValue(value) {
		return nil, nil
	}
	return value, nil
}

func (vm *VM) decoratorFunctionIndices(name string) []int64 {
	// A dotted name would otherwise match a "Class.method" chunk entry; dotted decorators are always metadata.
	if name == "" || strings.IndexByte(name, '.') >= 0 {
		return nil
	}
	var indices []int64
	for index, function := range vm.curMod.Chunk.Functions {
		if function.Name == name {
			indices = append(indices, int64(index))
		}
	}
	return indices
}

func (vm *VM) bytecodeFunctionValue(index int64, raw bool) runtime.BytecodeFunction {
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return runtime.BytecodeFunction{Index: index, Raw: raw}
	}
	return bytecodeFunctionFromInfo(vm.curMod.Chunk.Functions[index], index, vm.moduleName, raw)
}

func bytecodeFunctionFromInfo(info FunctionInfo, index int64, module string, raw bool) runtime.BytecodeFunction {
	return runtime.BytecodeFunction{
		Index:              index,
		Raw:                raw,
		Module:             module,
		Name:               info.Name,
		Doc:                info.Doc,
		TypeParameters:     append([]string(nil), info.TypeParameters...),
		Parameters:         parameterMetadataFromFunctionInfo(info, 0),
		ReturnType:         info.ReturnType,
		DeclaredReturnType: info.reflectedReturnType(),
		Async:              info.Async,
		Variadic:           info.Variadic,
		Decorators:         append([]runtime.DecoratorMetadata(nil), info.Decorators...),
		DefLine:            info.DefLine,
		DefColumn:          info.DefColumn,
	}
}

func decoratorCallArguments(current runtime.Value, decorator runtime.DecoratorMetadata) ([]runtime.Value, []string, error) {
	args := make([]runtime.Value, 0, 1+len(decorator.Args)+len(decorator.NamedArgs))
	names := make([]string, 0, 1+len(decorator.Args)+len(decorator.NamedArgs))
	args = append(args, current)
	names = append(names, "")
	for _, arg := range decorator.Args {
		if err := validateDecoratorArgument(arg); err != nil {
			return nil, nil, err
		}
		args = append(args, arg)
		names = append(names, "")
	}
	namedNames := make([]string, 0, len(decorator.NamedArgs))
	for name := range decorator.NamedArgs {
		namedNames = append(namedNames, name)
	}
	sort.Strings(namedNames)
	for _, name := range namedNames {
		arg := decorator.NamedArgs[name]
		if err := validateDecoratorArgument(arg); err != nil {
			return nil, nil, err
		}
		args = append(args, arg)
		names = append(names, name)
	}
	return args, names, nil
}

func validateDecoratorArgument(value runtime.Value) error {
	if value == nil {
		return nil
	}
	if errValue, ok := value.(runtime.Error); ok {
		return fmt.Errorf("%s", errValue.Message)
	}
	return nil
}

// fieldBarrier runs a field's write-barrier decorators in the module whose class declares the field, whichever module performs the assignment.
func (vm *VM) fieldBarrier(instruction Instruction, instance *runtime.Instance, name string, value runtime.Value) (runtime.Value, error) {
	if instance.Class == nil {
		return value, nil
	}
	if instance.Class.Module != vm.moduleName {
		if vm.moduleLoader == nil {
			return value, nil
		}
		return vm.moduleLoader.ApplyModuleFieldDecorators(instance.Class.Module, instance.Class.Name, name, value, vm)
	}
	free, cached := vm.fieldDecoratorFree[instance.Class.Name]
	if cached && free {
		return value, nil
	}
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		return value, nil
	}
	if !cached {
		free = vm.chainHasNoFieldDecorators(&*classInfo)
		if vm.fieldDecoratorFree == nil {
			vm.fieldDecoratorFree = make(map[string]bool, 8)
		}
		vm.fieldDecoratorFree[instance.Class.Name] = free
		if free {
			return value, nil
		}
	}
	return vm.applyInheritedFieldDecorators(instruction, &*classInfo, name, value)
}

// chainHasNoFieldDecorators is false when any class up the chain might decorate a field, including a parent in another module.
func (vm *VM) chainHasNoFieldDecorators(classInfo *ClassInfo) bool {
	for ci := classInfo; ; {
		for _, decorators := range ci.FieldDecorators {
			if len(decorators) > 0 {
				return false
			}
		}
		if ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(vm.curMod.Chunk.Classes) {
			ci = &vm.curMod.Chunk.Classes[ci.ParentIndex]
			continue
		}
		_, _, crossModule := splitQualifiedClassName(ci.ParentName)
		return !crossModule
	}
}

// applyInheritedFieldDecorators finds the nearest class in the chain declaring the field, crossing into a parent's module when the chain leaves this chunk.
func (vm *VM) applyInheritedFieldDecorators(instruction Instruction, classInfo *ClassInfo, name string, value runtime.Value) (runtime.Value, error) {
	for ci := classInfo; ; {
		if declaresField(ci, name) {
			return vm.applyFieldDecorators(instruction, ci, name, value)
		}
		if ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(vm.curMod.Chunk.Classes) {
			ci = &vm.curMod.Chunk.Classes[ci.ParentIndex]
			continue
		}
		if module, parent, ok := splitQualifiedClassName(ci.ParentName); ok && vm.moduleLoader != nil {
			return vm.moduleLoader.ApplyModuleFieldDecorators(module, parent, name, value, vm)
		}
		return value, nil
	}
}

// ApplyFieldDecoratorsForClass runs the write barrier for a field assigned on an instance of the class at classIndex, from another module.
func (vm *VM) ApplyFieldDecoratorsForClass(classIndex int64, name string, value runtime.Value) (runtime.Value, error) {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return value, nil
	}
	return vm.applyInheritedFieldDecorators(Instruction{}, &vm.curMod.Chunk.Classes[classIndex], name, value)
}

// fieldBarrierError marks a field decorator failure raised from a nested call, like a write barrier's.
type fieldBarrierError struct{ err error }

func (e fieldBarrierError) Error() string { return e.err.Error() }

func (e fieldBarrierError) Unwrap() error { return e.err }

func fieldHasInitialiser(classInfo *ClassInfo, i int) bool {
	return (i < len(classInfo.FieldDefaultFuncs) && classInfo.FieldDefaultFuncs[i] >= 0) || (i < len(classInfo.FieldDefaults) && classInfo.FieldDefaults[i] >= 0)
}

// declaresField reports whether the class body itself declares the instance or static field.
func declaresField(classInfo *ClassInfo, name string) bool {
	if i := slices.Index(classInfo.FieldNames, name); i >= 0 && int64(i) < classInfo.OwnFieldCount {
		return true
	}
	_, static := classInfo.StaticValues[name]
	return static
}

// fieldDecoratorsOf is the decorators of classInfo's instance or static field name.
func fieldDecoratorsOf(classInfo *ClassInfo, name string) []runtime.DecoratorMetadata {
	for i, fname := range classInfo.FieldNames {
		if fname == name {
			if i < len(classInfo.FieldDecorators) {
				return classInfo.FieldDecorators[i]
			}
			return nil
		}
	}
	return classInfo.StaticFieldDecorators[name]
}

func (vm *VM) applyFieldDecorators(instruction Instruction, classInfo *ClassInfo, name string, value runtime.Value) (runtime.Value, error) {
	decorators := fieldDecoratorsOf(classInfo, name)
	if len(decorators) == 0 {
		return value, nil
	}
	for i := len(decorators) - 1; i >= 0; i-- {
		dec := decorators[i]
		if dec.Name == "" {
			continue
		}
		if decoratorHasThunk(dec) {
			if !vm.decoratorIsCallable(dec.Name) {
				continue
			}
			resolved, err := vm.resolveDecorator(dec, vm.moduleName)
			if err != nil {
				return nil, err
			}
			dec = resolved
		}
		callArgs := make([]runtime.Value, 0, len(dec.Args)+1)
		callArgs = append(callArgs, dec.Args...)
		callArgs = append(callArgs, value)
		indices := vm.decoratorFunctionIndices(dec.Name)
		if len(indices) == 0 {
			imported, err := vm.importedDecorator(dec.Name)
			if err != nil {
				return nil, err
			}
			if imported == nil {
				continue
			}
			result, err := vm.callCallable(imported, callArgs)
			if err != nil {
				return nil, err
			}
			value = vm.unbridgedHomeValue(result)
			continue
		}
		var callee runtime.Value = vm.bytecodeFunctionValue(indices[0], true)
		if len(indices) > 1 {
			callee = vm.overloadedValue(indices)
		}
		result, err := vm.callCallable(callee, callArgs)
		if err != nil {
			return nil, err
		}
		value = vm.unbridgedHomeValue(result)
	}
	return value, nil
}

// decoratorFault raises a decorator failure at the decorated declaration, keeping the cause's error class.
func (vm *VM) decoratorFault(line int64, message string, cause error) error {
	if isExitError(cause) {
		return cause
	}
	class := "RuntimeError"
	if cause != nil {
		detail := cause.Error()
		var thrown vmThrownError
		var fault *vmRuntimeError
		switch {
		case errors.As(cause, &thrown):
			class, detail = thrown.err.Class, thrown.err.Message
		case errors.As(cause, &fault):
			detail = fault.message
		}
		message += detail
	}
	return vm.typedFault(Instruction{Line: int32(line)}, class, message)
}

func bareFunctionName(name string) string {
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		return name[dot+1:]
	}
	return name
}

func snapshotDecoratingClasses(classes map[int64]bool) map[int64]bool {
	if len(classes) == 0 {
		return nil
	}
	return copyBoolMap(classes)
}
