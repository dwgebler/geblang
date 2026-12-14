package bytecode

import (
	"geblang/internal/profiling"
	"geblang/internal/runtime"
)

// leanSite caches a call site whose callee can be entered without the generic call chain; fn pins the chunk it was resolved in.
type leanSite struct {
	ip          int
	fn          *FunctionInfo
	entry       int
	intMask     uint64
	literalSafe bool
	ok          bool
}

type leanSiteCache [methodSiteCacheSize]leanSite

// leanClosureCall enters a same-module closure or function value called through __invoke as the generic path would; ok is false for any other shape.
func (vm *VM) leanClosureCall(instruction *Instruction, ip int) (int, bool) {
	argc := int(instruction.Operands[1])
	base := len(vm.stack) - 1 - argc
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed || vm.pendingCallTypeArgs != nil || vm.forwardThis != nil || vm.frameLabels != nil || len(vm.pendingTypeBindings) > 0 {
		return 0, false
	}
	closure, ok := vm.stack[base].Boxed.(runtime.BytecodeClosure)
	if !ok || closure.Module != vm.moduleName || len(closure.TypeBindings) > 0 || closure.FunctionIndex < 0 || int(closure.FunctionIndex) >= len(vm.curMod.Chunk.Functions) {
		return 0, false
	}
	fn := &vm.curMod.Chunk.Functions[closure.FunctionIndex]
	if vm.leanSites == nil {
		vm.leanSites = new(leanSiteCache)
	}
	site := &vm.leanSites[ip&(methodSiteCacheSize-1)]
	if site.ip != ip || site.fn != fn {
		vm.fillLeanClosureSite(site, instruction, ip, fn, argc)
	}
	upvalues := len(closure.Upvalues)
	if !site.ok || upvalues != int(fn.UpvalueCount) || (vm.pendingLiteralArgs != nil && !site.literalSafe) || profiling.Active.Load() || runtime.MethodPatchesActive() {
		return 0, false
	}
	if len(vm.decoratedFuncs) > 0 {
		if _, decorated := vm.decoratedFuncs[closure.FunctionIndex]; decorated {
			return 0, false
		}
	}
	args := vm.stack[base+1:]
	for i := range args {
		if site.intMask&(1<<uint(upvalues+i)) != 0 && args[i].Kind != runtime.VMKindSmallInt {
			return 0, false
		}
	}
	if vm.callDepth() >= int(vm.maxCallDepth.Load()) {
		return 0, false
	}
	vm.pendingLiteralArgs = nil
	bp := vm.pushLeanFrame(fn, ip, instruction.Line)
	locals := vm.localsStack[bp : bp+upvalues+argc]
	for i, upvalue := range closure.Upvalues {
		locals[i] = runtime.VMValueFromValue(upvalue)
	}
	copy(locals[upvalues:], args)
	if fn.Name == "<closure>" && closure.Name != "<closure>" && closure.Name != "" {
		vm.frames[len(vm.frames)-1].functionName = closure.Name
	}
	releaseBoxed(vm.stack[base:])
	vm.stack = vm.stack[:base]
	return site.entry - 1, true
}

func (vm *VM) fillLeanClosureSite(site *leanSite, instruction *Instruction, ip int, fn *FunctionInfo, argc int) {
	*site = leanSite{ip: ip, fn: fn}
	name, ok := vm.constantValue(instruction.Operands[0]).(runtime.String)
	if !ok || name.Value != "__invoke" || argc+int(fn.UpvalueCount) > 64 {
		return
	}
	direct, literalSafe := vm.closureSiteDirect(fn, argc)
	if !direct || !fn.simpleEntry || fn.paramWiden != nil {
		return
	}
	for i, paramType := range fn.ParamTypes {
		if paramType == "" {
			continue
		}
		if i < int(fn.UpvalueCount) {
			return
		}
		// Any other declared type sends the generic path through a check that also clears collectionParamsBound.
		if i >= len(fn.paramTypeSpecs) || fn.paramTypeSpecs[i].kind != vmTypeInt {
			return
		}
		site.intMask |= 1 << uint(i)
	}
	site.entry = int(fn.Entry)
	if site.entry < len(vm.curMod.Chunk.Instructions) && vm.curMod.Chunk.Instructions[site.entry].Op == OpBindCollectionParams {
		site.entry++
	}
	site.literalSafe = literalSafe
	site.ok = true
}

