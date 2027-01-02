package gocompile

import "geblang/internal/bytecode"

// effect tells how many operands the instruction takes and leaves. ok is false when the VM cannot run it without a frame for the function around it.
func (p *program) effect(i *bytecode.Instruction) (pops, pushes int, ok bool) {
	o := i.Operands
	switch i.Op {
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpIntDiv, bytecode.OpMod, bytecode.OpPow,
		bytecode.OpAddInt, bytecode.OpSubInt, bytecode.OpMulInt, bytecode.OpModInt, bytecode.OpAddString,
		bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpLShift, bytecode.OpRShift,
		bytecode.OpEqual, bytecode.OpLess, bytecode.OpGreater, bytecode.OpLessEqual, bytecode.OpGreaterEqual,
		bytecode.OpEqualInt, bytecode.OpLessInt, bytecode.OpGreaterInt, bytecode.OpLessEqualInt, bytecode.OpGreaterEqualInt,
		bytecode.OpIndex, bytecode.OpIdentical, bytecode.OpContains, bytecode.OpInstanceOf, bytecode.OpSetField, bytecode.OpBoolXor,
		bytecode.OpFormatSpec, bytecode.OpDictSpread, bytecode.OpSetSpread:
		return 2, 1, true
	case bytecode.OpSetIndex, bytecode.OpForRangeIter, bytecode.OpBuildRange:
		return 3, 1, true
	case bytecode.OpSlice:
		return 4, 1, true
	case bytecode.OpTypeAssert, bytecode.OpCast, bytecode.OpGetField, bytecode.OpNegate, bytecode.OpNot, bytecode.OpBitNot, bytecode.OpTypeOf,
		bytecode.OpAddStringConst, bytecode.OpDisplayString, bytecode.OpGetImportedMember, bytecode.OpShallowFreeze, bytecode.OpMatchListShape,
		bytecode.OpSetStaticValue, bytecode.OpCheckInvokable:
		return 1, 1, true
	case bytecode.OpIterInit:
		// With an operand the VM reads the cursor's owner from a variable.
		return 1, 1, len(o) == 0
	case bytecode.OpGetStaticValue, bytecode.OpLoadModuleValue, bytecode.OpNativeValue, bytecode.OpConstant:
		return 0, 1, true
	case bytecode.OpCheckClassDeclared, bytecode.OpPlantIntLiteralArgs, bytecode.OpPlantCallTypeArgs:
		return 0, 0, true
	case bytecode.OpBuildSet, bytecode.OpListConcat, bytecode.OpBuildList, bytecode.OpRange, bytecode.OpZRange:
		return int(o[0]), 1, o[0] >= 0
	case bytecode.OpBuildDict:
		return 2 * int(o[0]), 1, o[0] >= 0
	case bytecode.OpBuildDictConstKeys:
		return int(o[0]), 1, true
	case bytecode.OpCall:
		return int(o[1]), 1, !p.chunk.Functions[o[0]].SharesParentFrame
	case bytecode.OpNativeCall, bytecode.OpNativeCallNamed, bytecode.OpNativeCallSpread, bytecode.OpMakeError:
		return int(o[1]), 1, true
	case bytecode.OpCallResolvedMethod, bytecode.OpCallGuardedMethod, bytecode.OpMethodCall, bytecode.OpMethodCallNamed, bytecode.OpMethodCallSpread,
		bytecode.OpCallImported, bytecode.OpCallImportedStatic, bytecode.OpPrimMethod:
		return int(o[1]) + 1, 1, true
	case bytecode.OpPrimMethodLocal, bytecode.OpPrimMethodGlobal:
		return int(o[2]), 1, true
	case bytecode.OpConstructClass:
		return int(o[1]), 1, len(o) == 2
	case bytecode.OpCallParentConstructor:
		return int(o[1]) + 1, 1, len(o) == 2 && o[1] >= 0
	case bytecode.OpCallParentMethod:
		return int(o[2]) + 1, 1, len(o) == 3
	case bytecode.OpCallStaticMethod, bytecode.OpCallResolvedStatic:
		return int(o[2]), 1, true
	}
	return 0, 0, false
}

func (p *program) runsAlone(i *bytecode.Instruction) bool {
	_, _, ok := p.effect(i)
	return ok
}
