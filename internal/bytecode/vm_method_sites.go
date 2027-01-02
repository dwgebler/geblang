package bytecode

import (
	"strings"
	"unsafe"

	"geblang/internal/runtime"
)

const methodSiteCacheSize = 256

type methodSite struct {
	class *runtime.Class
	name  string
	ip    int
	argc  int
	index int64
	// literalSafe: no parameter could widen an int literal argument.
	literalSafe bool
	// exact: a cross-module ancestor may hold an overload taking the int as-is.
	exact bool
	// closure and methodValue mark sites resolved for a closure or bound method value; index is then the function entered.
	closure     bool
	methodValue bool
	direct      bool
}

// methodSiteCache is per VM, so worker VMs running in parallel never share it.
type methodSiteCache [methodSiteCacheSize]methodSite

type guardSite struct {
	ip    int
	info  *ClassInfo
	class *runtime.Class
}

// guardSiteCache is reset whenever the VM's module name or loader changes.
type guardSiteCache [methodSiteCacheSize]guardSite

// guardedClassMatches reports a receiver whose class is exactly this module's class at classIndex.
func (vm *VM) guardedClassMatches(class *runtime.Class, classIndex int64, ip int) bool {
	info := &vm.curMod.Chunk.Classes[classIndex]
	if sites := vm.guardSites; sites != nil {
		if site := &sites[ip&(methodSiteCacheSize-1)]; site.ip == ip && site.info == info && class == site.class && class != nil {
			return true
		}
	}
	return vm.guardedClassMatchesSlow(class, classIndex, info, ip)
}

func (vm *VM) guardedClassMatchesSlow(class *runtime.Class, classIndex int64, info *ClassInfo, ip int) bool {
	if vm.guardSites == nil {
		vm.guardSites = new(guardSiteCache)
	}
	site := &vm.guardSites[ip&(methodSiteCacheSize-1)]
	if site.ip != ip || site.info != info {
		*site = guardSite{ip: ip, info: info}
		// Only loader-backed VMs share one class value per chunk class; others build one per construction.
		if vm.moduleLoader != nil && vm.chunk.sharedMeta != nil {
			if shared := vm.RuntimeClassValue(classIndex); shared != nil && shared.Module == vm.moduleName && shared.Name == info.Name {
				site.class = shared
			}
		}
	}
	// Isolated copies carry a cloned class, so a pointer miss still compares by identity names.
	return class == site.class || (class.Module == vm.moduleName && class.Name == info.Name)
}

func (vm *VM) fillMethodSite(site *methodSite, instance *runtime.Instance, ip int, name string, nameIndex int64, argc int) {
	*site = methodSite{class: instance.Class, name: name, ip: ip, argc: argc, index: -1}
	index, ok := vm.resolveMethodSite(instance.Class.Name, name, nameIndex, argc)
	if !ok {
		return
	}
	site.index, site.literalSafe = index, vm.literalsNeverWiden(&vm.curMod.Chunk.Functions[index], 1)
	if classInfo, ok := vm.classInfo(instance.Class.Name); ok {
		site.exact = vm.hasForeignAncestor(classInfo)
	}
}

// fastMethodCall enters a plain method on a same-module instance with its arguments left on the stack; handled is false when the generic path must run.
func (vm *VM) fastMethodCall(instruction Instruction, ip int, name string, nameIndex int64, argc int, literals []bool) (next int, err error, handled bool) {
	base := len(vm.stack) - 1 - argc
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed {
		return 0, nil, false
	}
	instance, ok := vm.stack[base].Boxed.(*runtime.Instance)
	if !ok || instance.Class == nil || instance.Class.Module != vm.moduleName || !(vm.decoratorsApplied || vm.applyingDecorators) {
		return 0, nil, false
	}
	if vm.methodSites == nil {
		vm.methodSites = new(methodSiteCache)
	}
	site := &vm.methodSites[ip&(methodSiteCacheSize-1)]
	if site.ip != ip || site.class != instance.Class || site.argc != argc || site.name != name {
		vm.fillMethodSite(site, instance, ip, name, nameIndex, argc)
	}
	if site.index < 0 {
		return 0, nil, false
	}
	if literals != nil && (!site.literalSafe || instance.HasTypeBindings()) {
		return 0, nil, false
	}
	function := &vm.curMod.Chunk.Functions[site.index]
	if function.requiresParamValidation && instance.HasTypeBindings() {
		return 0, nil, false
	}
	if len(vm.decoratedFuncs) > 0 {
		if _, decorated := vm.decoratedFuncs[site.index]; decorated {
			return 0, nil, false
		}
	}
	if !vm.stackArgsFit(function, vm.stack[base+1:], 1, !site.exact) {
		return 0, nil, false
	}
	if next, ok := vm.enterLeanMethod(function, instance, base, ip, instruction.Line); ok {
		return next, nil, true
	}
	stackArgs := vm.stack[base:]
	vm.stack = vm.stack[:base]
	depth := len(vm.frames)
	next, err = vm.enterStackArgs(instruction, ip, function, stackArgs, true)
	if err != nil {
		return 0, err, true
	}
	if len(vm.frames) > depth {
		vm.inheritTypeBindings(vm.instanceBindingsFor(function, instance))
	}
	return next, nil, true
}

