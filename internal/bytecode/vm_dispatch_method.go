package bytecode

import (
	"errors"
	"fmt"
	argbinding "geblang/internal/binding"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"slices"
	"strings"
)

func (vm *VM) methodCallSpread(instruction Instruction, ip int) (int, error) {
	defer func() { vm.pendingCallTypeArgs = nil }()
	if len(instruction.Operands) < 2 {
		return 0, vm.fatalError(instruction, "method-call-spread instruction has invalid operands")
	}
	argc := int(instruction.Operands[1])
	if len(instruction.Operands) != 2+argc {
		return 0, vm.runtimeError(instruction, "method-call-spread argument metadata mismatch")
	}
	name, err := vm.constantStringAt(instruction, instruction.Operands[0], "method name constant must be string")
	if err != nil {
		return 0, err
	}
	literals := vm.takeLiterals()
	if next, err, ran := vm.plannedSpreadCall(instruction, ip, name, argc, literals); ran {
		return next, err
	}
	listOnly := false
	if base := len(vm.stack) - argc - 1; base >= 0 {
		listOnly = vm.takesListSpreadOnly(vm.stack[base].ToValue(), name)
	}
	args, names, fromSpread, hasNamed, err := vm.collectSpreadCallArgs(instruction, instruction.Operands[2:], !listOnly)
	if err != nil {
		return 0, err
	}
	if literals != nil {
		if class, ok := vm.stack[len(vm.stack)-1].ToValue().(runtime.BytecodeClass); ok && class.Module == vm.moduleName {
			if classInfo, ok := vm.classInfo(class.Name); ok {
				vm.widenLiteralsForReturn(classInfo, name, true, args, names, fromSpread, literals, vm.returnSiteOf(instruction))
			}
		}
	}
	if vm.curMod.expecting.has(instruction.Operands[0]) {
		receiver := vm.stack[len(vm.stack)-1]
		vm.truncateStack(len(vm.stack) - 1)
		if next, err, ran := vm.callWeighingReturn(instruction, ip, receiver.Boxed, name, args, names, fromSpread, nil); ran {
			return next, err
		}
		vm.stack = append(vm.stack, receiver)
	}
	if hasNamed && listOnly {
		return 0, vm.runtimeError(instruction, "%s", runtime.NamedArgsUnsupported)
	}
	if hasNamed {
		if set, ok := vm.spreadOverloadSet(name); ok && (set.DirectCall || len(vm.pendingCallTypeArgs) == 0) {
			if _, perr := vm.pop(); perr != nil {
				return 0, vm.callPropagate(instruction, perr)
			}
			if set.DirectCall {
				return vm.callOverloadSet(instruction, ip, set, args, names, vm.pendingCallTypeArgs, fromSpread, nil)
			}
			vm.pendingReturn = vm.returnSiteOf(instruction)
			result, cerr := vm.callOverloadedSpread(set, args, names, fromSpread)
			vm.pendingReturn = returnSite{}
			if cerr != nil {
				return vm.propagateModuleError(instruction, ip, cerr)
			}
			vm.push(result)
			return ip, nil
		}
	}
	if !hasNamed {
		for _, a := range args {
			vm.push(a)
		}
		rebuilt := Instruction{
			Op:       OpMethodCall,
			Operands: []int64{instruction.Operands[0], int64(len(args))},
			Line:     instruction.Line,
			Column:   instruction.Column,
		}
		return vm.methodCall(rebuilt, ip)
	}
	receiver, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if fn, ok := receiver.(runtime.Function); ok && (fn.NativeKey != "" || fn.PrimitiveMethod != "") && name == "__invoke" {
		for i, f := range fromSpread {
			if f && names[i] != "" {
				return 0, vm.runtimeError(instruction, "spread argument must be a list")
			}
		}
	}
	if slices.Contains(fromSpread, true) {
		call := newOverloadSearch(name, args, names, fromSpread, vm.pendingCallTypeArgs)
		if handled, err := vm.searchOverloads(instruction, receiver, call); err != nil {
			return 0, err
		} else if handled {
			if next, err, ran := vm.runSearched(instruction, ip, call); ran {
				return next, err
			}
			args, names = call.args, call.names
		} else if paramNames, perr := vm.receiverParamNames(instruction, receiver, name); perr == nil {
			args, names = dropUnknownSpreadNames(args, names, fromSpread, paramNames)
		}
	}
	return vm.dispatchNamedCallSite(instruction, ip, receiver, name, args, names)
}

// takesListSpreadOnly reports a method call on a built-in receiver, whose native methods take list spread only, like native module functions.
func (vm *VM) takesListSpreadOnly(receiver runtime.Value, name string) bool {
	switch r := receiver.(type) {
	case runtime.EnumVariant:
		_, user := vm.resolveEnumMethod(r.Enum, strings.ToLower(name))
		return !user
	case runtime.Bool, runtime.Int, runtime.SmallInt, runtime.Decimal, runtime.Float,
		runtime.String, *runtime.StringAccumulator, runtime.Bytes, *runtime.List, runtime.Dict,
		runtime.Set, runtime.Range, *runtime.Generator, runtime.NativeObject, *runtime.Task,
		*runtime.EnumDef, runtime.Type, runtime.Error,
		runtime.DateTimeInstant, runtime.DateTimeDuration, runtime.DateTimeZone, runtime.URLValue,
		runtime.HTTPHeaders, runtime.HTTPCookie, runtime.TemplateValue, runtime.TemplateEngine,
		runtime.ErrorStackFrame, runtime.ErrorStackTrace, *runtime.NDArray, *runtime.Distribution,
		*runtime.HtmlNode, *runtime.Complex, *runtime.DataFrame, *runtime.DFSeries,
		*runtime.DFExpr, *runtime.DFGroupBy:
		return true
	case *runtime.Instance:
		return vm.inheritsBuiltinErrorMethod(r, name)
	}
	return false
}

// inheritsBuiltinErrorMethod reports a built-in error method that no user class in the instance's chain overrides.
func (vm *VM) inheritsBuiltinErrorMethod(instance *runtime.Instance, name string) bool {
	if instance == nil || instance.Err == nil || instance.Class == nil || !native.IsErrorMethod(name) {
		return false
	}
	if instance.Class.Module == vm.moduleName {
		info, ok := vm.classInfo(instance.Class.Name)
		return ok && vm.inheritsBuiltinErrorMethodIn(info, instance, name)
	}
	if vm.moduleLoader == nil {
		return false
	}
	if _, ok := vm.moduleLoader.ClassValueInModule(instance.Class.Module, instance.Class.Name); !ok {
		return false
	}
	_, _, overridden := vm.moduleLoader.MethodFirstOverload(instance.Class.Module, instance.Class.Name, name)
	return !overridden
}

func (vm *VM) inheritsBuiltinErrorMethodIn(info *ClassInfo, instance *runtime.Instance, name string) bool {
	return instance.Err != nil && native.IsErrorMethod(name) && !vm.crossModuleChainHasMethod(vm.curMod.Chunk, *info, strings.ToLower(name))
}

// orderNamedByParamNames places named/positional args into declared
// parameter order; trailing unfilled slots are trimmed so the callee's
// declared defaults engage, middle holes are an error.
func orderNamedByParamNames(fnName string, args []runtime.Value, names []string, paramNames []string) ([]runtime.Value, error) {
	// This path has no default metadata (reflect targets and native
	// wrappers carry names only), so every slot is treated as
	// defaultable for ordering; trailing holes are trimmed for the
	// downstream default fill and middle holes are rejected here -
	// the documented defaults-must-trail contract for this dispatch
	// shape.
	sig := argbinding.Signature{
		FuncName:   fnName,
		ParamNames: paramNames,
		HasDefault: make([]bool, len(paramNames)),
	}
	for i := range sig.HasDefault {
		sig.HasDefault[i] = true
	}
	bargs := make([]argbinding.Arg, len(args))
	for i, name := range names {
		bargs[i].Name = name
	}
	result, err := argbinding.Order(sig, bargs)
	if err != nil {
		return nil, err
	}
	ordered := make([]runtime.Value, len(result.Slots))
	filled := make([]bool, len(result.Slots))
	for i, slot := range result.Slots {
		if slot != argbinding.DefaultSlot {
			ordered[i] = args[slot]
			filled[i] = true
		}
	}
	end := len(ordered)
	for end > 0 && !filled[end-1] {
		end--
	}
	for i := 0; i < end; i++ {
		if !filled[i] {
			return nil, fmt.Errorf("%s missing argument %s", fnName, paramNames[i])
		}
	}
	return ordered[:end], nil
}

// receiverParamNames returns a callable receiver's parameter names
// (sans receiver slot) so dict spread can drop unknown keys before
// named dispatch.
// spreadOverloadSet is the overload set a spread call targets: an overloaded function value or a module's overloaded export.
func (vm *VM) spreadOverloadSet(name string) (runtime.OverloadedFunction, bool) {
	receiver, err := vm.peek()
	if err != nil {
		return runtime.OverloadedFunction{}, false
	}
	var set runtime.OverloadedFunction
	switch r := receiver.(type) {
	case runtime.OverloadedFunction:
		if name != "__invoke" {
			return set, false
		}
		set = r
	case *runtime.Module:
		value, _ := r.ExportedValue(name)
		exported, ok := value.(runtime.OverloadedFunction)
		if !ok {
			return set, false
		}
		set = exported
	default:
		return set, false
	}
	return set, len(set.Callables) == 0 && len(set.Indices) > 0
}