// pushLeanFrame pushes fn's frame as enterFunctionVMValueProven does for a simple entry with validated arguments, returning its base pointer.
func (vm *VM) pushLeanFrame(fn *FunctionInfo, ip int, line int32) int {
	if len(vm.frames) == cap(vm.frames) {
		grown := make([]callFrame, len(vm.frames), cap(vm.frames)*2)
		copy(grown, vm.frames)
		vm.frames = grown
	}
	vm.frames = vm.frames[:len(vm.frames)+1]
	depth := len(vm.frames)
	if depth > vm.framesHigh {
		vm.framesHigh = depth
	}
	vm.syncMode = false
	frame := &vm.frames[depth-1]
	frame.returnIP = ip
	frame.returnOverride = nil
	frame.functionName = fn.Name
	frame.meta = fn.frameMeta
	frame.collectionParamsBound = true
	frame.returnBindings = nil
	frame.callLine = int(line)
	frame.tailRepeat = 0
	frame.tailCallLine = 0
	frame.tailTotal = 0
	if depth > 1 {
		frame.tailTotal = vm.frames[depth-2].tailTotal
	}
	frame.negateReturn = false
	frame.ownBridgedReturn = false
	frame.isImmutableClass = false
	frame.immutableFieldsToLock = nil
	frame.lockInstance = nil
	frame.constraintInstance = nil
	frame.isDestructibleConstructor = false
	frame.shared = false
	frame.generator = nil
	frame.typeBindings = nil
	if depth < cap(vm.defers) {
		vm.defers = vm.defers[:depth+1]
		vm.defers[depth] = vm.defers[depth][:0]
	} else {
		vm.defers = append(vm.defers, nil)
	}
	bp := len(vm.localsStack)
	frame.basePointer = bp
	frame.localCount = int(fn.LocalCount)
	vm.currentFrameBP = bp
	vm.ensureLocalsStackFrom(bp+frame.localCount, bp+len(fn.ParamSlots))
	return bp
}

// markLeanEntry flags the functions the lean entries may push a frame for.
func markLeanEntry(f *FunctionInfo, instructions []Instruction) {
	f.leanShape, f.leanEntry, f.leanIntMask = false, false, 0
	entry := int(f.Entry)
	if !f.simpleEntry || f.paramWiden != nil || f.Variadic || f.Async || f.IsGenerator || f.DefaultOwner != "" || len(f.ParamSlots) > 64 || entry < 0 || entry >= len(instructions) || instructions[entry].Op == OpBindCollectionParams {
		return
	}
	f.leanShape = true
	var mask uint64
	for i, paramType := range f.ParamTypes {
		if paramType == "" {
			continue
		}
		if i >= len(f.paramTypeSpecs) || f.paramTypeSpecs[i].kind != vmTypeInt {
			return
		}
		mask |= 1 << uint(i)
	}
	f.leanEntry, f.leanIntMask = true, mask
}

// enterLeanLeased enters fn on a leased worker with args copied from the caller's stack; ok is false when the generic entry must run.
func (vm *VM) enterLeanLeased(fn *FunctionInfo, args []runtime.VMValue) (int, bool) {
	if !fn.leanEntry || len(args) != len(fn.ParamSlots) || vm.forwardThis != nil || vm.frameLabels != nil || len(vm.pendingTypeBindings) > 0 || profiling.Active.Load() || runtime.MethodPatchesActive() {
		return 0, false
	}
	for i := range args {
		if fn.leanIntMask&(1<<uint(i)) != 0 && args[i].Kind != runtime.VMKindSmallInt {
			return 0, false
		}
	}
	if vm.callDepth() >= int(vm.maxCallDepth.Load()) {
		return 0, false
	}
	bp := vm.pushLeanFrame(fn, 0, 0)
	copy(vm.localsStack[bp:bp+len(args)], args)
	return int(fn.Entry) - 1, true
}

// enterLeanMethod enters fn with the receiver and its arguments at stack[base:], as startStackArgs would for a receiver without type bindings; ok is false when the generic entry must run.
func (vm *VM) enterLeanMethod(fn *FunctionInfo, instance *runtime.Instance, base int, ip int, line int32) (int, bool) {
	if !fn.leanEntry || len(instance.TypeBindings) > 0 || vm.forwardThis != nil || vm.frameLabels != nil || len(vm.pendingTypeBindings) > 0 || profiling.Active.Load() || runtime.MethodPatchesActive() {
		return 0, false
	}
	args := vm.stack[base:]
	if len(args) != len(fn.ParamSlots) {
		return 0, false
	}
	for i := 1; i < len(args); i++ {
		if fn.leanIntMask&(1<<uint(i)) != 0 && args[i].Kind != runtime.VMKindSmallInt {
			return 0, false
		}
	}
	if vm.callDepth() >= int(vm.maxCallDepth.Load()) {
		return 0, false
	}
	bp := vm.pushLeanFrame(fn, ip, line)
	copy(vm.localsStack[bp:bp+len(args)], args)
	releaseBoxed(args)
	vm.stack = vm.stack[:base]
	return int(fn.Entry) - 1, true
}

// enterLeanConstructor enters a constructor whose arguments overload selection already checked, on the instance in callBuf[0]; ok is false when the generic entry must run.
func (vm *VM) enterLeanConstructor(fn *FunctionInfo, callBuf []runtime.Value, returnOverride runtime.Value, ip int, line int32) (int, bool) {
	if !fn.leanShape || len(callBuf) != len(fn.ParamSlots) || vm.forwardThis != nil || vm.frameLabels != nil || len(vm.pendingTypeBindings) > 0 || profiling.Active.Load() || runtime.MethodPatchesActive() {
		return 0, false
	}
	if vm.callDepth() >= int(vm.maxCallDepth.Load()) {
		return 0, false
	}
	bp := vm.pushLeanFrame(fn, ip, line)
	vm.frames[len(vm.frames)-1].returnOverride = returnOverride
	for i, value := range callBuf {
		vm.localsStack[bp+i] = runtime.VMValueFromValue(value)
	}
	return int(fn.Entry) - 1, true
}