// resolveMethodSite picks the lone local overload a site may enter directly; once its arguments match exactly, no cross-module ancestor overload can claim the call.
func (vm *VM) resolveMethodSite(className, name string, nameIndex int64, argc int) (int64, bool) {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return 0, false
	}
	indices, ok := vm.lookupMethodLower(classInfo, vm.lowerConstantName(nameIndex, name))
	if !ok || len(indices) != 1 {
		return 0, false
	}
	index := indices[0]
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return 0, false
	}
	fn := &vm.curMod.Chunk.Functions[index]
	if fn.Async || fn.IsGenerator || fn.Variadic || fn.SharesParentFrame || fn.DefaultOwner != "" || len(fn.TypeParameters) > 0 || len(fn.ParamSlots) != argc+1 || len(fn.ParamNames) == 0 || fn.ParamNames[0] != "this" || fn.isCompiledConstructor() {
		return 0, false
	}
	return index, true
}

func (vm *VM) literalsNeverWiden(function *FunctionInfo, first int) bool {
	for _, paramType := range function.ParamTypes[min(first, len(function.ParamTypes)):] {
		if !intLiteralNeverWidens(strings.TrimPrefix(vm.expandTypeAliases(paramType), "?"), nil) {
			return false
		}
	}
	return true
}

// stackArgsMatch is runtimeArgumentsMatchWith(function, args, 1, nil) over stack values.
func (vm *VM) stackArgsMatch(function *FunctionInfo, args []runtime.VMValue) bool {
	return vm.stackArgsMatchFrom(function, args, 1)
}

func (vm *VM) stackArgsMatchFrom(function *FunctionInfo, args []runtime.VMValue, first int) bool {
	return vm.stackArgsFit(function, args, first, true)
}

func (vm *VM) stackArgsFit(function *FunctionInfo, args []runtime.VMValue, first int, widen bool) bool {
	if len(function.ParamTypes) == 0 {
		return true
	}
	typeParams := function.matchTypeParams
	for i := range args {
		position := i + first
		if position >= len(function.ParamTypes) {
			return false
		}
		var spec vmTypeSpec
		if position < len(function.paramTypeSpecs) && function.paramTypeSpecs[position].raw != "" {
			spec = function.paramTypeSpecs[position]
		} else {
			spec = vm.typeSpec(function.ParamTypes[position])
		}
		if spec.kind == vmTypeAny || (spec.kind == vmTypeInt && args[i].Kind == runtime.VMKindSmallInt) {
			continue
		}
		value := args[i].ToValue()
		if isPendingDefault(value) {
			continue
		}
		if !vm.matchValueToTypeSpecWith(typeParams, nil, value, spec) && !(widen && intArgWidens(function, position, value)) {
			return false
		}
	}
	return true
}

// moduleFunctionCall is the generic path's `alias.fn(args)` branch for a plain exported function, taken before the receiver type checks; handled is false for every other shape.
func (vm *VM) moduleFunctionCall(instruction Instruction, ip int, name string, argc int, literals []bool) (next int, err error, handled bool) {
	base := len(vm.stack) - 1 - argc
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed || vm.moduleLoader == nil || name == "__invoke" {
		return 0, nil, false
	}
	module, ok := vm.stack[base].Boxed.(*runtime.Module)
	if !ok {
		return 0, nil, false
	}
	value, ok := vm.moduleExport(module, name)
	if !ok {
		return 0, nil, false
	}
	switch class := value.(type) {
	case runtime.BytecodeClass:
		next, err = vm.constructImportedClass(instruction, ip, &class, base, literals)
		return next, err, true
	}
	function, ok := value.(runtime.BytecodeFunction)
	if !ok || (function.Async && !vm.syncMode) {
		return 0, nil, false
	}
	if next, err, handled := vm.leasedModuleCall(instruction, ip, &function, base, argc, literals); handled {
		return next, err, true
	}
	args := make([]runtime.Value, argc)
	for i := range args {
		args[i] = vm.stack[base+1+i].ToValue()
	}
	vm.truncateStackRange(base)
	vm.literalHandoff = literals
	result, err := vm.moduleLoader.CallModuleFunction(function, vm.moduleCallArgs(args), vm)
	vm.literalHandoff = nil
	if err != nil {
		next, err = vm.propagateModuleError(instruction, ip, err)
		return next, err, true
	}
	vm.push(result)
	return ip, nil, true
}

