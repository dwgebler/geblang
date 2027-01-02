package bytecode

import (
	"errors"

	"geblang/internal/runtime"
)

// CompiledFailed means the run ends with the error kept in the VM's native state.
const CompiledFailed = -2

// CompiledEnded means the run ended, with its result on the VM's stack.
const CompiledEnded = -3

// errRunEnded takes that through the dispatch loop.
var errRunEnded = errors.New("the run ended")

// runOne runs the instruction at ip and returns the position to go on from, or -1 when the run is over. Calls do not run their callee's code here.
func (vm *VM) runOne(ip int) (int, error) {
	instruction := vm.curMod.Chunk.at(ip)
	var next int
	var err error
	switch instruction.Op {
	case OpCall:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.call(*instruction, ip)
		vm.callSiteLine = 0
	case OpAdd, OpAddString:
		next, err = vm.add(*instruction, ip)
	case OpSub, OpMul, OpDiv, OpIntDiv, OpMod, OpPow:
		next, err = vm.binaryNumeric(*instruction, ip)
	case OpEqual:
		next, err = vm.equal(*instruction, ip)
	case OpLess, OpGreater, OpLessEqual, OpGreaterEqual:
		next, err = vm.compare(*instruction, ip)
	case OpNegate:
		next, err = vm.negate(*instruction, ip)
	case OpMethodCallNamed:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.methodCallNamed(*instruction, ip)
		vm.callSiteLine = 0
	case OpMethodCallSpread:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.methodCallSpread(*instruction, ip)
		vm.callSiteLine = 0
	case OpMethodCall:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.methodCall(*instruction, ip)
		vm.callSiteLine = 0
	case OpPrimMethod:
		next, err = vm.primMethod(instruction, ip)
	case OpPrimMethodGlobal, OpPrimMethodLocal:
		next, err = vm.primMethodSlot(instruction, ip, instruction.Op == OpPrimMethodGlobal)
	case OpCallResolvedMethod:
		next, err = vm.callResolvedMethod(*instruction, ip)
	case OpCallGuardedMethod:
		next, err = vm.callGuardedMethod(instruction, ip)
	case OpCallImported:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.callImported(instruction, ip)
		vm.callSiteLine = 0
	case OpCallResolvedStatic:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.callResolvedStatic(instruction, ip)
		vm.callSiteLine = 0
	case OpCallStaticMethod:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.callStaticMethod(*instruction, ip)
		vm.callSiteLine = 0
	case OpConstructClass:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.constructClass(*instruction, ip)
		vm.callSiteLine = 0
	case OpCallParentConstructor:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.callParentConstructor(*instruction, ip)
		vm.callSiteLine = 0
	case OpCallParentMethod:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.callParentMethod(*instruction, ip)
		vm.callSiteLine = 0
	case OpGetField:
		next, err = vm.getField(*instruction, ip)
	case OpSetField:
		next, err = vm.setField(*instruction, ip)
	case OpGetStaticValue:
		next, err = vm.getStaticValue(*instruction, ip)
	case OpSetStaticValue:
		next, err = vm.setStaticValue(*instruction, ip)
	case OpIndex:
		next, err = ip, vm.index(*instruction)
	case OpSetIndex:
		next, err = vm.setIndex(*instruction, ip)
	case OpNativeCall:
		next, err = ip, vm.nativeCall(*instruction)
		var recoverable recoverableNativeError
		if err != nil && errors.As(err, &recoverable) {
			next, err = vm.throwRecoverableError(*instruction, ip, recoverable.err)
		}
	case OpNativeCallSpread:
		next, err = ip, vm.nativeCallSpread(*instruction)
		var recoverable recoverableNativeError
		if err != nil && errors.As(err, &recoverable) {
			next, err = vm.throwRecoverableError(*instruction, ip, recoverable.err)
		}
	case OpNativeCallNamed:
		next, err = ip, vm.nativeCallNamed(*instruction)
		var recoverable recoverableNativeError
		if err != nil && errors.As(err, &recoverable) {
			next, err = vm.throwRecoverableError(*instruction, ip, recoverable.err)
		}
	case OpCallImportedStatic:
		vm.callSiteLine = int(instruction.Line)
		next, err = vm.callImportedStatic(instruction, ip)
		vm.callSiteLine = 0
	case OpGetImportedMember:
		next, err = vm.getImportedMember(instruction, ip)
	case OpIterNext:
		var more bool
		more, err = vm.iterNext(*instruction)
		next = ip
		var thrown vmThrownError
		if err != nil && errors.As(err, &thrown) {
			vm.pendingThrow = &thrown.err
			next, err = vm.jumpToExceptionHandler(*instruction, ip)
		} else if !more {
			next = int(instruction.Operands[0]) - 1
		}
	case OpAppendLocalList, OpAppendGlobalList:
		next, err = ip, vm.appendListSlot(*instruction)
		var typed vmTypedError
		if err != nil && errors.As(err, &typed) {
			next, err = vm.throwTypedError(*instruction, ip, typed)
		}
	case OpBitAnd, OpBitOr, OpBitXor, OpLShift, OpRShift, OpBitNot:
		if instruction.Op == OpBitNot {
			next, err = vm.bitwiseNot(*instruction, ip)
		} else {
			next, err = vm.bitwiseInfix(*instruction, ip)
		}
		if next < 0 {
			next = ip
		}
	case OpNot:
		next, err = vm.not(*instruction, ip)
	case OpCast:
		next, err = vm.cast(*instruction, ip)
	case OpAddInt, OpSubInt, OpMulInt, OpModInt, OpLessInt, OpGreaterInt, OpLessEqualInt, OpGreaterEqualInt, OpEqualInt:
		if vm.operandIsObject() {
			return vm.stepAlone(ip)
		}
		return vm.stepInPlace(ip)
	default:
		if staysPut[instruction.Op] {
			return vm.stepInPlace(ip)
		}
		return vm.stepAlone(ip)
	}
	return next + 1, err
}