func (vm *VM) receiverParamNames(instruction Instruction, receiver runtime.Value, methodName string) ([]string, error) {
	switch r := receiver.(type) {
	case runtime.DecoratorTarget:
		// Reflect targets carry the declared parameter metadata directly.
		if r.Function != nil && len(r.Function.Parameters) > 0 {
			names := make([]string, 0, len(r.Function.Parameters))
			for _, p := range r.Function.Parameters {
				names = append(names, p.Name)
			}
			return names, nil
		}
		if r.Callable != nil {
			return vm.receiverParamNames(instruction, r.Callable, methodName)
		}
	case *runtime.Instance:
		if r.Class == nil {
			return nil, vm.runtimeError(instruction, "cannot use dict spread with a cross-module method")
		}
		if r.Class.Module != vm.moduleName {
			if vm.moduleLoader == nil {
				return nil, vm.runtimeError(instruction, "cannot use dict spread with a cross-module method")
			}
			names, err := vm.moduleLoader.ModuleMethodParamNames(r.Class.Module, r.Class.Name, methodName)
			if err != nil {
				return nil, vm.callPropagate(instruction, err)
			}
			return names, nil
		}
		classInfo, ok := vm.classInfo(r.Class.Name)
		if !ok {
			return nil, vm.runtimeError(instruction, "unknown class %s", r.Class.Name)
		}
		indices, ok := vm.lookupMethod(classInfo, methodName)
		if !ok {
			if module, parentClass, mok := vm.crossModuleBoundary(classInfo); mok && vm.moduleLoader != nil {
				names, err := vm.moduleLoader.ModuleMethodParamNames(module, parentClass, methodName)
				if err != nil {
					return nil, vm.callPropagate(instruction, err)
				}
				return names, nil
			}
		}
		if !ok || len(indices) != 1 {
			return nil, vm.runtimeError(instruction, "cannot use dict spread with method %s.%s", r.Class.Name, methodName)
		}
		fn := vm.curMod.Chunk.Functions[indices[0]]
		if len(fn.ParamNames) > 0 {
			return fn.ParamNames[1:], nil
		}
		return nil, nil
	case runtime.EnumVariant:
		if method, ok := vm.resolveEnumMethod(r.Enum, strings.ToLower(methodName)); ok && len(method.indices) == 1 {
			var names []string
			if method.module == vm.moduleName {
				names = vm.curMod.Chunk.Functions[method.indices[0]].ParamNames
			} else if vm.moduleLoader != nil {
				var err error
				if names, err = vm.moduleLoader.ModuleFunctionParamNames(method.module, method.indices[0]); err != nil {
					return nil, vm.callPropagate(instruction, err)
				}
			}
			if len(names) > 0 {
				return names[1:], nil
			}
		}
	case runtime.BytecodeFunction:
		if r.Module != vm.moduleName {
			if vm.moduleLoader == nil {
				return nil, vm.runtimeError(instruction, "cannot use dict spread with a cross-module function value")
			}
			names, err := vm.moduleLoader.ModuleFunctionParamNames(r.Module, r.Index)
			if err != nil {
				return nil, vm.callPropagate(instruction, err)
			}
			return names, nil
		}
		if int(r.Index) >= len(vm.curMod.Chunk.Functions) {
			return nil, vm.runtimeError(instruction, "function index out of range")
		}
		return vm.curMod.Chunk.Functions[r.Index].ParamNames, nil
	case runtime.BytecodeClosure:
		if r.Module != vm.moduleName {
			if vm.moduleLoader == nil {
				return nil, vm.runtimeError(instruction, "cannot use dict spread with a cross-module closure")
			}
			names, err := vm.moduleLoader.ModuleFunctionParamNames(r.Module, r.FunctionIndex)
			if err != nil {
				return nil, vm.callPropagate(instruction, err)
			}
			return names[min(len(r.Upvalues), len(names)):], nil
		}
		if int(r.FunctionIndex) >= len(vm.curMod.Chunk.Functions) {
			return nil, vm.runtimeError(instruction, "closure function index out of range")
		}
		fn := vm.curMod.Chunk.Functions[r.FunctionIndex]
		offset := int(fn.UpvalueCount)
		if offset > len(fn.ParamNames) {
			offset = len(fn.ParamNames)
		}
		return fn.ParamNames[offset:], nil
	case runtime.Function:
		names := make([]string, 0, len(r.Parameters))
		for _, p := range r.Parameters {
			if p.Name != nil {
				names = append(names, p.Name.Value)
			}
		}
		if len(names) == 0 && r.Metadata != nil {
			for _, p := range r.Metadata.Parameters {
				names = append(names, p.Name)
			}
		}
		if len(names) > 0 {
			return names, nil
		}
	case *runtime.Module:
		exported, _ := r.ExportedValue(methodName)
		if fn, ok := exported.(runtime.BytecodeFunction); ok && vm.moduleLoader != nil {
			names, err := vm.moduleLoader.ModuleFunctionParamNames(fn.Module, fn.Index)
			if err != nil {
				return nil, vm.callPropagate(instruction, err)
			}
			return names, nil
		}
		if class, ok := exported.(runtime.BytecodeClass); ok && vm.moduleLoader != nil {
			names, err := vm.moduleLoader.ModuleConstructorParamNames(class.Module, class.Name)
			if err != nil {
				return nil, vm.callPropagate(instruction, err)
			}
			return names, nil
		}
	case runtime.BytecodeClass:
		if methodName == "__invoke" && (r.Module == vm.moduleName || vm.moduleLoader == nil) {
			return vm.curMod.Chunk.ConstructorParamNames(r.Name)
		}
		if methodName == "__invoke" {
			names, err := vm.moduleLoader.ModuleConstructorParamNames(r.Module, r.Name)
			if err != nil {
				return nil, vm.callPropagate(instruction, err)
			}
			return names, nil
		}
	}
	return nil, vm.runtimeError(instruction, "dict spread is not supported for this callable")
}

// callDeferredValueMethod dispatches a deferred method call on a non-instance receiver (list/dict HOFs, native objects, string search, primitive methods), mirroring the non-instance tail of methodCall.
func (vm *VM) callDeferredValueMethod(instruction Instruction, receiver runtime.Value, name string, args []runtime.Value) (runtime.Value, error) {
	if result, handled, err := vm.deepCopyMethod(receiver, name, args); handled {
		return result, err
	}
	if list, ok := receiver.(*runtime.List); ok {
		if result, handled, err := vm.listHigherOrderMethod(instruction, list, name, args); handled {
			return result, err
		}
	}
	if dict, ok := receiver.(runtime.Dict); ok {
		if result, handled, err := vm.dictCollectionsMethod(dict, name, args); handled {
			return result, err
		}
	}
	if set, ok := receiver.(runtime.Set); ok {
		if result, handled, err := native.ExtendedMethod(set, name, args, vm.extendedCallback()); handled {
			return result, err
		}
	}
	if nativeObject, ok := receiver.(runtime.NativeObject); ok {
		return vm.nativeObjectMethod(nativeObject, name, args)
	}
	if str, ok := receiver.(runtime.String); ok {
		if handled, result, err := vm.stringSearchMethod(str, name, args); handled {
			return result, err
		}
	}
	if errValue, ok := receiver.(runtime.Error); ok {
		return native.ErrorMethod(errValue, name, args)
	}
	if instance, ok := receiver.(*runtime.Instance); ok && vm.inheritsBuiltinErrorMethod(instance, name) {
		value, _, err := native.ErrorInstanceMethod(instance, name, args)
		return value, err
	}
	return vm.primitiveMethod(receiver, name, args)
}

// callResolvedMethod skips classInfo/methodLookup/overload-selection
// when the compiler proved the receiver's class statically.
func (vm *VM) callResolvedMethod(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) != 2 {
		return 0, vm.fatalError(instruction, "resolved method call has invalid operands")
	}
	functionIndex := instruction.Operands[0]
	argc := int(instruction.Operands[1])
	if functionIndex < 0 || int(functionIndex) >= len(vm.curMod.Chunk.Functions) {
		return 0, vm.runtimeError(instruction, "function index out of range")
	}
	n := len(vm.stack)
	if argc+1 > n {
		return 0, vm.fatalError(instruction, "stack underflow")
	}
	base := n - argc - 1
	vm.pendingLiteralArgs = nil
	function := &vm.curMod.Chunk.Functions[functionIndex]
	if (function.IsGenerator && !vm.generatorExecution) || (function.Async && !vm.syncMode) {
		callArgs := make([]runtime.Value, argc+1)
		for i := 0; i <= argc; i++ {
			callArgs[i] = vm.stack[base+i].ToValue()
		}
		vm.truncateStack(base)
		if task, ok := vm.startAsyncMethod(functionIndex, callArgs); ok {
			vm.push(task)
		} else {
			vm.push(vm.lazyGenerator(functionIndex, callArgs))
		}
		return ip, nil
	}
	// Fast path: skip the per-arg ToValue() conversion when
	// startFunctionVMValue can take VMValues directly. Receiver +
	// argc must match the callee's full param count, and we must
	// be able to recover the *Instance receiver from a boxed slot
	// (the only kind the wrapper sets).
	if !function.Variadic && argc+1 == len(function.ParamSlots) {
		receiverSlot := vm.stack[base]
		if receiverSlot.Kind == runtime.VMKindBoxed {
			if instance, ok := receiverSlot.Boxed.(*runtime.Instance); ok {
				if next, ok := vm.enterLeanMethod(function, instance, base, ip, instruction.Line); ok {
					return next, nil
				}
				stackArgs := vm.stack[base : base+argc+1]
				vm.stack = vm.stack[:base]
				depth := len(vm.frames)
				nextIP, err := vm.startStackArgs(instruction, ip, function, stackArgs)
				if err != nil || len(vm.frames) <= depth {
					return nextIP, err
				}
				vm.inheritTypeBindings(vm.instanceBindingsFor(function, instance))
				return nextIP, nil
			}
		}
	}
	callArgs := make([]runtime.Value, argc+1)
	for i := 0; i <= argc; i++ {
		callArgs[i] = vm.stack[base+i].ToValue()
	}
	vm.truncateStack(base)
	instance, ok := callArgs[0].(*runtime.Instance)
	if _, isNull := callArgs[0].(runtime.Null); isNull {
		vm.pendingCallTypeArgs = nil
		name := function.Name
		if dot := strings.LastIndex(name, "."); dot >= 0 {
			name = name[dot+1:]
		}
		return vm.throwTyped(instruction, ip, "RuntimeError", native.NullReceiverError(name).Error())
	}
	if !ok {
		return 0, vm.runtimeError(instruction, "resolved method receiver is not an instance, got %s", callArgs[0].TypeName())
	}
	depth := len(vm.frames)
	nextIP, err := vm.startPrevalidatedFunction(instruction, ip, function, callArgs, nil)
	if err != nil {
		return 0, err
	}
	if len(vm.frames) > depth {
		vm.inheritTypeBindings(vm.instanceBindingsFor(function, instance))
	}
	return nextIP, nil
}

// callGuardedMethod enters the compile-time method when the receiver's class is exactly the one it was resolved on; any other receiver takes the OpMethodCall path.
func (vm *VM) callGuardedMethod(instruction *Instruction, ip int) (int, error) {
	ops := instruction.Operands
	argc := int(ops[1])
	base := len(vm.stack) - argc - 1
	if base >= 0 && vm.decoratorsApplied && vm.pendingCallTypeArgs == nil && vm.stack[base].Kind == runtime.VMKindBoxed {
		if instance, ok := vm.stack[base].Boxed.(*runtime.Instance); ok && instance.Class != nil && vm.guardedClassMatches(instance.Class, ops[2], ip) {
			vm.pendingLiteralArgs = nil
			function := &vm.curMod.Chunk.Functions[ops[3]]
			if next, ok := vm.enterLeanMethod(function, instance, base, ip, instruction.Line); ok {
				return next, nil
			}
			stackArgs := vm.stack[base:]
			vm.stack = vm.stack[:base]
			depth := len(vm.frames)
			nextIP, err := vm.startStackArgs(*instruction, ip, function, stackArgs)
			if err != nil || len(vm.frames) <= depth {
				return nextIP, err
			}
			vm.inheritTypeBindings(vm.instanceBindingsFor(function, instance))
			return nextIP, nil
		}
	}
	vm.callSiteLine = int(instruction.Line)
	nextIP, err := vm.methodCall(Instruction{Op: OpMethodCall, Operands: ops[:2], Line: instruction.Line, Column: instruction.Column}, ip)
	vm.callSiteLine = 0
	return nextIP, err
}

// propagateCallbackError surfaces an error from a native method that ran a
// Geblang callback (e.g. dataframe.filterFn): a typed error is re-thrown, an
// already-formed VM error keeps its thrown class/message and frames, and a plain
// error is rendered. Re-rendering a formed error would double its prefix.
func (vm *VM) propagateCallbackError(instruction Instruction, ip int, err error) (int, error) {
	if typed, ok := asVMTypedError(err); ok {
		return vm.throwTypedError(instruction, ip, typed)
	}
	var bridged bridgedCallError
	var rtErr *vmRuntimeError
	var wrErr *wrappedError
	if !errors.As(err, &bridged) && (errors.As(err, &rtErr) || errors.As(err, &wrErr)) {
		return 0, err
	}
	return 0, vm.callPropagate(instruction, err)
}

// propagateDecoratedCallbackError re-renders a decorated callable's throw so the anonymous wrapper frame carries the decorated function's name and the caller's line + frames stitch on, matching the evaluator. Non-throw faults fall back to propagateCallbackError.
func (vm *VM) propagateDecoratedCallbackError(instruction Instruction, ip int, err error, decoratedName string) (int, error) {
	fault, ok := boundaryFaultToError(err)
	if !ok {
		return vm.propagateCallbackError(instruction, ip, err)
	}
	vm.restampDecoratedFrames(&fault, decoratedName)
	merged := vm.mergeBoundaryFrames(fault, int(instruction.Line))
	vm.pendingThrow = &merged
	return vm.jumpToExceptionHandler(instruction, ip)
}

// propagateDecoratedClassError stitches the caller's line + frames onto a class-constructor decorator's uncaught throw, keeping the anonymous wrapper frame as <closure> (a class decorator's wrapper renders anonymously on both backends, unlike a decorated function/method). Non-throw faults fall back to propagateCallbackError.
func (vm *VM) propagateDecoratedClassError(instruction Instruction, ip int, err error) (int, error) {
	fault, ok := boundaryFaultToError(err)
	if !ok {
		return vm.propagateCallbackError(instruction, ip, err)
	}
	merged := vm.mergeBoundaryFrames(fault, int(instruction.Line))
	vm.pendingThrow = &merged
	return vm.jumpToExceptionHandler(instruction, ip)
}

// restampDecoratedFrames labels a decorated call's frames as the evaluator does: the outermost wrapper takes the qualified decorated name, anonymous inner wrappers and the body the bare name.
func (vm *VM) restampDecoratedFrames(fault *runtime.Error, decoratedName string) {
	if fault.TraceSealed() {
		return
	}
	// The backing array can be shared with copies of this error held elsewhere.
	fault.TraceFrames = slices.Clone(fault.TraceFrames)
	restampDecoratedTrace(fault.TraceFrames[:len(fault.TraceFrames)-vm.linkedTail(fault.CallerLinked, len(fault.TraceFrames))], decoratedName)
}