// constructImportedClass constructs a class of another module without the large frame of the generic path; the arguments start above base.
func (vm *VM) constructImportedClass(instruction Instruction, ip int, class *runtime.BytecodeClass, base int, literals []bool) (int, error) {
	args := make([]runtime.Value, len(vm.stack)-base-1)
	for i := range args {
		args[i] = vm.stack[base+1+i].ToValue()
	}
	vm.truncateStackRange(base)
	if vm.curMod.expecting.has(instruction.Operands[0]) {
		vm.pendingReturn = vm.returnSiteOf(instruction)
	}
	vm.literalHandoff = literals
	result, err := vm.moduleLoader.ConstructModuleClass(*class, vm.moduleCallArgs(args), nil, vm)
	vm.literalHandoff, vm.pendingReturn = nil, returnSite{}
	if err != nil {
		return vm.propagateModuleError(instruction, ip, err)
	}
	vm.push(result)
	return ip, nil
}

const hostedMethodCacheSize = 64

// hostedMethod caches CallMethodFast's lookup for one class and method on this VM's chunk; index < 0 marks a shape the generic path must take.
type hostedMethod struct {
	class       *runtime.Class
	name        string
	functions   *FunctionInfo
	index       int64
	literalSafe bool
}

// hostedMethodCache is per VM; a pooled worker keeps it across calls since its chunk never changes.
type hostedMethodCache [hostedMethodCacheSize]hostedMethod

func receiverArgs(instance *runtime.Instance, args []runtime.Value) []runtime.Value {
	callArgs := make([]runtime.Value, len(args)+1)
	callArgs[0] = instance
	copy(callArgs[1:], args)
	return callArgs
}

// hostedMethodCall enters a lone, undecorated method of a class with no cross-module ancestor directly, as methodDirectIndex would, without repeating its lookups.
func (vm *VM) hostedMethodCall(instance *runtime.Instance, name string, args []runtime.Value) (runtime.Value, error, bool) {
	functions := vm.curMod.Chunk.Functions
	if instance.Class == nil || len(functions) == 0 {
		return nil, nil, false
	}
	if vm.hostedMethods == nil {
		vm.hostedMethods = new(hostedMethodCache)
	}
	site := &vm.hostedMethods[(uintptr(unsafe.Pointer(instance.Class))>>4^uintptr(len(name)))&(hostedMethodCacheSize-1)]
	if site.class != instance.Class || site.name != name || site.functions != &functions[0] {
		*site = hostedMethod{class: instance.Class, name: name, functions: &functions[0], index: -1}
		site.index, site.literalSafe = vm.resolveHostedMethod(instance.Class.Name, name)
	}
	if site.index < 0 {
		return nil, nil, false
	}
	if vm.pendingLiteralArgs != nil && (!site.literalSafe || instance.HasTypeBindings()) {
		return nil, nil, false
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return nil, nil, false
	}
	if _, decorated := vm.decoratedFuncs[site.index]; decorated {
		return nil, nil, false
	}
	function := &functions[site.index]
	min, max, variadic := bytecodeFunctionArityRange(function, 1)
	if len(args) < min || (!variadic && len(args) > max) || !vm.runtimeArgumentsMatchWith(function, args, 1, nil) {
		return nil, nil, false
	}
	// Typing a literal no parameter can widen is a no-op, so the mask is just consumed.
	vm.pendingLiteralArgs = nil
	result, err := vm.executeFunctionDirect(site.index, receiverArgs(instance, args))
	return result, err, true
}

func (vm *VM) resolveHostedMethod(className, name string) (int64, bool) {
	classInfo, ok := vm.classInfo(className)
	if !ok || vm.hasForeignAncestor(classInfo) {
		return -1, false
	}
	indices, ok := vm.lookupMethod(classInfo, name)
	if !ok || len(indices) != 1 {
		return -1, false
	}
	index := indices[0]
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return -1, false
	}
	function := &vm.curMod.Chunk.Functions[index]
	if function.IsGenerator || function.Async {
		return -1, false
	}
	return index, vm.literalsNeverWiden(function, 1)
}

