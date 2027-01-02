package bytecode

import (
	"fmt"
	"math"

	"geblang/internal/runtime"
)

// CompiledAt is a place in a function that compiled code has to leave. Handlers holds pairs of a try's handler and the operands below it.
type CompiledAt struct {
	Fn, IP, Locals int
	Handlers       []int
}

// CompiledFailed reports whether the call that just returned false ran, and so left an error or a result of another type.
func (vm *VM) CompiledFailed() bool {
	return vm.native != nil && (vm.native.err != nil || vm.native.odd)
}

// CompiledFinish runs the rest of a function on the VM, from the instruction at at.IP; values are its locals and then its operands.
func (vm *VM) CompiledFinish(at CompiledAt, d int, values ...runtime.VMValue) (runtime.VMValue, bool) {
	return vm.finishFunction(&at, d, false, values)
}

// CompiledAfter goes on after the call at at.IP returned false: an error looks for a handler in this function.
func (vm *VM) CompiledAfter(at CompiledAt, d int, values ...runtime.VMValue) (runtime.VMValue, bool) {
	if vm.native.err != nil && len(at.Handlers) == 0 {
		return runtime.VMValueNull, false
	}
	return vm.finishFunction(&at, d, true, values)
}

func (vm *VM) finishFunction(at *CompiledAt, d int, after bool, values []runtime.VMValue) (runtime.VMValue, bool) {
	native := vm.nativeState()
	code := &vm.curMod.Chunk
	// The frame pushed below stands for a call that d already counts.
	depth := vm.reserveDepth(d + 1)
	saved := vm.enterWorkerRun()
	baseline, base, mark := len(vm.frames), len(vm.stack), vm.mark(false, 0)
	vm.pushLeanFrame(&vm.curMod.Chunk.Functions[at.Fn], 0, 0)
	if code.at(at.IP).Op == OpBindCollectionParams {
		vm.frames[baseline].collectionParamsBound = false
	}
	copy(vm.localsStack[vm.currentFrameBP:], values[:at.Locals])
	for i := 0; i < len(at.Handlers); i += 2 {
		vm.exceptionHandlers = append(vm.exceptionHandlers, exceptionHandler{handlerIP: at.Handlers[i], frameDepth: len(vm.frames), stackDepth: base + at.Handlers[i+1], localsStackDepth: len(vm.localsStack)})
	}
	for _, value := range values[at.Locals:] {
		vm.pushVM(value)
	}
	ip := at.IP
	var err error
	switch {
	case after && native.err != nil:
		err, native.err = native.err, nil
		ip, err = vm.catchCompiled(*code.at(ip), ip, err)
		ip++
	case after:
		vm.pushVM(native.takeOdd())
		ip++
	}
	result, ok := vm.runToExit(ip, baseline, err)
	native.unmark(mark)
	vm.exitDirectRun(&saved)
	if len(vm.stack) > base {
		vm.truncateStack(base)
	}
	vm.restoreCallDepth(depth)
	return result, ok
}

// runToExit runs from ip until the frame at baseline returns, and takes its result.
func (vm *VM) runToExit(ip, baseline int, err error) (runtime.VMValue, bool) {
	if err == nil && vm.curMod.Chunk.Instructions[ip].Op == opCompiled {
		ip, err = vm.runOne(ip)
	}
	if err != nil {
		vm.runInlineExitDepth = baseline
		ip, err = vm.resumeAfter(err)
	}
	if err == nil && len(vm.frames) > baseline {
		vm.runEntryIP, vm.runInlineExitDepth = ip, baseline
		err = vm.Run()
	}
	result := runtime.VMValueNull
	if err == nil {
		result, err = vm.popVM()
	}
	if err != nil {
		vm.native.err = err
		return runtime.VMValueNull, false
	}
	return result, true
}

func (n *nativeState) takeOdd() runtime.VMValue {
	value := n.oddValue
	n.odd, n.oddValue = false, runtime.VMValueNull
	return value
}

// reserveDepth makes the VM count the calls that compiled code made, d being how many more may follow.
func (vm *VM) reserveDepth(d int) callDepthState {
	old := vm.savedCallDepth()
	vm.setCallDepth(callDepthState{base: old.base + vm.maxCallDepth.Load() - int64(vm.callDepth()+d), body: old.body})
	return old
}