// linkedTail counts the trailing frames of a caller-linked trace that belong to this VM's own live call chain.
func (vm *VM) linkedTail(linked bool, n int) int {
	if vm == nil || !linked {
		return 0
	}
	tail := vm
	if link := vm.peekWrapperLink(); link.host != nil {
		tail = link.host
	}
	frames, _, _, _ := tail.snapshotTrace()
	return min(len(frames), n)
}

func restampDecoratedTrace(frames []runtime.StackFrame, decoratedName string) {
	n := len(frames)
	if n == 0 {
		return
	}
	owner, simple := "", decoratedName
	if i := strings.LastIndexByte(decoratedName, '.'); i >= 0 {
		owner, simple = decoratedName[:i], decoratedName[i+1:]
	}
	outer := frames[n-1].Name
	for i := range frames {
		if frames[i].Name == decoratedName {
			frames[i].Name = simple
		}
	}
	switch {
	case outer == "<closure>" || outer == simple || outer == decoratedName:
		frames[n-1].Name = decoratedName
	case owner != "" && !strings.Contains(outer, "."):
		frames[n-1].Name = owner + "." + outer
	}
}

// restampDecoratedError restamps a decorated call's failure, keeping the error's own type.
func (vm *VM) restampDecoratedError(err error, decoratedName string) error {
	if bridged, ok := err.(bridgedCallError); ok {
		return bridgedError(vm.restampDecoratedError(bridged.inner, decoratedName))
	}
	if thrown, ok := err.(vmThrownError); ok {
		thrown.err.TraceFrames = append([]runtime.StackFrame(nil), thrown.err.TraceFrames...)
		vm.restampDecoratedFrames(&thrown.err, decoratedName)
		return thrown
	}
	if wrapped, ok := err.(*wrappedError); ok {
		if thrown, ok := wrapped.inner.(vmThrownError); ok {
			restamped := vm.restampDecoratedError(thrown, decoratedName).(vmThrownError)
			return &wrappedError{prefix: restamped.Error(), inner: restamped}
		}
	}
	var rt *vmRuntimeError
	if errors.As(err, &rt) {
		restampDecoratedTrace(rt.frames[:len(rt.frames)-vm.linkedTail(rt.linked, len(rt.frames))], decoratedName)
	}
	return err
}

// methodCall restores the type-arg handoff explicitly; a defer here is not open-coded and showed in every method call's profile.
func (vm *VM) methodCall(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) != 2 {
		return 0, vm.fatalError(instruction, "method call instruction has invalid operands")
	}
	if base := len(vm.stack) - 1 - int(instruction.Operands[1]); base >= 0 && vm.stack[base].Kind == runtime.VMKindBoxed {
		switch callee := vm.stack[base].Boxed.(type) {
		case runtime.BytecodeClosure:
			if next, ok := vm.leanClosureCall(&instruction, ip); ok {
				return next, nil
			}
		case runtime.Function:
			// A bridge back into bytecode is called as the callable it stands for.
			if origin, ok := callee.BridgeOrigin.(runtime.BytecodeClosure); ok && !callee.BridgeIsolated {
				vm.stack[base] = runtime.VMValueFromValue(origin)
				if next, ok := vm.leanClosureCall(&instruction, ip); ok {
					return next, nil
				}
			}
		}
	}
	// Consumed here so planted type args cannot leak into a later call.
	callTypeArgs := vm.pendingCallTypeArgs
	vm.pendingCallTypeArgs = nil
	previousTypeArgs := vm.typeArgHandoff
	vm.typeArgHandoff = callTypeArgs
	next, err := vm.dispatchMethodCall(instruction, ip, callTypeArgs)
	vm.typeArgHandoff = previousTypeArgs
	return next, err
}

func (vm *VM) dispatchMethodCall(instruction Instruction, ip int, callTypeArgs []string) (int, error) {
	literalArgs := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	nameIndex := instruction.Operands[0]
	argc := int(instruction.Operands[1])
	if nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
		return 0, vm.runtimeError(instruction, "method name constant out of range")
	}
	nameValue, ok := vm.constantValue(nameIndex).(runtime.String)
	if !ok {
		return 0, vm.runtimeError(instruction, "method name constant must be string")
	}
	valueCall := nameValue.Value == "__invoke"
	if valueCall {
		if len(callTypeArgs) == 0 {
			if next, err, handled := vm.fastValueCall(instruction, ip, nameIndex, argc, literalArgs); handled {
				return next, err
			}
			if next, err, ran := vm.plannedMethodCall(instruction, ip, nameValue.Value, argc, literalArgs); ran {
				return next, err
			}
		}
		if recv := len(vm.stack) - 1 - argc; recv >= 0 && vm.notInvokable(vm.stack[recv].ToValue()) {
			vm.truncateStack(recv)
			return vm.notCallableError(instruction, ip)
		}
	}
	if len(callTypeArgs) == 0 {
		if !valueCall {
			if next, err, handled := vm.fastMethodCall(instruction, ip, nameValue.Value, nameIndex, argc, literalArgs); handled {
				return next, err
			}
		}
		if next, err, handled := vm.moduleFunctionCall(instruction, ip, nameValue.Value, argc, literalArgs); handled {
			return next, err
		}
		if next, err, handled := vm.leasedMethodCall(instruction, ip, nameValue.Value, nameIndex, argc, literalArgs); handled {
			return next, err
		}
		if !valueCall {
			if next, err, ran := vm.plannedMethodCall(instruction, ip, nameValue.Value, argc, literalArgs); ran {
				return next, err
			}
		}
	} else if !valueCall || vm.calleeIsStored(argc) {
		vm.pendingCallTypeArgs = callTypeArgs
		if next, err, ran := vm.plannedMethodCall(instruction, ip, nameValue.Value, argc, literalArgs); ran {
			return next, err
		}
		vm.pendingCallTypeArgs = nil
	}
	if vm.curMod.expecting.has(nameIndex) {
		if next, err, ran := vm.callPositionalWeighingReturn(instruction, ip, nameValue.Value, argc, callTypeArgs, literalArgs); ran {
			return next, err
		}
		if receiver := len(vm.stack) - 1 - argc; receiver >= 0 && vm.expectsReturn(instruction, vm.stack[receiver].Boxed) {
			vm.pendingReturn = vm.returnSiteOf(instruction)
			next, err := vm.dispatchGeneralCall(instruction, ip, callTypeArgs, literalArgs, nameValue)
			vm.pendingReturn = returnSite{}
			return next, err
		}
	}
	return vm.dispatchGeneralCall(instruction, ip, callTypeArgs, literalArgs, nameValue)
}

// calleeIsStored reports a call of a function or method held in a value, not of a callable object or a class.
func (vm *VM) calleeIsStored(argc int) bool {
	base := len(vm.stack) - 1 - argc
	if base < 0 {
		return false
	}
	switch vm.stack[base].Boxed.(type) {
	case runtime.Function, runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.OverloadedFunction:
		return true
	}
	return false
}