// fastValueCall enters the function behind a called value; handled is false when the generic path must run.
func (vm *VM) fastValueCall(instruction Instruction, ip int, nameIndex int64, argc int, literals []bool) (next int, err error, handled bool) {
	base := len(vm.stack) - 1 - argc
	if base < 0 {
		return 0, nil, false
	}
	switch callee := vm.stack[base].Boxed.(type) {
	case runtime.BytecodeClass:
		if callee.Module == vm.moduleName || vm.moduleLoader == nil || holdsFunction(vm.stack[base+1:]) {
			return 0, nil, false
		}
		next, err = vm.constructImportedClass(instruction, ip, &callee, base, literals)
		return next, err, true
	case *runtime.Instance:
		return vm.fastMethodCall(instruction, ip, "__invoke", nameIndex, argc, literals)
	case runtime.Function:
		return vm.fastMethodValueCall(instruction, ip, argc, literals)
	case runtime.BytecodeClosure:
		if next, err, handled = vm.fastClosureCall(instruction, ip, argc, literals); handled {
			return next, err, true
		}
	}
	return vm.leasedValueCall(instruction, ip, argc, literals)
}

// holdsFunction reports an argument that the generic path may have to bind to the calling VM.
func holdsFunction(args []runtime.VMValue) bool {
	for i := range args {
		if _, ok := args[i].Boxed.(runtime.Function); ok {
			return true
		}
	}
	return false
}

func (vm *VM) closureSite(ip int, index int64, argc int) *methodSite {
	if vm.methodSites == nil {
		vm.methodSites = new(methodSiteCache)
	}
	site := &vm.methodSites[ip&(methodSiteCacheSize-1)]
	if site.ip != ip || !site.closure || site.index != index || site.argc != argc {
		*site = methodSite{ip: ip, argc: argc, index: index, closure: true}
		site.direct, site.literalSafe = vm.closureSiteDirect(&vm.curMod.Chunk.Functions[index], argc)
	}
	return site
}

// fastClosureCall enters a plain same-module closure value with its upvalues and arguments laid out on the stack; handled is false when the generic path must run.
func (vm *VM) fastClosureCall(instruction Instruction, ip int, argc int, literals []bool) (next int, err error, handled bool) {
	base := len(vm.stack) - 1 - argc
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed {
		return 0, nil, false
	}
	closure, ok := vm.stack[base].Boxed.(runtime.BytecodeClosure)
	if !ok || closure.Module != vm.moduleName || len(closure.TypeBindings) > 0 || closure.FunctionIndex < 0 || int(closure.FunctionIndex) >= len(vm.curMod.Chunk.Functions) {
		return 0, nil, false
	}
	site := vm.closureSite(ip, closure.FunctionIndex, argc)
	if !site.direct || (literals != nil && !site.literalSafe) {
		return 0, nil, false
	}
	if len(vm.decoratedFuncs) > 0 {
		if _, decorated := vm.decoratedFuncs[closure.FunctionIndex]; decorated {
			return 0, nil, false
		}
	}
	function := &vm.curMod.Chunk.Functions[closure.FunctionIndex]
	upvalues := closure.Upvalues
	if len(upvalues) != int(function.UpvalueCount) {
		return 0, nil, false
	}
	stackArgs := vm.stack[base+1:]
	if len(upvalues) == 0 {
		vm.stack[base].Boxed = nil
	} else {
		for i := 1; i < len(upvalues); i++ {
			vm.stack = append(vm.stack, runtime.VMValue{})
		}
		if len(vm.stack) > vm.stackHigh {
			vm.stackHigh = len(vm.stack)
		}
		copy(vm.stack[base+len(upvalues):], vm.stack[base+1:base+1+argc])
		for i, upvalue := range upvalues {
			vm.stack[base+i] = runtime.VMValueFromValue(upvalue)
		}
		stackArgs = vm.stack[base:]
	}
	vm.stack = vm.stack[:base]
	depth := len(vm.frames)
	next, err = vm.enterStackArgs(instruction, ip, function, stackArgs, false)
	if err != nil {
		return 0, err, true
	}
	if len(vm.frames) > depth && function.Name == "<closure>" && closure.Name != "<closure>" && closure.Name != "" {
		vm.frames[len(vm.frames)-1].functionName = closure.Name
	}
	return next, nil, true
}