// staysPut lists instructions that go on to the next one or to their own jump target. Following any other could run code that compiled callers are not ready for.
var staysPut = map[Op]bool{}

func init() {
	for _, op := range []Op{
		OpNoop, OpConstant, OpPop, OpDup, OpIdentical, OpBoolXor, OpTypeOf, OpInstanceOf, OpInstanceOfLocal, OpTypeAssert,
		OpGetLocal, OpSetLocal, OpGetGlobal, OpSetGlobal, OpDefineGlobal, OpIncLocalInt, OpDecLocalInt, OpIncGlobalInt, OpDecGlobalInt,
		OpLocalAddIntConst, OpLocalSubIntConst, OpAddLocalIntLocal, OpSubLocalIntLocal, OpAddLocalIntConst, OpSubLocalIntConst,
		OpJump, OpJumpIfFalse, OpJumpIfNotLessInt, OpJumpIfNotLessEqualInt, OpJumpIfNotGreaterInt, OpJumpIfNotGreaterEqualInt,
		OpJumpIfNotEqualInt, OpJumpIfEqualInt, OpJumpIfLocalCmpIntConst, OpJumpIfLocalCmpIntGlobal, OpJumpIfModNotZero, OpJumpIfModZero,
		OpNullCoalesce, OpOptionalChain, OpIterInit, OpIterClose, OpLoopSource, OpCheckIterable, OpForRangeIter,
		OpBuildList, OpBuildDict, OpBuildDictConstKeys, OpBuildSet, OpSlice, OpContains, OpListConcat, OpDictSpread, OpSetSpread,
		OpBuildRange, OpRange, OpZRange, OpFormatSpec, OpMakeClosure, OpMakeError, OpLoadModuleValue, OpNativeValue,
		OpPushExceptionHandler, OpPopExceptionHandler, OpCheckClassDeclared, OpShallowFreeze, OpMatchListShape,
		OpDefineLocal, OpAddLocalIntGlobal, OpSubLocalIntGlobal, OpAddGlobalIntGlobal, OpSubGlobalIntGlobal,
		OpAddGlobalIntConst, OpSubGlobalIntConst, OpAddGlobalIntLocal, OpSubGlobalIntLocal,
		OpDisplayString, OpPrint, OpPrintln, OpCheckAssertBool, OpMatchTypeKind, OpMatchModuleMember,
		OpLoadErrorClass, OpLoadInterface, OpLoadTypeParam, OpSetTypeBindings, OpPlantCallTypeBindings, OpPlantCallTypeArgs, OpPlantBranchLiteralArgs, OpPlantIntLiteralArgs,
	} {
		staysPut[op] = true
	}
}

// operandIsObject reports whether either of the top two operands could have an operator method.
func (vm *VM) operandIsObject() bool {
	for _, value := range vm.stack[max(0, len(vm.stack)-2):] {
		if value.Kind == runtime.VMKindBoxed {
			if _, object := value.Boxed.(*runtime.Instance); object {
				return true
			}
		}
	}
	return false
}

// stepAlone runs the instruction at ip in a copy of the code that stops wherever else control goes.
func (vm *VM) stepAlone(ip int) (int, error) {
	code := vm.takeStepBuffer()
	code[ip] = *vm.curMod.Chunk.at(ip)
	next, err := vm.step(code, ip, vm.runInlineExitDepth)
	code[ip] = Instruction{Op: opStop}
	vm.keepStepBuffer(code)
	return next, err
}

// stepInPlace is stepAlone for an instruction that only goes on or jumps; the code before it must not run.
func (vm *VM) stepInPlace(ip int) (int, error) {
	code := vm.curMod.Chunk.Instructions
	if code[ip].Op == opCompiled {
		return vm.stepAlone(ip)
	}
	if target, jumps := code[ip].JumpTarget(); jumps && target <= ip {
		return vm.stepAlone(ip)
	}
	return vm.step(code, ip, vm.runInlineExitDepth)
}

// CompiledDo runs the instruction at ip, whose operands are on the VM's stack; done is false when the VM has to go on from next, in another frame or at an exception handler.
func (vm *VM) CompiledDo(ip int) (next int, done bool) {
	depth := len(vm.frames)
	var err error
	next, err = vm.runOne(ip)
	if err != nil {
		vm.nativeState().err = err
		return CompiledFailed, false
	}
	if next < 0 {
		return CompiledEnded, false
	}
	return next, next == ip+1 && len(vm.frames) == depth
}

// CompiledBase is where the current frame's locals start, for CompiledFrameLocals.
func (vm *VM) CompiledBase() int { return vm.currentFrameBP }

// CompiledFrameLocals returns the n locals of the frame that started at base, or nil when that frame is gone.
func (vm *VM) CompiledFrameLocals(base, n int) []runtime.VMValue {
	if base+n > len(vm.localsStack) {
		return nil
	}
	return vm.localsStack[base : base+n]
}

// CompiledDrop removes n values from the VM's stack.
func (vm *VM) CompiledDrop(n int) { vm.truncateStack(len(vm.stack) - n) }

// CompiledDepth reports whether the VM's stack holds n values.
func (vm *VM) CompiledDepth(n int) bool { return len(vm.stack) >= n }

// CompiledPeek returns the value n below the top of the VM's stack.
func (vm *VM) CompiledPeek(n int) runtime.VMValue { return vm.stack[len(vm.stack)-1-n] }