func (vm *VM) dispatchGeneralCall(instruction Instruction, ip int, callTypeArgs []string, literalArgs []bool, nameValue runtime.String) (int, error) {
	nameIndex, argc := instruction.Operands[0], int(instruction.Operands[1])
	// A no-argument call on a string/list/dict/set/bytes needs no argument slice at all.
	if top := len(vm.stack) - 1; argc == 0 && top >= 0 && isPrimitiveReceiverVM(vm.stack[top]) {
		receiver := vm.stack[top].Boxed
		vm.truncateStack(top)
		return vm.primitiveMethodCall(instruction, ip, receiver, nameValue, nil)
	}
	// slots[0]=receiver, slots[1:]=args - one alloc instead of two.
	slots := make([]runtime.Value, argc+1)
	base := len(vm.stack) - len(slots)
	if base < 0 {
		return 0, vm.callPropagate(instruction, errors.New("stack underflow"))
	}
	for i := range slots {
		slots[i] = vm.stack[base+i].ToValue()
	}
	vm.truncateStack(base)
	receiver := slots[0]
	if _, isNull := receiver.(runtime.Null); isNull && nameValue.Value != "__invoke" {
		return vm.throwTyped(instruction, ip, "RuntimeError", native.NullReceiverError(nameValue.Value).Error())
	}
	if len(callTypeArgs) > 0 {
		if next, err, ran := vm.callWithWrittenTypes(instruction, ip, receiver, nameValue.Value, slots[1:], nil, callTypeArgs, literalArgs); ran {
			return next, err
		}
	}
	receiver = vm.bindCallableTypeArgs(receiver, callTypeArgs)
	if bound, ok := receiver.(runtime.BoundClass); ok {
		receiver, slots[0] = bound.Class, bound.Class
		if nameValue.Value == "__invoke" && len(callTypeArgs) == 0 {
			callTypeArgs = bound.TypeArgs
		}
	}
	args := slots[1:]
	switch receiver.(type) {
	case runtime.String, *runtime.List, runtime.Dict, runtime.Set, runtime.Bytes:
		return vm.primitiveMethodCall(instruction, ip, receiver, nameValue, args)
	}
	if target, ok := receiver.(runtime.DecoratorTarget); ok {
		if nameValue.Value != "__invoke" {
			return 0, vm.runtimeError(instruction, "reflect target has no method %s", nameValue.Value)
		}
		if target.Callable == nil {
			return 0, vm.runtimeError(instruction, "reflect target is not callable")
		}
		if literalArgs != nil {
			vm.typeValueCallLiterals(target.Callable, args, nil, literalArgs)
		}
		result, err := vm.callCallable(target.Callable, args)
		if err != nil {
			return vm.propagateModuleError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	// A type switch, unlike a comma-ok assertion, does not zero a Function-sized temporary for other receivers.
	switch function := receiver.(type) {
	case runtime.Function:
		if nameValue.Value != "__invoke" {
			return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodOn(receiver, nameValue.Value).Error())
		}
		if literalArgs != nil && function.NativeTyped != nil {
			return vm.callNativeTypedWithLiterals(instruction, ip, &function, args, literalArgs)
		}
		if literalArgs != nil {
			vm.typeValueCallLiterals(function, args, nil, literalArgs)
		}
		result, err := vm.callCallableAt(int(instruction.Line), receiver, args)
		if err != nil {
			return vm.propagateModuleError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	if overloaded, ok := receiver.(runtime.OverloadedFunction); ok {
		if nameValue.Value != "__invoke" {
			return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodError("func", nameValue.Value).Error())
		}
		if overloaded.DirectCall {
			return vm.callOverloadSet(instruction, ip, overloaded, args, nil, callTypeArgs, nil, literalArgs)
		}
		if literalArgs != nil && len(overloaded.Callables) == 0 && len(overloaded.TypeArguments) == 0 && len(overloaded.Indices) > 0 {
			if overloaded.Module == vm.moduleName {
				vm.pendingLiteralArgs = literalArgs
				vm.applyPendingLiterals(overloaded.Name, overloaded.Indices, args, 0, nil)
			} else if vm.moduleLoader != nil {
				vm.literalHandoff = literalArgs
				result, err := vm.moduleLoader.CallModuleOverloaded(overloaded.Module, overloaded.Indices, overloaded.Name, vm.moduleCallArgs(args), vm)
				vm.literalHandoff = nil
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				vm.push(result)
				return ip, nil
			}
		}
		result, err := vm.callCallable(overloaded, args)
		if err != nil {
			return vm.propagateModuleError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	if instance, ok := receiver.(*runtime.Instance); ok {
		// Dispatch foreign-class methods through the module loader. A
		// class is foreign when its declaring chunk differs from the
		// chunk this VM is currently executing. This covers stdlib
		// sub-VMs calling main-chunk classes (e.g. a user class
		// passed to streams.copy implementing __read) as well as
		// cross-stdlib-module method calls.
		if instance.Class.Module != vm.moduleName {
			// For classes from foreign modules, prefer native Go methods (e.g.
			// process.Process, http.Response) before falling through to the
			// bytecode module loader, which has no chunk for native modules.
			// A loader-routing wrapper carries no caller, so an int-literal mask takes the caller-aware loader path below.
			if nativeMethods := instance.Class.Methods[strings.ToLower(nameValue.Value)]; len(nativeMethods) > 0 && nativeMethods[0].Native != nil && (len(callTypeArgs) == 0 || nativeMethods[0].NativeFrom == nil) && (literalArgs == nil && vm.pendingReturn.name == 0 || native.IsNativeModule(instance.Class.Module)) {
				result, err := vm.callNativeMethod(nativeMethods[0], instance, args)
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				vm.push(result)
				return ip, nil
			}
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			vm.literalHandoff = literalArgs
			callArgs := vm.moduleCallArgs(args)
			if literalArgs != nil && len(args) > 0 && &callArgs[0] == &args[0] {
				// Literal typing rewrites arguments in place; the __call fallback below needs the originals.
				callArgs = append([]runtime.Value(nil), args...)
			}
			result, err := vm.moduleLoader.CallModuleMethod(instance.Class.Module, instance.Class.Name, nameValue.Value, instance, callArgs, vm)
			vm.literalHandoff = nil
			if err != nil {
				var notFound *runtime.MethodNotFoundError
				if errors.As(err, &notFound) {
					if value, handled, merr := native.ErrorInstanceMethod(instance, nameValue.Value, args); handled {
						if merr != nil {
							return 0, vm.callPropagate(instruction, merr)
						}
						vm.push(value)
						return ip, nil
					}
					if vm.hasForeignMagic(instance, "__call") {
						hookArgs, herr := vm.magicHookArgs(instance.Class.Module, instance.Class.Name, instance.Class.Name, nameValue.Value, "__call", false, args, nil)
						if herr != nil {
							return vm.propagateModuleError(instruction, ip, herr)
						}
						return vm.callForeignMagic(instruction, ip, instance, "__call", hookArgs, nil)
					}
					return vm.throwTyped(instruction, ip, "RuntimeError", vm.missingMemberMessage(instance, nameValue.Value, fmt.Sprintf("unknown method %s.%s", notFound.Class, notFound.Method), false))
				}
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		classInfo, ok := vm.classInfo(instance.Class.Name)
		if !ok {
			return 0, vm.runtimeError(instruction, "unknown class %s", instance.Class.Name)
		}
		loweredName := vm.lowerConstantName(nameIndex, nameValue.Value)
		indices, ok := vm.lookupMethodLower(classInfo, loweredName)
		if !ok {
			if result, handled, err := vm.callBuiltinParentMethod(classInfo, instance, nameValue.Value, args); handled {
				if err != nil {
					/* preserve the TestSkip class so the runner records a
					 * skip, not a failure; other assertion errors stay on
					 * the generic runtime-error path */
					if rerr := runtime.NewRecoverableError(err); rerr.Class == "TestSkip" {
						return vm.throwRecoverableError(instruction, ip, err)
					}
					return 0, vm.callPropagate(instruction, err)
				}
				vm.push(result)
				return ip, nil
			}
			if nextIP, err, handled := vm.callInterfaceDefault(instruction, ip, instance, loweredName, args, literalArgs); handled {
				return nextIP, err
			}
			// Cross-module parent: the method may live in the parent's
			// own chunk (e.g. `class B extends mod.A` then `b.foo()`).
			// Dispatch via the module loader so the parent's chunk
			// handles the lookup and execution.
			if module, parentClass, ok := vm.crossModuleBoundary(classInfo); ok && vm.moduleLoader != nil {
				if _, err := vm.moduleLoader.LoadModule(module, module); err == nil {
					vm.literalHandoff = literalArgs
					result, err := vm.moduleLoader.CallParentInModule(module, parentClass, nameValue.Value, instance, args, vm)
					vm.literalHandoff = nil
					if err == nil {
						vm.push(result)
						return ip, nil
					}
					var notFound *runtime.MethodNotFoundError
					if !errors.As(err, &notFound) {
						return vm.propagateModuleError(instruction, ip, err)
					}
				}
			}
			if fallbackIndices, ok := vm.lookupMethodLower(classInfo, "__call"); ok {
				plain := []runtime.Value{runtime.String{Value: nameValue.Value}, &runtime.List{Elements: args}}
				if functionIndex, serr := vm.selectRuntimeFunction(instruction, receiverOverload(instance, "__call"), fallbackIndices, plain, 1); serr == nil {
					return vm.startResolved(instruction, ip, functionIndex, instance, append([]runtime.Value{instance}, plain...), nil)
				}
				hookArgs, herr := vm.magicHookArgs(vm.moduleName, classInfo.Name, instance.Class.Name, nameValue.Value, "__call", false, args, nil)
				if herr != nil {
					return vm.propagateModuleError(instruction, ip, herr)
				}
				return vm.callLocalMagic(instruction, ip, classInfo, instance, hookArgs)
			}
			if vm.hasInterfaceDefault(classInfo, "__call") || vm.inheritsAcrossModules(classInfo) && vm.hasForeignMagic(instance, "__call") {
				hookArgs, herr := vm.magicHookArgs(vm.moduleName, classInfo.Name, instance.Class.Name, nameValue.Value, "__call", false, args, nil)
				if herr != nil {
					return vm.propagateModuleError(instruction, ip, herr)
				}
				return vm.callForeignMagic(instruction, ip, instance, "__call", hookArgs, nil)
			}
			return vm.throwTyped(instruction, ip, "RuntimeError", vm.missingMemberMessage(instance, nameValue.Value, fmt.Sprintf("unknown method %s.%s", instance.Class.Name, nameValue.Value), false))
		}
		if len(literalArgs) > 0 {
			literalArgs = vm.literalTie(classInfo, indices, overloadCall{name: nameValue.Value, args: args, literals: literalArgs, site: vm.returnSiteOf(instruction), typeArgs: callTypeArgs})
		}
		if result, err, foreign := vm.callForeignOverload(instruction, classInfo, indices, instance, nameValue.Value, args, literalArgs); foreign {
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		functionIndex, err := vm.selectRuntimeFunctionLiterals(instruction, receiverOverload(instance, nameValue.Value), indices, args, 1, literalArgs, receiverTypes{instance}, callTypeArgs)
		if err != nil {
			return 0, err
		}
		if err := vm.ensureCallableDecorators(); err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		if b := vm.explicitTypeArgBindings(&vm.curMod.Chunk.Functions[functionIndex], callTypeArgs); len(b) > 0 {
			vm.pendingTypeBindings = b
		}
		if decorated, ok := vm.decoratedFunc(functionIndex); ok {
			if vm.curMod.Chunk.Functions[functionIndex].Async && !vm.syncMode {
				vm.push(vm.startDecoratedAsync(decorated, args, instance, functionIndex, vm.curMod.Chunk.Functions[functionIndex].Name))
				return ip, nil
			}
			result, err := vm.callDecoratedMethod(functionIndex, decorated, args, instance)
			if err != nil {
				return vm.propagateDecoratedCallbackError(instruction, ip, err, vm.curMod.Chunk.Functions[functionIndex].Name)
			}
			vm.push(result)
			return ip, nil
		}
		if task, ok := vm.startAsyncMethod(functionIndex, slots); ok {
			vm.push(task)
			return ip, nil
		}
		if vm.curMod.Chunk.Functions[functionIndex].IsGenerator && !vm.generatorExecution {
			vm.push(vm.lazyGenerator(functionIndex, slots))
			return ip, nil
		}
		depth := len(vm.frames)
		nextIP, err := vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], slots, nil)
		if err != nil {
			return 0, err
		}
		if len(vm.frames) > depth {
			vm.inheritTypeBindings(vm.instanceBindingsFor(&vm.curMod.Chunk.Functions[functionIndex], instance))
		}
		return nextIP, nil
	}
	if task, ok := receiver.(*runtime.Task); ok {
		if len(args) != 0 {
			return 0, vm.runtimeError(instruction, "Task.%s expects no arguments", nameValue.Value)
		}
		switch nameValue.Value {
		case "await":
			result := runtime.AwaitTask(task)
			if result.Err != nil {
				return vm.throwRecoverableError(instruction, ip, result.Err)
			}
			if result.Value == nil {
				vm.push(runtime.Null{})
			} else {
				vm.push(result.Value)
			}
			return ip, nil
		case "done":
			vm.push(runtime.Bool{Value: task.Done()})
			return ip, nil
		case "cancel":
			task.Cancel()
			vm.push(runtime.Null{})
			return ip, nil
		case "cancelled":
			vm.push(runtime.Bool{Value: task.Cancelled()})
			return ip, nil
		default:
			return 0, vm.runtimeError(instruction, "Task has no method %s", nameValue.Value)
		}
	}
	if gen, ok := receiver.(*runtime.Generator); ok {
		result, err := native.GeneratorMethod(gen, nameValue.Value, args, vm)
		if err != nil {
			return 0, vm.raiseIteratorFault(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if arr, ok := receiver.(*runtime.NDArray); ok {
		result, err := native.NDArrayMethod(arr, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if node, ok := receiver.(*runtime.HtmlNode); ok {
		result, err := native.HtmlNodeMethod(node, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if dist, ok := receiver.(*runtime.Distribution); ok {
		result, err := native.DistributionMethod(dist, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if z, ok := receiver.(*runtime.Complex); ok {
		result, err := native.ComplexMethod(z, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if frame, ok := receiver.(*runtime.DataFrame); ok {
		result, err := native.DataFrameMethod(frame, nameValue.Value, args, vm.callOnHost)
		if err != nil {
			return vm.propagateCallbackError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	if series, ok := receiver.(*runtime.DFSeries); ok {
		result, err := native.DFSeriesMethod(series, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if expr, ok := receiver.(*runtime.DFExpr); ok {
		result, err := native.DFExprMethod(expr, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if group, ok := receiver.(*runtime.DFGroupBy); ok {
		result, err := native.DFGroupByMethod(group, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if instant, ok := receiver.(runtime.DateTimeInstant); ok {
		result, err := native.DateTimeInstantMethod(instant, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if duration, ok := receiver.(runtime.DateTimeDuration); ok {
		result, err := native.DateTimeDurationMethod(duration, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if zone, ok := receiver.(runtime.DateTimeZone); ok {
		result, err := native.DateTimeZoneMethod(zone, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if urlValue, ok := receiver.(runtime.URLValue); ok {
		result, err := native.URLMethod(urlValue, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if headers, ok := receiver.(runtime.HTTPHeaders); ok {
		result, err := vmHTTPHeadersMethod(headers, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if cookie, ok := receiver.(runtime.HTTPCookie); ok {
		result, err := native.HTTPCookieMethod(cookie, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if tmpl, ok := receiver.(runtime.TemplateValue); ok {
		result, err := native.TemplateMethod(tmpl, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if engine, ok := receiver.(runtime.TemplateEngine); ok {
		result, err := native.TemplateEngineMethod(engine, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if errValue, ok := receiver.(runtime.Error); ok {
		result, err := native.ErrorMethod(errValue, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if trace, ok := receiver.(runtime.ErrorStackTrace); ok {
		result, err := native.ErrorStackTraceMethod(trace, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if frame, ok := receiver.(runtime.ErrorStackFrame); ok {
		result, err := native.ErrorStackFrameMethod(frame, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if module, ok := receiver.(*runtime.Module); ok {
		value, ok := vm.moduleExport(module, nameValue.Value)
		if !ok {
			if module.Canonical != "" && vm.statefulNative != nil {
				result, err := vm.callStatefulBuiltin(module.Canonical, nameValue.Value, vm.wrapStatefulNativeArgs(module.Canonical, nameValue.Value, args), nil)
				err = bridgedError(err)
				if err == nil {
					vm.push(result)
					return ip, nil
				}
				if !errors.Is(err, runtime.ErrUnknownBuiltin) {
					return 0, vm.callPropagate(instruction, err)
				}
			}
			return 0, vm.runtimeError(instruction, "module %s has no export %s%s", moduleLabel(module), nameValue.Value, vm.shadowNote(module.Canonical))
		}
		if function, ok := value.(runtime.BytecodeFunction); ok {
			function = vm.bindCallTypeArgs(function, callTypeArgs)
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			// A cross-module async function call yields a Task (the worker runs the body synchronously), matching the evaluator.
			if function.Async && !vm.syncMode {
				vm.push(vm.startAsyncCallable(function, args))
				return ip, nil
			}
			vm.literalHandoff = literalArgs
			result, err := vm.moduleLoader.CallModuleFunction(function, vm.moduleCallArgs(args), vm)
			vm.literalHandoff = nil
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		if overloaded, ok := value.(runtime.OverloadedFunction); ok {
			if len(callTypeArgs) > 0 {
				overloaded.TypeArguments = callTypeArgs
				result, err := vm.callCallable(overloaded, args)
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				vm.push(result)
				return ip, nil
			}
			if len(overloaded.Callables) > 0 {
				result, err := vm.callCallable(overloaded, args)
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				vm.push(result)
				return ip, nil
			}
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			vm.literalHandoff = literalArgs
			result, err := vm.moduleLoader.CallModuleOverloaded(overloaded.Module, overloaded.Indices, module.Name+"."+nameValue.Value, vm.moduleCallArgs(args), vm)
			vm.literalHandoff = nil
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		if class, ok := value.(runtime.BytecodeClass); ok {
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			vm.literalHandoff = literalArgs
			result, err := vm.moduleLoader.ConstructModuleClass(class, vm.moduleCallArgs(args), callTypeArgs, vm)
			vm.literalHandoff = nil
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		if class, ok := value.(*runtime.Class); ok {
			if constructor, ok := vm.statefulNative.(nativeClassConstructor); ok {
				result, err := constructor.ConstructNativeClass(class, vm.wrapStatefulNativeArgs("", "", args))
				if err != nil {
					return vm.propagateModuleError(instruction, ip, bridgedError(err))
				}
				vm.push(vm.OwnBridgedValue(result))
				return ip, nil
			}
		}
		if vm.isCallableValue(value) {
			result, err := vm.callCallable(value, args)
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		return 0, vm.runtimeError(instruction, "%s.%s is not callable", module.Name, nameValue.Value)
	}
	if class, ok := receiver.(*runtime.Class); ok && runtime.IsBuiltinErrorClassValue(class) {
		if nameValue.Value != "__invoke" {
			return vm.throwTyped(instruction, ip, "RuntimeError", fmt.Sprintf("unknown static method %s.%s", class.Name, nameValue.Value))
		}
		return vm.pushBuiltinError(instruction, ip, class.Name, args, nil)
	}
	if class, ok := receiver.(*runtime.Class); ok && nameValue.Value == "__invoke" {
		if constructor, ok := vm.statefulNative.(nativeClassConstructor); ok {
			result, err := constructor.ConstructNativeClass(class, vm.wrapStatefulNativeArgs("", "", args))
			if err != nil {
				return vm.propagateModuleError(instruction, ip, bridgedError(err))
			}
			vm.push(vm.OwnBridgedValue(result))
			return ip, nil
		}
	}
	if function, ok := receiver.(runtime.BytecodeFunction); ok {
		function = vm.bindCallTypeArgs(function, callTypeArgs)
		if nameValue.Value != "__invoke" {
			return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodError("func", nameValue.Value).Error())
		}
		if literalArgs != nil {
			vm.typeValueCallLiterals(function, args, nil, literalArgs)
		}
		result, err := vm.callCallableAt(int(instruction.Line), function, args)
		if err != nil {
			return vm.propagateModuleError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	if class, ok := receiver.(runtime.BytecodeClass); ok {
		/* `Class(...args)` at runtime (e.g. a class ref passed
		 * through a variable, or one obtained from `reflect.class`)
		 * compiles to "push the value, OpMethodCall __invoke".
		 * Treat that as construction rather than a static-method
		 * lookup of a method literally named "__invoke". */
		if nameValue.Value == "__invoke" {
			/* Class declared in a different chunk: route through the
			 * moduleLoader so the index resolves against the right
			 * chunk. Main-chunk classes have Module="" so the check
			 * looks at both directions. */
			if class.Module != vm.moduleName && vm.moduleLoader != nil {
				vm.literalHandoff = literalArgs
				result, err := vm.moduleLoader.ConstructModuleClass(class, vm.moduleCallArgs(args), callTypeArgs, vm)
				vm.literalHandoff = nil
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				vm.push(result)
				return ip, nil
			}
			if class.Raw {
				vm.stageTypeArgsAsBindings(class.Index, callTypeArgs)
				return vm.constructClassWithArgs(instruction, ip, class.Index, args, true)
			}
			result, err := vm.ConstructClassWithTypeArgs(class.Index, args, callTypeArgs)
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		if class.Module != vm.moduleName {
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			vm.literalHandoff = literalArgs
			result, err := vm.moduleLoader.CallModuleStaticMethod(class, nameValue.Value, vm.moduleCallArgs(args), vm)
			vm.literalHandoff = nil
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		classInfo, ok := vm.classInfo(class.Name)
		if !ok {
			return 0, vm.runtimeError(instruction, "unknown class %s", class.Name)
		}
		indices, ok := vm.lookupStaticMethod(classInfo, nameValue.Value)
		if !ok || literalArgs != nil || vm.hasForeignAncestor(classInfo) {
			if index, found := vm.classIndex[strings.ToLower(classInfo.Name)]; found && int(index) < len(vm.curMod.Chunk.Classes) && vm.curMod.Chunk.Classes[index].Name == classInfo.Name {
				vm.pendingCallTypeArgs, vm.pendingLiteralArgs = callTypeArgs, literalArgs
				return vm.callStaticMethodWithArgs(instruction, ip, int64(index), nameValue.Value, args)
			}
		}
		if !ok {
			return 0, vm.runtimeError(instruction, "unknown static method %s.%s", class.Name, nameValue.Value)
		}
		functionIndex, err := vm.selectRuntimeFunctionWith(instruction, staticOverload(class.Name, nameValue.Value), indices, args, 0, nil, callTypeArgs)
		if err != nil {
			return 0, err
		}
		if err := vm.ensureCallableDecorators(); err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.pendingTypeBindings = vm.explicitTypeArgBindings(&vm.curMod.Chunk.Functions[functionIndex], callTypeArgs)
		if decorated, ok := vm.decoratedFunc(functionIndex); ok {
			if vm.curMod.Chunk.Functions[functionIndex].Async && !vm.syncMode {
				vm.push(vm.startDecoratedAsync(decorated, args, nil, functionIndex, vm.curMod.Chunk.Functions[functionIndex].Name))
				return ip, nil
			}
			result, err := vm.callDecoratedInline(decorated, args, vm.curMod.Chunk.Functions[functionIndex].Async, vm.curMod.Chunk.Functions[functionIndex].Name)
			if err != nil {
				return vm.propagateDecoratedCallbackError(instruction, ip, err, vm.curMod.Chunk.Functions[functionIndex].Name)
			}
			vm.push(result)
			return ip, nil
		}
		if task, ok := vm.startAsyncMethod(functionIndex, args); ok {
			vm.push(task)
			return ip, nil
		}
		return vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], args, nil)
	}
	if closure, ok := receiver.(runtime.BytecodeClosure); ok {
		if nameValue.Value != "__invoke" {
			return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodError("func", nameValue.Value).Error())
		}
		if closure.Module != vm.moduleName {
			// Cross-chunk closure invocation - route through the
			// module loader so the FunctionIndex resolves against
			// the chunk that defined the closure. Entry-script
			// closures (Module=="") flow through the same path.
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			vm.literalHandoff = literalArgs
			result, err := vm.moduleLoader.CallModuleClosure(closure, vm.moduleCallArgs(args), vm)
			vm.literalHandoff = nil
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		if literalArgs != nil && int(closure.FunctionIndex) >= 0 && int(closure.FunctionIndex) < len(vm.curMod.Chunk.Functions) {
			vm.typeLiteralArgs(&vm.curMod.Chunk.Functions[closure.FunctionIndex], args, len(closure.Upvalues), literalArgs, nil)
		}
		// An async function invoked as a value/callback yields a Task, matching the evaluator and the direct-call path.
		if !vm.syncMode && !closure.AsyncInline && int(closure.FunctionIndex) >= 0 && int(closure.FunctionIndex) < len(vm.curMod.Chunk.Functions) && vm.curMod.Chunk.Functions[closure.FunctionIndex].Async {
			vm.push(vm.startAsyncCallable(closure, args))
			return ip, nil
		}
		return vm.startClosureFunction(instruction, ip, closure, args)
	}
	if enumDef, ok := receiver.(*runtime.EnumDef); ok {
		variantName := nameValue.Value
		for _, v := range enumDef.Variants {
			if strings.EqualFold(v.Name, variantName) {
				if v.FieldCount != len(args) {
					return 0, vm.runtimeError(instruction, "enum variant %s.%s expects %d argument(s), got %d", enumDef.Name, v.Name, v.FieldCount, len(args))
				}
				vm.push(runtime.EnumVariant{Enum: enumDef, Variant: v.Name, Fields: args})
				return ip, nil
			}
		}
		if value, handled, err := runtime.EnumStaticMethod(enumDef, variantName, args); handled {
			if err != nil {
				return 0, vm.callPropagate(instruction, err)
			}
			vm.push(value)
			return ip, nil
		}
		return 0, vm.runtimeError(instruction, "enum %s has no variant %s", enumDef.Name, variantName)
	}
	if variant, ok := receiver.(runtime.EnumVariant); ok {
		indices, ok := variant.Enum.MethodIndices[strings.ToLower(nameValue.Value)]
		if !ok || len(indices) == 0 {
			if method, found := vm.resolveEnumMethod(variant.Enum, strings.ToLower(nameValue.Value)); found {
				result, err := vm.callEnumMethod(variant, method, nameValue.Value, args, nil, vm)
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				vm.push(result)
				return ip, nil
			}
			return vm.throwTyped(instruction, ip, "RuntimeError", fmt.Sprintf("unknown method %s.%s", variant.Enum.Name, nameValue.Value))
		}
		// A foreign enum's method index resolves against its home chunk, not
		// this one; route through the module loader.
		if variant.Enum.Module != vm.moduleName {
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			if len(indices) > 1 {
				result, err := vm.callEnumMethod(variant, enumMethod{module: variant.Enum.Module, indices: indices}, nameValue.Value, args, nil, vm)
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				vm.push(result)
				return ip, nil
			}
			fn := runtime.BytecodeFunction{Module: variant.Enum.Module, Index: indices[0]}
			if info, ierr := vm.moduleLoader.ModuleFunctionInfo(fn.Module, fn.Index); ierr == nil && info.Async && !vm.syncMode {
				fn.Async = true
				vm.push(vm.startAsyncCallable(fn, slots))
				return ip, nil
			}
			result, err := vm.moduleLoader.CallModuleFunction(fn, slots, vm)
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload(nameValue.Value), indices, args, 1)
		if err != nil {
			return 0, err
		}
		if result, handled, err := vm.callDecoratedEnumMethod(functionIndex, variant, args); handled {
			if err != nil {
				return vm.propagateDecoratedCallbackError(instruction, ip, err, vm.curMod.Chunk.Functions[functionIndex].Name)
			}
			vm.push(result)
			return ip, nil
		}
		if task, ok := vm.startAsyncMethod(functionIndex, slots); ok {
			vm.push(task)
			return ip, nil
		}
		if vm.curMod.Chunk.Functions[functionIndex].IsGenerator && !vm.generatorExecution {
			vm.push(vm.lazyGenerator(functionIndex, slots))
			return ip, nil
		}
		return vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], slots, nil)
	}
	return vm.primitiveMethodCall(instruction, ip, receiver, nameValue, args)
}

// primitiveMethodCall stamps the call site so a throwing callback attributes this method call's line to the caller frame.
func (vm *VM) primMethod(instruction *Instruction, ip int) (int, error) {
	ops := instruction.Operands
	argc := int(ops[1])
	if recv := len(vm.stack) - 1 - argc; recv >= 0 && len(vm.pendingCallTypeArgs) == 0 && vm.stack[recv].Kind == runtime.VMKindBoxed {
		if result, ok := vm.primMethodFast(ops[2], vm.stack[recv].Boxed, vm.stack[recv+1:]); ok {
			vm.pendingLiteralArgs = nil
			vm.truncateStack(recv)
			vm.pushVM(result)
			return ip, nil
		}
	}
	call := *instruction
	call.Op = OpMethodCall
	call.Operands = ops[:2]
	return vm.methodCall(call, ip)
}

// primMethodSlot runs OpPrimMethod on a receiver read from a global or local slot, restoring the unfused stack shape for the general path.
func (vm *VM) primMethodSlot(instruction *Instruction, ip int, global bool) (int, error) {
	ops := instruction.Operands
	var receiver runtime.VMValue
	var err error
	if global {
		receiver, err = vm.getGlobalVM(ops[0])
	} else {
		receiver, err = vm.getLocalVM(ops[0])
	}
	if err != nil {
		return 0, vm.runtimeError(*instruction, "%s", err.Error())
	}
	argc := int(ops[2])
	base := len(vm.stack) - argc
	if base < 0 {
		return 0, vm.fatalError(*instruction, "stack underflow")
	}
	if receiver.Kind == runtime.VMKindBoxed && len(vm.pendingCallTypeArgs) == 0 {
		if result, ok := vm.primMethodFast(ops[3], receiver.Boxed, vm.stack[base:]); ok {
			vm.pendingLiteralArgs = nil
			vm.truncateStack(base)
			vm.pushVM(result)
			return ip, nil
		}
	}
	vm.pushVM(receiver)
	copy(vm.stack[base+1:], vm.stack[base:len(vm.stack)-1])
	vm.stack[base] = receiver
	call := Instruction{Op: OpPrimMethod, Operands: ops[1:4], Line: instruction.Line, Column: instruction.Column}
	return vm.primMethod(&call, ip)
}

// primMethodFast handles only the cases whose result it can produce exactly; anything else (missing key, negative index, other types) reports false so the general method call decides.
func (vm *VM) primMethodFast(id int64, receiver runtime.Value, args []runtime.VMValue) (runtime.VMValue, bool) {
	switch id {
	case primMethodLength, primMethodIsEmpty:
		n := -1
		switch r := receiver.(type) {
		case runtime.String:
			if id == primMethodIsEmpty {
				n = len(r.Value)
			} else {
				n = runtime.StringRuneCount(r.Value)
			}
		case *runtime.List:
			n = r.Len()
		case runtime.Dict:
			n = r.Len()
		case runtime.Set:
			n = r.Len()
		case runtime.Bytes:
			n = len(r.Value)
		}
		if n < 0 {
			return runtime.VMValue{}, false
		}
		if id == primMethodIsEmpty {
			return runtime.VMValueBool(n == 0), true
		}
		return runtime.VMValueSmallInt(int64(n)), true
	case primMethodGet:
		switch r := receiver.(type) {
		case runtime.Dict:
			if key, ok := vmStringArg(args[0]); ok {
				if entry, found := r.GetStringEntry(key); found {
					return runtime.VMValueOfResult(entry.Value), true
				}
			}
		case *runtime.List:
			if args[0].Kind == runtime.VMKindSmallInt && args[0].I64 >= 0 && !runtime.AsyncActive() && args[0].I64 < int64(len(r.Elements)) {
				return runtime.VMValueOfResult(r.Elements[args[0].I64]), true
			}
		}
	case primMethodContains:
		key, ok := vmStringArg(args[0])
		if !ok {
			return runtime.VMValue{}, false
		}
		switch r := receiver.(type) {
		case runtime.Dict:
			_, found := r.GetStringEntry(key)
			return runtime.VMValueBool(found), true
		case runtime.String:
			return runtime.VMValueBool(strings.Contains(r.Value, key)), true
		}
	case primMethodHasKey:
		if dict, ok := receiver.(runtime.Dict); ok {
			if key, ok := vmStringArg(args[0]); ok {
				_, found := dict.GetStringEntry(key)
				return runtime.VMValueBool(found), true
			}
		}
	case primMethodStartsWith:
		if text, ok := receiver.(runtime.String); ok {
			if prefix, ok := vmStringArg(args[0]); ok {
				return runtime.VMValueBool(strings.HasPrefix(text.Value, prefix)), true
			}
		}
	case primMethodPush:
		if list, ok := receiver.(*runtime.List); ok && vm.pushAccepted(list, args[0]) {
			return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: list}, true
		}
	}
	return runtime.VMValue{}, false
}

func vmStringArg(v runtime.VMValue) (string, bool) {
	if v.Kind != runtime.VMKindBoxed {
		return "", false
	}
	s, ok := v.Boxed.(runtime.String)
	return s.Value, ok
}

func isPrimitiveReceiverVM(v runtime.VMValue) bool {
	if v.Kind != runtime.VMKindBoxed {
		return false
	}
	switch v.Boxed.(type) {
	case runtime.String, *runtime.List, runtime.Dict, runtime.Set, runtime.Bytes:
		return true
	}
	return false
}

func (vm *VM) primitiveMethodCall(instruction Instruction, ip int, receiver runtime.Value, nameValue runtime.String, args []runtime.Value) (int, error) {
	savedHofLine := vm.hofCallLine
	vm.hofCallLine = int(instruction.Line)
	next, err := vm.dispatchPrimitiveMethod(instruction, ip, receiver, nameValue, args)
	vm.hofCallLine = savedHofLine
	return next, err
}

func (vm *VM) dispatchPrimitiveMethod(instruction Instruction, ip int, receiver runtime.Value, nameValue runtime.String, args []runtime.Value) (int, error) {
	if result, handled, err := vm.deepCopyMethod(receiver, nameValue.Value, args); handled {
		if err != nil {
			return vm.propagateCallbackError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	switch r := receiver.(type) {
	case *runtime.List:
		result, handled, err := vm.listHigherOrderMethod(instruction, r, nameValue.Value, args)
		if err != nil {
			return vm.propagateCallbackError(instruction, ip, err)
		}
		if handled {
			vm.push(result)
			return ip, nil
		}
	case runtime.Dict:
		result, handled, err := vm.dictCollectionsMethod(r, nameValue.Value, args)
		if err != nil {
			return vm.propagateCallbackError(instruction, ip, err)
		}
		if handled {
			vm.push(result)
			return ip, nil
		}
	case runtime.Set:
		result, handled, err := native.ExtendedMethod(r, nameValue.Value, args, vm.extendedCallback())
		if err != nil {
			return vm.propagateCallbackError(instruction, ip, err)
		}
		if handled {
			vm.push(result)
			return ip, nil
		}
	case runtime.NativeObject:
		result, err := vm.nativeObjectMethod(r, nameValue.Value, args)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	case runtime.String:
		if handled, result, err := vm.stringSearchMethod(r, nameValue.Value, args); handled {
			if err != nil {
				return vm.propagateCallbackError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
	}
	locked := runtime.ProgramStateGuarded() && isContainerValue(receiver) && native.IsInPlaceMethod(nameValue.Value) && vm.lockProgramWrite()
	value, err := vm.primitiveMethodAt(ip, receiver, nameValue.Value, args)
	runtime.UnlockProgramWrite(locked)
	if err != nil {
		if typed, ok := asVMTypedError(err); ok {
			return vm.throwTypedError(instruction, ip, typed)
		}
		return 0, vm.callPropagate(instruction, err)
	}
	vm.push(value)
	return ip, nil
}

func (vm *VM) methodCallNamed(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) < 2 {
		return 0, vm.fatalError(instruction, "named method call instruction has invalid operands")
	}
	nameIndex := instruction.Operands[0]
	argc := int(instruction.Operands[1])
	if len(instruction.Operands) != 2+argc {
		return 0, vm.runtimeError(instruction, "named method call argument metadata mismatch")
	}
	if nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
		return 0, vm.runtimeError(instruction, "method name constant out of range")
	}
	nameValue, ok := vm.constantValue(nameIndex).(runtime.String)
	if !ok {
		return 0, vm.runtimeError(instruction, "method name constant must be string")
	}
	literalArgs := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	if next, err, ran := vm.plannedNamedCall(instruction, ip, nameValue.Value, argc, literalArgs); ran {
		return next, err
	}
	args := make([]runtime.Value, argc)
	for i := argc - 1; i >= 0; i-- {
		value, err := vm.pop()
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		args[i] = value
	}
	names := make([]string, argc)
	for i := 0; i < argc; i++ {
		argNameIndex := instruction.Operands[2+i]
		if argNameIndex < 0 {
			continue
		}
		name, err := vm.constantStringAt(instruction, argNameIndex, "argument name constant must be string")
		if err != nil {
			return 0, err
		}
		names[i] = name
	}
	receiver, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if vm.curMod.expecting.has(nameIndex) {
		if next, err, ran := vm.callWeighingReturn(instruction, ip, receiver, nameValue.Value, args, names, nil, literalArgs); ran {
			return next, err
		}
	}
	if literalArgs != nil {
		if class, ok := receiver.(runtime.BytecodeClass); ok && class.Module == vm.moduleName {
			if classInfo, ok := vm.classInfo(class.Name); ok {
				if _, own := vm.lookupStaticMethod(classInfo, nameValue.Value); own {
					vm.widenLiteralsForReturn(classInfo, nameValue.Value, true, args, names, nil, literalArgs, vm.returnSiteOf(instruction))
				}
			}
		}
		vm.typeNamedLiteralArgs(receiver, nameValue.Value, args, names, literalArgs)
		if choosesOverloadLater(receiver) || crossModuleReceiver(receiver, vm.moduleName) {
			vm.literalHandoff = literalArgs
			defer func() { vm.literalHandoff = nil }()
		}
	}
	return vm.dispatchNamedCallSite(instruction, ip, receiver, nameValue.Value, args, names)
}

func (vm *VM) dispatchNamedCallSite(instruction Instruction, ip int, receiver runtime.Value, methodName string, args []runtime.Value, names []string) (int, error) {
	if !vm.expectsReturn(instruction, receiver) {
		return vm.dispatchNamedCall(instruction, ip, receiver, methodName, args, names)
	}
	vm.pendingReturn = vm.returnSiteOf(instruction)
	next, err := vm.dispatchNamedCall(instruction, ip, receiver, methodName, args, names)
	vm.pendingReturn = returnSite{}
	return next, err
}

// callNativeTypedWithLiterals is split out so dispatchMethodCall's returns stay free of a deferred call.
func (vm *VM) callNativeTypedWithLiterals(instruction Instruction, ip int, function *runtime.Function, args []runtime.Value, literalArgs []bool) (int, error) {
	vm.literalHandoff = literalArgs
	defer func() { vm.literalHandoff = nil }()
	result, err := vm.callCallable(*function, args)
	if err != nil {
		return vm.propagateModuleError(instruction, ip, err)
	}
	vm.push(result)
	return ip, nil
}

// choosesOverloadLater reports a receiver whose method or constructor the named call selects while it is dispatched.
func choosesOverloadLater(receiver runtime.Value) bool {
	switch receiver.(type) {
	case *runtime.Instance, runtime.BytecodeClass, runtime.EnumVariant:
		return true
	}
	return false
}

// crossModuleReceiver reports a named-call receiver whose candidates live in another module's chunk.
func crossModuleReceiver(receiver runtime.Value, module string) bool {
	switch r := receiver.(type) {
	case *runtime.Instance:
		return r.Class != nil && r.Class.Module != module && !native.IsNativeModule(r.Class.Module)
	case runtime.BytecodeClass:
		return r.Module != module
	case runtime.BytecodeClosure:
		return r.Module != module
	case runtime.BytecodeFunction:
		return r.Module != module
	case runtime.Function:
		return r.NativeTyped != nil
	case runtime.OverloadedFunction:
		return len(r.Indices) > 0
	case *runtime.Module:
		return !native.IsNativeModule(r.Canonical)
	}
	return false
}

// orderCrossModuleNamedArgs orders named/positional args into the declared parameter order of a function that lives in another module.
func (vm *VM) orderCrossModuleNamedArgs(module string, index int64, paramOffset int, args []runtime.Value, names []string) ([]runtime.Value, error) {
	return vm.moduleLoader.OrderModuleFunctionNamedArgs(module, index, paramOffset, args, names, vm)
}

// OrderNamedArgs binds named/positional args to this chunk's function index (skipping paramOffset leading slots), filling declared defaults.
func (vm *VM) OrderNamedArgs(index int64, paramOffset int, args []runtime.Value, names []string) ([]runtime.Value, error) {
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return nil, fmt.Errorf("function index %d out of range", index)
	}
	vm.takeNamedLiterals([]int64{index}, paramOffset, args, names, nil)
	return vm.orderArgumentsForCaller(&vm.curMod.Chunk.Functions[index], args, names, paramOffset)
}

// dispatchCrossModuleNamedFunction orders named args against a free function's home-module parameters, then dispatches through the module loader (the home VM fills declared defaults).
func (vm *VM) dispatchCrossModuleNamedFunction(instruction Instruction, ip int, fn runtime.BytecodeFunction, args []runtime.Value, names []string, typeArgs []string) (int, error) {
	fn = vm.bindCallTypeArgs(fn, typeArgs)
	ordered, err := vm.orderCrossModuleNamedArgs(fn.Module, fn.Index, 0, args, names)
	if err != nil {
		return 0, vm.runtimeError(instruction, "%s", err.Error())
	}
	if fn.Async && !vm.syncMode {
		vm.push(vm.startAsyncCallable(fn, ordered))
		return ip, nil
	}
	result, cerr := vm.moduleLoader.CallModuleFunction(fn, vm.moduleCallArgs(ordered), vm)
	if cerr != nil {
		return vm.propagateModuleError(instruction, ip, cerr)
	}
	vm.push(result)
	return ip, nil
}

// dispatchCrossModuleNamedConstruct constructs a class exported from another module, selecting the constructor overload and ordering named args in the class's home chunk.
func (vm *VM) dispatchCrossModuleNamedConstruct(instruction Instruction, ip int, class runtime.BytecodeClass, args []runtime.Value, names []string, typeArgs []string) (int, error) {
	result, err := vm.moduleLoader.ConstructModuleClassNamed(class, vm.moduleCallArgs(args), names, typeArgs, vm)
	if err != nil {
		return vm.propagateModuleError(instruction, ip, err)
	}
	vm.push(result)
	return ip, nil
}

// dispatchNamedCall invokes a callable receiver with named/positional argument metadata. Shared by OpMethodCallNamed and the dict-spread path of OpMethodCallSpread.
// bindCatalogNamedArgs orders a named-argument call on a primitive or Go-backed class receiver by its catalog signature; ok is false when the method has no catalog entry.
func bindCatalogNamedArgs(receiver runtime.Value, method string, args []runtime.Value, names []string) (ordered []runtime.Value, ok bool, err error) {
	if !native.HasNames(names) {
		return nil, false, nil
	}
	sources, found, err := native.BindReceiverCall(receiver, method, native.ArgNames(names, len(args)))
	if !found || err != nil {
		return nil, found, err
	}
	return native.ApplyArgSources(sources, args), true, nil
}

func (vm *VM) namedLiteralTie(instruction Instruction, classInfo *ClassInfo, indices []int64, name string, args []runtime.Value, names []string, literals []bool, types []string) []bool {
	return vm.literalTie(classInfo, indices, overloadCall{name: name, args: args, names: names, literals: literals, site: vm.returnSiteOf(instruction), typeArgs: types})
}

func (vm *VM) dispatchNamedCall(instruction Instruction, ip int, receiver runtime.Value, methodName string, args []runtime.Value, names []string) (int, error) {
	if class, ok := receiver.(*runtime.Class); ok && methodName == "__invoke" && runtime.IsBuiltinErrorClassValue(class) {
		vm.pendingCallTypeArgs = nil
		return vm.pushBuiltinError(instruction, ip, class.Name, args, names)
	}
	if _, isNull := receiver.(runtime.Null); isNull && methodName != "__invoke" {
		vm.pendingCallTypeArgs = nil
		return vm.throwTyped(instruction, ip, "RuntimeError", native.NullReceiverError(methodName).Error())
	}
	if ordered, ok, err := bindCatalogNamedArgs(receiver, methodName, args, names); ok {
		vm.pendingCallTypeArgs = nil
		if err != nil {
			return 0, vm.runtimeError(instruction, "%s", err.Error())
		}
		vm.push(receiver)
		for _, a := range ordered {
			vm.push(a)
		}
		return vm.methodCall(Instruction{Op: OpMethodCall, Operands: []int64{instruction.Operands[0], int64(len(ordered))}, Line: instruction.Line, Column: instruction.Column}, ip)
	}
	if methodName != "__invoke" && native.HasNames(names) && native.UnknownPrimitiveMethod(receiver, methodName) {
		vm.pendingCallTypeArgs = nil
		return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodOn(receiver, methodName).Error())
	}
	callTypeArgs := vm.pendingCallTypeArgs
	vm.pendingCallTypeArgs = nil
	previousTypeArgs := vm.typeArgHandoff
	vm.typeArgHandoff = callTypeArgs
	defer func() { vm.typeArgHandoff = previousTypeArgs }()
	if len(callTypeArgs) > 0 {
		if next, err, ran := vm.callWithWrittenTypes(instruction, ip, receiver, methodName, args, names, callTypeArgs, slices.Concat(vm.pendingLiteralArgs, vm.literalHandoff)); ran {
			return next, err
		}
	}
	receiver = vm.bindCallableTypeArgs(receiver, callTypeArgs)
	if methodName == "__invoke" && vm.notInvokable(receiver) {
		return vm.notCallableError(instruction, ip)
	}
	if instance, ok := receiver.(*runtime.Instance); ok {
		return vm.dispatchNamedInstanceCall(instruction, ip, instance, methodName, args, names, callTypeArgs)
	}
	if bound, ok := receiver.(runtime.BoundClass); ok {
		receiver = bound.Class
		if methodName == "__invoke" && len(callTypeArgs) == 0 {
			callTypeArgs = bound.TypeArgs
		}
	}
	if set, ok := receiver.(runtime.OverloadedFunction); ok && len(set.Callables) > 0 && methodName == "__invoke" {
		selected, ordered, err := vm.selectBoundNamed(instruction, set, args, names)
		if err != nil {
			return 0, vm.runtimeError(instruction, "%s", err.Error())
		}
		result, err := vm.callCallable(selected, ordered)
		if err != nil {
			return vm.propagateModuleError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	if set, ok := receiver.(runtime.OverloadedFunction); ok && len(set.Indices) > 0 && methodName == "__invoke" {
		if set.DirectCall {
			literals := vm.literalHandoff
			vm.literalHandoff = nil
			return vm.callOverloadSet(instruction, ip, set, args, names, callTypeArgs, nil, literals)
		}
		result, err := vm.callOverloadedNamed(set, args, names, callTypeArgs)
		if err != nil {
			return vm.propagateModuleError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	switch receiver.(type) {
	case runtime.Function, runtime.OverloadedFunction:
		if methodName != "__invoke" {
			return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodOn(receiver, methodName).Error())
		}
	}

	if target, ok := receiver.(runtime.DecoratorTarget); ok && target.Callable != nil {
		if methodName == "__invoke" {
			saved := vm.hofCallLine
			vm.hofCallLine = int(instruction.Line)
			result, cerr := vm.callWithNames(target, args, names)
			vm.hofCallLine = saved
			if cerr != nil {
				return vm.propagateModuleError(instruction, ip, cerr)
			}
			vm.push(result)
			return ip, nil
		}
		return vm.dispatchNamedCall(instruction, ip, target.Callable, methodName, args, names)
	}
	if bytecodeFunction, ok := receiver.(runtime.BytecodeFunction); ok {
		bytecodeFunction = vm.bindCallTypeArgs(bytecodeFunction, callTypeArgs)
		if methodName != "__invoke" {
			return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodError("func", methodName).Error())
		}
		if bytecodeFunction.Module != vm.moduleName && vm.moduleLoader != nil {
			return vm.dispatchCrossModuleNamedFunction(instruction, ip, bytecodeFunction, args, names, callTypeArgs)
		}
		if int(bytecodeFunction.Index) >= len(vm.curMod.Chunk.Functions) {
			return 0, vm.runtimeError(instruction, "function index out of range")
		}
		function := vm.curMod.Chunk.Functions[bytecodeFunction.Index]
		ordered, err := vm.orderRuntimeArguments(instruction, &function, args, names, 0)
		if err != nil {
			return 0, err
		}
		result, err := vm.callCallable(bytecodeFunction, ordered)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return ip, nil
	}
	if closure, ok := receiver.(runtime.BytecodeClosure); ok {
		if methodName != "__invoke" {
			return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodError("func", methodName).Error())
		}
		if closure.Module != vm.moduleName {
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			ordered, oerr := vm.orderCrossModuleNamedArgs(closure.Module, closure.FunctionIndex, len(closure.Upvalues), args, names)
			if oerr != nil {
				return 0, vm.runtimeError(instruction, "%s", oerr.Error())
			}
			result, err := vm.moduleLoader.CallModuleClosure(closure, vm.moduleCallArgs(ordered), vm)
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		if int(closure.FunctionIndex) >= len(vm.curMod.Chunk.Functions) {
			return 0, vm.runtimeError(instruction, "closure function index out of range")
		}
		function := vm.curMod.Chunk.Functions[closure.FunctionIndex]
		paramOffset := int(function.UpvalueCount)
		ordered, err := vm.orderRuntimeArguments(instruction, &function, args, names, paramOffset)
		if err != nil {
			return 0, err
		}
		return vm.startClosureFunction(instruction, ip, closure, ordered)
	}
	if module, ok := receiver.(*runtime.Module); ok {
		value, found := module.ExportedValue(methodName)
		if !found {
			if module.Canonical != "" && vm.statefulNative != nil && native.IsNativeModule(module.Canonical) {
				result, err := vm.callStatefulBuiltin(module.Canonical, methodName, vm.wrapStatefulNativeArgs(module.Canonical, methodName, args), names)
				err = bridgedError(err)
				if err == nil {
					vm.push(result)
					return ip, nil
				}
				if !errors.Is(err, runtime.ErrUnknownBuiltin) {
					return 0, vm.callPropagate(instruction, err)
				}
			}
			return 0, vm.runtimeError(instruction, "module %s has no export %s%s", moduleLabel(module), methodName, vm.shadowNote(module.Canonical))
		}
		if function, ok := value.(runtime.BytecodeFunction); ok {
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			return vm.dispatchCrossModuleNamedFunction(instruction, ip, function, args, names, callTypeArgs)
		}
		if overloaded, ok := value.(runtime.OverloadedFunction); ok {
			if len(overloaded.Callables) > 0 {
				return vm.dispatchNamedCall(instruction, ip, overloaded, "__invoke", args, names)
			}
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			oldTypeArgs := vm.typeArgHandoff
			vm.typeArgHandoff = callTypeArgs
			defer func() { vm.typeArgHandoff = oldTypeArgs }()
			result, err := vm.moduleLoader.CallModuleOverloadedNamed(overloaded.Module, overloaded.Indices, module.Name+"."+methodName, vm.moduleCallArgs(args), names, vm)
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		if class, ok := value.(runtime.BytecodeClass); ok {
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			return vm.dispatchCrossModuleNamedConstruct(instruction, ip, class, args, names, callTypeArgs)
		}
		if _, nativeClass := value.(*runtime.Class); nativeClass || vm.isCallableValue(value) {
			return vm.dispatchNamedCall(instruction, ip, value, "__invoke", args, names)
		}
		return 0, vm.runtimeError(instruction, "%s", runtime.NamedArgsUnsupported)
	}
	if class, ok := receiver.(runtime.BytecodeClass); ok && methodName == "__invoke" && class.Module != vm.moduleName && vm.moduleLoader != nil {
		return vm.dispatchCrossModuleNamedConstruct(instruction, ip, class, args, names, callTypeArgs)
	}
	if class, ok := receiver.(runtime.BytecodeClass); ok && methodName == "__invoke" && (class.Module == vm.moduleName || vm.moduleLoader == nil) {
		result, err := vm.ConstructClassFastNamed(class.Index, args, names, callTypeArgs)
		if err != nil {
			return vm.propagateModuleError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	if class, ok := receiver.(runtime.BytecodeClass); ok && methodName != "__invoke" {
		var result runtime.Value
		var err error
		if class.Module != vm.moduleName && vm.moduleLoader != nil {
			result, err = vm.moduleLoader.CallModuleStaticMethodNamed(class, methodName, vm.moduleCallArgs(args), names, vm)
		} else if len(callTypeArgs) > 0 {
			result, err = vm.CallStaticMethodTyped(class.Index, methodName, args, names, callTypeArgs)
		} else {
			result, err = vm.CallStaticMethodNamed(class.Index, methodName, args, names)
		}
		if err != nil {
			return vm.propagateModuleError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	if variant, ok := receiver.(runtime.EnumVariant); ok && methodName != "__invoke" {
		method, found := vm.resolveEnumMethod(variant.Enum, strings.ToLower(methodName))
		if !found {
			return vm.throwTyped(instruction, ip, "RuntimeError", fmt.Sprintf("unknown method %s.%s", variant.Enum.Name, methodName))
		}
		result, err := vm.callEnumMethod(variant, method, methodName, args, names, vm)
		if err != nil {
			return vm.propagateModuleError(instruction, ip, err)
		}
		vm.push(result)
		return ip, nil
	}
	// Generic callables (reflect targets, native-wrapped functions):
	// order by declared parameter names and dispatch positionally;
	// the callee's own binding fills trailing defaults.
	if methodName == "__invoke" {
		if bound, isFn := receiver.(runtime.Function); isFn && bound.PrimitiveMethod != "" {
			ordered, found, berr := bindCatalogNamedArgs(bound.PrimitiveReceiver, bound.PrimitiveMethod, args, names)
			if !found {
				berr = errors.New(runtime.NamedArgsUnsupported)
			}
			if berr != nil {
				return 0, vm.runtimeError(instruction, "%s", berr.Error())
			}
			result, cerr := vm.callDeferredValueMethod(instruction, bound.PrimitiveReceiver, bound.PrimitiveMethod, ordered)
			if cerr != nil {
				return vm.propagateModuleError(instruction, ip, cerr)
			}
			vm.push(result)
			return ip, nil
		}
		if nativeValue, isFn := receiver.(runtime.Function); isFn && nativeValue.NativeKey != "" {
			ordered, berr := native.BindNativeValueArgs(nativeValue.NativeKey, args, names)
			if berr != nil {
				return 0, vm.runtimeError(instruction, "%s", berr.Error())
			}
			result, cerr := vm.evalNativeCallWithNames(nativeValue.NativeKey, ordered, nil)
			if cerr != nil {
				return vm.propagateModuleError(instruction, ip, cerr)
			}
			vm.push(result)
			return ip, nil
		}
		// A bridge wrapper over a home-chunk function binds names against the real signature, engaging a default for an omitted middle parameter that positional ordering cannot express.
		if bridged, isFn := receiver.(runtime.Function); isFn && bridged.NativeNamed != nil {
			var result runtime.Value
			var cerr error
			if bridged.NativeTyped != nil {
				result, cerr = bridged.NativeTyped(vm, args, names, callTypeArgs)
			} else {
				result, cerr = vm.callNamedAt(int(instruction.Line), bridged, args, names)
			}
			if cerr != nil {
				return vm.propagateModuleError(instruction, ip, cerr)
			}
			vm.push(result)
			return ip, nil
		}
		paramNames, perr := vm.receiverParamNames(instruction, receiver, methodName)
		if perr == nil {
			ordered, oerr := orderNamedByParamNames(methodName, args, names, paramNames)
			if oerr != nil {
				return 0, vm.runtimeError(instruction, "%s", oerr.Error())
			}
			result, cerr := vm.callCallable(receiver, ordered)
			if cerr != nil {
				return vm.propagateModuleError(instruction, ip, cerr)
			}
			vm.push(result)
			return ip, nil
		}
	}
	if class, ok := receiver.(*runtime.Class); ok && methodName != "__invoke" && !runtime.IsBuiltinErrorClassValue(class) && len(class.StaticMethods[strings.ToLower(methodName)]) == 0 {
		return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodOn(receiver, methodName).Error())
	}
	return 0, vm.runtimeError(instruction, "%s", runtime.NamedArgsUnsupported)
}

func (vm *VM) dispatchNamedInstanceCall(instruction Instruction, ip int, instance *runtime.Instance, methodName string, args []runtime.Value, names, callTypeArgs []string) (int, error) {
	if native.HasNames(names) && vm.inheritsBuiltinErrorMethod(instance, methodName) {
		return 0, vm.runtimeError(instruction, "%s", runtime.NamedArgsUnsupported)
	}
	if native.HasNames(names) && runtime.IsBuiltinClass(instance.Class) {
		if methods := instance.Class.Methods[strings.ToLower(methodName)]; len(methods) > 0 && methods[0].Native != nil {
			return 0, vm.runtimeError(instruction, "%s", runtime.NamedArgsUnsupported)
		}
	}
	if instance.Class != nil && instance.Class.Module != vm.moduleName && vm.moduleLoader != nil {
		// Bind names in the home chunk so declared defaults engage, including for an omitted middle parameter that positional ordering cannot express.
		result, cerr := vm.moduleLoader.CallModuleMethodNamed(instance.Class.Module, instance.Class.Name, methodName, instance, args, names, vm)
		if cerr != nil {
			var notFound *runtime.MethodNotFoundError
			if errors.As(cerr, &notFound) && native.HasNames(names) && vm.hasForeignMagic(instance, "__call") {
				hookArgs, herr := vm.magicHookArgs(instance.Class.Module, instance.Class.Name, instance.Class.Name, methodName, "__call", false, args, names)
				if herr != nil {
					return vm.propagateModuleError(instruction, ip, herr)
				}
				return vm.callForeignMagic(instruction, ip, instance, "__call", hookArgs, nil)
			}
			return vm.propagateModuleError(instruction, ip, cerr)
		}
		vm.push(result)
		return ip, nil
	}
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		return 0, vm.runtimeError(instruction, "unknown class %s", instance.Class.Name)
	}
	indices, ok := vm.lookupMethod(classInfo, methodName)
	if !ok {
		if result, handled, cerr := vm.callInterfaceDefaultAs(classInfo.Name, instance, methodName, args, names); handled {
			if cerr != nil {
				return vm.propagateModuleError(instruction, ip, cerr)
			}
			vm.push(result)
			return ip, nil
		}
		if module, parentClass, mok := vm.crossModuleBoundary(classInfo); mok && vm.moduleLoader != nil {
			if _, lerr := vm.moduleLoader.LoadModule(module, module); lerr == nil {
				result, cerr := vm.moduleLoader.CallParentInModuleNamed(module, parentClass, methodName, instance, args, names, nil, vm)
				var notFound *runtime.MethodNotFoundError
				if cerr == nil || !errors.As(cerr, &notFound) {
					if cerr != nil {
						return vm.propagateModuleError(instruction, ip, cerr)
					}
					vm.push(result)
					return ip, nil
				}
			}
		}
		if value, handled, merr := native.ErrorInstanceMethod(instance, methodName, args); handled && !native.HasNames(names) {
			if merr != nil {
				return 0, vm.callPropagate(instruction, merr)
			}
			vm.push(value)
			return ip, nil
		}
		if native.HasNames(names) && (len(vm.OverloadSignatures(classInfo.Name, "__call", false)) > 0 || vm.hasInterfaceDefault(classInfo, "__call") || vm.hasForeignMagic(instance, "__call")) {
			hookArgs, herr := vm.magicHookArgs(vm.moduleName, classInfo.Name, instance.Class.Name, methodName, "__call", false, args, names)
			if herr != nil {
				return vm.propagateModuleError(instruction, ip, herr)
			}
			vm.literalHandoff = nil
			return vm.callLocalMagic(instruction, ip, classInfo, instance, hookArgs)
		}
		return vm.throwTyped(instruction, ip, "RuntimeError", vm.missingMemberMessage(instance, methodName, fmt.Sprintf("unknown method %s.%s", instance.Class.Name, methodName), false))
	}
	literals := vm.takeLiterals()
	if len(literals) > 0 {
		literals = vm.namedLiteralTie(instruction, classInfo, indices, methodName, args, names, literals, callTypeArgs)
	}
	if result, ferr, foreign := vm.callForeignTakingNamed(classInfo, indices, instance, methodName, args, names, nil, literals); foreign {
		if ferr != nil {
			return vm.propagateModuleError(instruction, ip, ferr)
		}
		vm.push(result)
		return ip, nil
	}
	functionIndex, ordered, err := vm.selectNamedLiterals(instruction, receiverOverload(instance, methodName), indices, args, names, literals, 1, receiverTypes{instance}, callTypeArgs)
	if err != nil {
		if result, ferr, foreign := vm.callForeignNamedOverload(classInfo, instance, methodName, args, names, nil); foreign {
			if ferr != nil {
				return vm.propagateModuleError(instruction, ip, ferr)
			}
			vm.push(result)
			return ip, nil
		}
		return 0, err
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if b := vm.explicitTypeArgBindings(&vm.curMod.Chunk.Functions[functionIndex], callTypeArgs); len(b) > 0 {
		vm.pendingTypeBindings = b
	}
	if decorated, ok := vm.decoratedFunc(functionIndex); ok {
		if vm.curMod.Chunk.Functions[functionIndex].Async && !vm.syncMode {
			vm.push(vm.startDecoratedAsync(decorated, ordered, instance, functionIndex, vm.curMod.Chunk.Functions[functionIndex].Name))
			return ip, nil
		}
		result, err := vm.callDecoratedMethod(functionIndex, decorated, ordered, instance)
		if err != nil {
			return vm.propagateDecoratedCallbackError(instruction, ip, err, vm.curMod.Chunk.Functions[functionIndex].Name)
		}
		vm.push(result)
		return ip, nil
	}
	callArgs := append([]runtime.Value{instance}, ordered...)
	if task, ok := vm.startAsyncMethod(functionIndex, callArgs); ok {
		vm.push(task)
		return ip, nil
	}
	if vm.curMod.Chunk.Functions[functionIndex].IsGenerator && !vm.generatorExecution {
		vm.push(vm.lazyGenerator(functionIndex, callArgs))
		return ip, nil
	}
	depth := len(vm.frames)
	nextIP, err := vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], callArgs, nil)
	if err != nil {
		return 0, err
	}
	if len(vm.frames) > depth {
		vm.inheritTypeBindings(vm.instanceBindingsFor(&vm.curMod.Chunk.Functions[functionIndex], instance))
	}
	return nextIP, nil
}

func (vm *VM) callBuiltinParentMethod(classInfo *ClassInfo, instance *runtime.Instance, name string, args []runtime.Value) (runtime.Value, bool, error) {
	if vm.inheritsBuiltinErrorMethodIn(classInfo, instance, name) {
		value, handled, err := native.ErrorInstanceMethod(instance, name, args)
		return value, handled, err
	}
	if !isBuiltinTestMethod(name) || !vm.hasTestAncestor(classInfo) {
		return nil, false, nil
	}
	if strings.EqualFold(name, "assertThrows") {
		value, err := runtime.WithAssertionMessage(name, args, 2, vm.assertThrowsImpl)
		return value, true, err
	}
	if strings.EqualFold(name, "assertThrowsOf") {
		value, err := runtime.WithAssertionMessage(name, args, 3, vm.assertThrowsOfImpl)
		return value, true, err
	}
	return runtime.RunTestAssertion(name, args)
}

func isBuiltinTestMethod(name string) bool {
	return strings.EqualFold(name, "assertThrows") || strings.EqualFold(name, "assertThrowsOf") || runtime.IsTestAssertionName(name)
}

func isContainerValue(value runtime.Value) bool {
	switch value.(type) {
	case *runtime.List, runtime.Dict, runtime.Set:
		return true
	}
	return false
}

// callOverloadedNamed calls the form of set that the named arguments select in its home chunk.
func (vm *VM) callOverloadedNamed(set runtime.OverloadedFunction, args []runtime.Value, names, typeArgs []string) (runtime.Value, error) {
	if set.Module != vm.moduleName && vm.moduleLoader != nil {
		return vm.moduleLoader.CallModuleOverloadedNamed(set.Module, set.Indices, set.Name, args, names, vm)
	}
	literals := vm.literalHandoff
	vm.literalHandoff = nil
	vm.typeNamedLiterals(set.Indices, 0, args, names, literals, nil)
	return vm.CallOverloadedFastNamed(set.Indices, set.Name, args, names, vm, typeArgs)
}

// pushAccepted appends value when the list takes it; otherwise it changes nothing, and the general call raises the error.
func (vm *VM) pushAccepted(list *runtime.List, value runtime.VMValue) bool {
	if list.Frozen {
		return false
	}
	boxed := value.ToValue()
	if tags := runtime.CollectionElementTypes(list); len(tags) > 0 && !(len(tags) == 1 && plainElement(tags[0], value)) && !vm.collectionWriteMatches(list, 0, boxed) {
		return false
	}
	locked := vm.lockProgramWrite()
	list.Append(boxed)
	runtime.UnlockProgramWrite(locked)
	return true
}

func plainElement(tag string, value runtime.VMValue) bool {
	switch tag {
	case "int":
		return value.Kind == runtime.VMKindSmallInt
	case "string":
		_, ok := vmStringArg(value)
		return ok
	}
	return false
}