// closureSiteDirect reports whether a closure's function takes exactly its upvalues plus argc arguments with no async, generator, variadic or generic handling, and whether its parameters never widen an int literal.
func (vm *VM) closureSiteDirect(fn *FunctionInfo, argc int) (direct, literalSafe bool) {
	upvalues := int(fn.UpvalueCount)
	if fn.Async || fn.IsGenerator || fn.Variadic || fn.SharesParentFrame || fn.DefaultOwner != "" || len(fn.TypeParameters) > 0 || len(fn.ParamSlots) != upvalues+argc {
		return false, false
	}
	literalSafe = true
	for _, paramType := range fn.ParamTypes[min(upvalues, len(fn.ParamTypes)):] {
		if !intLiteralNeverWidens(strings.TrimPrefix(vm.expandTypeAliases(paramType), "?"), nil) {
			literalSafe = false
			break
		}
	}
	return true, literalSafe
}

// methodValueTarget returns the receiver and the function that calling a method value enters directly; the receiver is nil when it cannot.
func (vm *VM) methodValueTarget(boxed runtime.Value, ip, argc int, literals bool) (*runtime.Instance, int64) {
	// A comma-ok assertion zeroes and copies the whole Function struct even when the value is not one.
	switch boxed.(type) {
	case runtime.Function:
	default:
		return nil, 0
	}
	target := boxed.(runtime.Function).MethodTarget
	if target == nil {
		return nil, 0
	}
	instance := target.Instance
	if target.Module != vm.moduleName || instance == nil || instance.HasTypeBindings() || target.Index < 0 || int(target.Index) >= len(vm.curMod.Chunk.Functions) {
		return nil, 0
	}
	// Elsewhere the loader runs the method on a different worker, with that worker's globals.
	if !vm.decoratorsApplied || vm.applyingDecorators || (vm.moduleLoader != nil && !vm.reentryActive && vm.reentryHost != nil) {
		return nil, 0
	}
	if vm.methodSites == nil {
		vm.methodSites = new(methodSiteCache)
	}
	site := &vm.methodSites[ip&(methodSiteCacheSize-1)]
	if site.ip != ip || !site.methodValue || site.index != target.Index || site.argc != argc {
		*site = methodSite{ip: ip, argc: argc, index: target.Index, methodValue: true}
		function := &vm.curMod.Chunk.Functions[target.Index]
		site.direct = methodValueDirect(function, argc)
		site.literalSafe = site.direct && vm.literalsNeverWiden(function, 1)
	}
	if !site.direct || (literals && !site.literalSafe) {
		return nil, 0
	}
	if len(vm.decoratedFuncs) > 0 {
		if _, decorated := vm.decoratedFuncs[target.Index]; decorated {
			return nil, 0
		}
	}
	return instance, target.Index
}

// fastMethodValueCall enters a same-module bound method value's method with the receiver in place of the value; handled is false when the generic path must run.
func (vm *VM) fastMethodValueCall(instruction Instruction, ip int, argc int, literals []bool) (next int, err error, handled bool) {
	base := len(vm.stack) - 1 - argc
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed {
		return 0, nil, false
	}
	instance, index := vm.methodValueTarget(vm.stack[base].Boxed, ip, argc, literals != nil)
	if instance == nil {
		return 0, nil, false
	}
	function := &vm.curMod.Chunk.Functions[index]
	vm.stack[base] = runtime.VMValueFromValue(instance)
	if next, ok := vm.enterLeanMethod(function, instance, base, ip, instruction.Line); ok {
		if vm.moduleLoader != nil {
			vm.frames[len(vm.frames)-1].ownBridgedReturn = true
		}
		return next, nil, true
	}
	stackArgs := vm.stack[base:]
	vm.stack = vm.stack[:base]
	depth := len(vm.frames)
	next, err = vm.enterStackArgs(instruction, ip, function, stackArgs, false)
	if err != nil {
		return 0, err, true
	}
	if vm.moduleLoader != nil {
		if len(vm.frames) > depth {
			vm.frames[len(vm.frames)-1].ownBridgedReturn = true
		} else if top := len(vm.stack) - 1; top >= 0 && vm.stack[top].Kind == runtime.VMKindBoxed {
			vm.stack[top] = runtime.VMValueFromValue(vm.OwnBridgedValue(vm.stack[top].Boxed))
		}
	}
	return next, nil, true
}

func methodValueDirect(fn *FunctionInfo, argc int) bool {
	return !fn.Async && !fn.IsGenerator && !fn.Variadic && !fn.SharesParentFrame && fn.DefaultOwner == "" && len(fn.TypeParameters) == 0 && len(fn.ParamSlots) == argc+1 && len(fn.ParamNames) > 0 && fn.ParamNames[0] == "this" && !fn.isCompiledConstructor()
}