// CompiledGeneral runs the instruction at ip on values, the first being what the variable it names holds, and returns what it pushes. marked tells that the instruction before it describes its arguments.
func (vm *VM) CompiledGeneral(ip, d, pushes int, marked bool, values ...runtime.VMValue) (runtime.VMValue, bool) {
	native := vm.nativeState()
	depth := vm.reserveDepth(d)
	saved := vm.enterWorkerRun()
	baseline, base, mark := len(vm.frames), len(vm.stack), vm.mark(false, 0)
	for _, value := range values {
		vm.pushVM(value)
	}
	if marked {
		_, _ = vm.runOne(ip - 1)
	}
	var next int
	var err error
	if instruction := vm.curMod.Chunk.at(ip); instruction.Op == OpPrimMethodLocal || instruction.Op == OpPrimMethodGlobal {
		call := Instruction{Op: OpPrimMethod, Operands: instruction.Operands[1:4], Line: instruction.Line, Column: instruction.Column}
		next, err = vm.primMethod(&call, ip)
		next++
	} else {
		next, err = vm.runOne(ip)
	}
	if err == nil && len(vm.frames) > baseline {
		vm.runEntryIP, vm.runInlineExitDepth = next, baseline
		err = vm.Run()
	}
	result := runtime.VMValueNull
	if err == nil {
		if len(vm.stack) != base+pushes {
			panic(fmt.Sprintf("compiled code expects instruction %d (%d) to leave %d values, not %d", ip, vm.curMod.Chunk.at(ip).Op, pushes, len(vm.stack)-base))
		}
		if pushes > 0 {
			result = vm.CompiledPop()
		}
	} else {
		native.err = err
	}
	native.unmark(mark)
	vm.exitDirectRun(&saved)
	if len(vm.stack) > base {
		vm.truncateStack(base)
	}
	vm.restoreCallDepth(depth)
	return result, err == nil
}

// CompiledInt returns a result as the int that the caller's Go type needs; one of another type goes to whoever called, boxed.
func (vm *VM) CompiledInt(value runtime.VMValue, ok bool) (int64, bool) {
	return value.I64, ok && vm.expectKind(value, runtime.VMKindSmallInt)
}

func (vm *VM) CompiledFloat(value runtime.VMValue, ok bool) (float64, bool) {
	if !ok || !vm.expectKind(value, runtime.VMKindFloat) {
		return 0, false
	}
	return math.Float64frombits(uint64(value.I64)), true
}

func (vm *VM) CompiledBool(value runtime.VMValue, ok bool) (bool, bool) {
	return value.I64 != 0, ok && vm.expectKind(value, runtime.VMKindBool)
}

func (vm *VM) expectKind(value runtime.VMValue, kind runtime.VMKind) bool {
	if value.Kind == kind {
		return true
	}
	native := vm.nativeState()
	native.odd, native.oddValue = true, value
	return false
}

// CompiledArguments returns the n parameters of the function that the VM has just entered, or nil when compiled code cannot take it over.
func (vm *VM) CompiledArguments(n int) []runtime.VMValue {
	if len(vm.frames) == 0 || vm.CompiledCallBudget() <= 0 {
		return nil
	}
	frame := &vm.frames[len(vm.frames)-1]
	if frame.parameterOnly || frame.generator != nil || len(frame.typeBindings) > 0 {
		return nil
	}
	if n == 0 {
		return []runtime.VMValue{}
	}
	return vm.localsStack[vm.currentFrameBP : vm.currentFrameBP+n]
}

// CompiledEnter tells how the VM goes on after compiled code ran the function of the frame on top, entered at ip: with the OpReturn at back, or with an error.
func (vm *VM) CompiledEnter(ip, back int, value runtime.VMValue, ok bool) int {
	if !ok {
		native := vm.native
		if native.err != nil {
			return vm.CompiledCallFailed(ip)
		}
		value = native.takeOdd()
	}
	vm.pushVM(value)
	return back
}

// CompiledCallFailed is how code in a VM frame goes on after the call at ip returned false.
func (vm *VM) CompiledCallFailed(ip int) int {
	native := vm.native
	if native.err == nil {
		vm.pushVM(native.takeOdd())
		return ip + 1
	}
	err := native.err
	native.err = nil
	next, err := vm.catchCompiled(*vm.curMod.Chunk.at(ip), ip, err)
	if err != nil {
		native.err = err
		return CompiledFailed
	}
	return next + 1
}
