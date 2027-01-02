package gocompile

import (
	"fmt"
	"slices"
	"strings"

	"geblang/internal/bytecode"
	"geblang/internal/runtime"
)

// inPlace lists the instructions that the VM can run without compiled code leaving: localOperands has any variables they name, and they only go on to the next instruction, or to another frame or a handler.
var inPlace = map[bytecode.Op]bool{}

func init() {
	for _, op := range []bytecode.Op{
		bytecode.OpBuildDict, bytecode.OpBuildSet, bytecode.OpSlice, bytecode.OpCheckIterable, bytecode.OpTypeOf, bytecode.OpInstanceOf, bytecode.OpInstanceOfLocal,
		bytecode.OpNativeCall, bytecode.OpNativeCallNamed, bytecode.OpConstructClass, bytecode.OpCallParentConstructor, bytecode.OpCallParentMethod,
		bytecode.OpGetStaticValue, bytecode.OpSetStaticValue, bytecode.OpCallStaticMethod, bytecode.OpCallResolvedStatic, bytecode.OpIdentical, bytecode.OpMakeError,
		bytecode.OpPushExceptionHandler, bytecode.OpPopExceptionHandler, bytecode.OpMethodCall, bytecode.OpMethodCallNamed, bytecode.OpMethodCallSpread,
		bytecode.OpLoadModuleValue, bytecode.OpMakeClosure, bytecode.OpBitNot, bytecode.OpListConcat, bytecode.OpSetTypeBindings, bytecode.OpShallowFreeze,
		bytecode.OpMatchListShape, bytecode.OpPlantCallTypeBindings, bytecode.OpPlantCallTypeArgs, bytecode.OpPlantIntLiteralArgs, bytecode.OpPlantBranchLiteralArgs,
		bytecode.OpRange, bytecode.OpZRange, bytecode.OpBuildRange, bytecode.OpContains, bytecode.OpPrint, bytecode.OpPrintln, bytecode.OpFormatSpec,
		bytecode.OpCheckInvokable, bytecode.OpDictSpread, bytecode.OpSetSpread, bytecode.OpMatchTypeKind, bytecode.OpMatchModuleMember, bytecode.OpNativeValue,
		bytecode.OpCallImported, bytecode.OpCallImportedStatic, bytecode.OpGetImportedMember, bytecode.OpCheckClassDeclared, bytecode.OpLoadErrorClass,
		bytecode.OpLoadTypeParam, bytecode.OpLoadInterface, bytecode.OpCheckAssertBool,
	} {
		inPlace[op] = true
	}
}

// mayEnter reports whether the instruction can leave the VM in another function, which returns to the next instruction.
func mayEnter(i *bytecode.Instruction) bool {
	switch i.Op {
	case bytecode.OpConstructClass, bytecode.OpCallParentConstructor, bytecode.OpCallParentMethod, bytecode.OpGetStaticValue, bytecode.OpSetStaticValue,
		bytecode.OpCallStaticMethod, bytecode.OpCallResolvedStatic, bytecode.OpMethodCall, bytecode.OpMethodCallNamed, bytecode.OpMethodCallSpread,
		bytecode.OpCallImported, bytecode.OpCallImportedStatic, bytecode.OpGetField, bytecode.OpSetField,
		bytecode.OpCall, bytecode.OpCallResolvedMethod, bytecode.OpCallGuardedMethod:
		return true
	}
	return false
}

// quick reports whether the instruction has a helper for its common case.
func quick(i *bytecode.Instruction) bool {
	switch i.Op {
	case bytecode.OpGetField, bytecode.OpSetField, bytecode.OpIndex, bytecode.OpSetIndex, bytecode.OpPrimMethod, bytecode.OpPrimMethodLocal, bytecode.OpPrimMethodGlobal,
		bytecode.OpAppendLocalList, bytecode.OpAppendGlobalList, bytecode.OpAddString, bytecode.OpAddStringConst,
		bytecode.OpAppendStringConst, bytecode.OpAppendStringConstStmt, bytecode.OpAppendGlobalStringConst, bytecode.OpAppendGlobalStringConstStmt,
		bytecode.OpBuildList, bytecode.OpBuildDictConstKeys, bytecode.OpIterInit, bytecode.OpIterNext, bytecode.OpIterClose, bytecode.OpForRangeIter,
		bytecode.OpNullCoalesce, bytecode.OpOptionalChain, bytecode.OpDisplayString:
		return true
	}
	return false
}

// quickNeed is how many operands the instruction takes.
func quickNeed(i *bytecode.Instruction) int {
	switch i.Op {
	case bytecode.OpGetField, bytecode.OpAppendLocalList, bytecode.OpAppendGlobalList, bytecode.OpAddStringConst, bytecode.OpIterInit,
		bytecode.OpNullCoalesce, bytecode.OpOptionalChain, bytecode.OpDisplayString:
		return 1
	case bytecode.OpSetField, bytecode.OpIndex, bytecode.OpAddString:
		return 2
	case bytecode.OpSetIndex, bytecode.OpForRangeIter:
		return 3
	case bytecode.OpPrimMethod:
		return int(i.Operands[1]) + 1
	case bytecode.OpPrimMethodLocal, bytecode.OpPrimMethodGlobal:
		return int(i.Operands[2])
	case bytecode.OpBuildList, bytecode.OpBuildDictConstKeys:
		return int(i.Operands[0])
	}
	return 0
}

// generic reports whether only the values themselves can tell what an arithmetic instruction works on.
func generic(op bytecode.Op, l, r operand) bool {
	switch op {
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpIntDiv, bytecode.OpMod, bytecode.OpPow,
		bytecode.OpLess, bytecode.OpGreater, bytecode.OpLessEqual, bytecode.OpGreaterEqual:
		if l.kind == float || r.kind == float {
			return false
		}
		return l.kind == boxed && (r.kind == boxed || r.kind == intKind) || l.kind == intKind && r.kind == boxed || op == bytecode.OpDiv && l.kind == intKind && r.kind == intKind
	}
	return false
}

// quick writes an instruction's helper call, which puts its result in tv or goes to the label it is given, and the code for when it does.
func (b *body) quick(ip int, s, before *state, pops int, emit func(fail string)) {
	b.quickly(ip, s, before, pops, func(fail string) (kind, string) {
		emit(fail)
		return boxed, "tv"
	})
}

// quickStatement is quick for an instruction that leaves no value.
func (b *body) quickStatement(ip int, s, before *state, pops int, emit func(fail string)) {
	b.quickly(ip, s, before, pops, func(fail string) (kind, string) {
		emit(fail)
		return inMemory, ""
	})
}

// quickly is the common form: emit returns the result's kind, inMemory when there is none, and its expression.
func (b *body) quickly(ip int, s, before *state, pops int, emit func(fail string) (kind, string)) {
	if b.direct {
		b.quicklyAlone(ip, s, before, pops, emit)
		return
	}
	number := b.slows
	b.slows++
	k, expr := emit(fmt.Sprintf("Y%d", number))
	if k != inMemory {
		b.push(s, k, expr)
	}
	if b.emitting {
		b.exitCode = append(b.exitCode, b.capture(func() { b.slowPath(number, ip, len(before.stack)-pops, k, before, s) }))
	}
	b.line("Z%d:", number)
}

// quicklyAlone is quickly in a direct function, where the VM runs the instruction by itself when its helper cannot.
func (b *body) quicklyAlone(ip int, s, before *state, pops int, emit func(fail string) (kind, string)) {
	instruction := &b.chunk.Instructions[ip]
	takes, pushes, alone := b.program.effect(instruction)
	if !alone {
		if k, expr := emit(b.exit(b.start(ip), before, leave)); k != inMemory {
			b.push(s, k, expr)
		}
		return
	}
	fail := fmt.Sprintf("Y%d", b.slows)
	b.slows++
	k, expr := emit(fail)
	if takes != pops || pushes > 0 && k == inMemory {
		b.failure = fmt.Errorf("instruction %d (%d) has two accounts of its operands", ip, instruction.Op)
	}
	after := s.clone()
	if k != inMemory {
		b.push(s, k, expr)
	}
	b.slowly(ip, fail, pops, pushes, k, before, after, s)
}

// slowly writes the code at label fail, which runs the instruction on the VM and comes back with a result of kind k; after is the state without that result, and s with it.
func (b *body) slowly(ip int, fail string, pops, pushes int, k kind, before, after, s *state) {
	if b.emitting {
		b.exitCode = append(b.exitCode, b.capture(func() {
			b.line("%s:", fail)
			for _, slot := range sortedSlots(before.globals) {
				if before.globals[slot].typed() {
					b.storeGlobal(slot, before.globals[slot])
				}
			}
			b.general(ip, pushes, before.stack[len(before.stack)-pops:], after)
			b.reload(ip+1, s, s)
			if k != inMemory && k != null {
				result := s.stack[len(s.stack)-1].expr
				if k.typed() {
					boxedResult := after.clone()
					boxedResult.stack = append(boxedResult.stack, operand{kind: boxed, expr: "tv", local: -1})
					b.line("if tv.Kind != %s { goto %s }", k.vmKind(), b.exit(ip+1, boxedResult, leave))
					b.line("%s = %s", result, k.unbox("tv"))
				} else if result != "tv" {
					b.line("%s = tv", result)
				}
			}
			b.line("goto Z%s", fail[1:])
		}))
	}
	b.line("Z%s:", fail[1:])
}

// general runs the instruction at ip on the VM, with its result in tv.
func (b *body) general(ip, pushes int, operands []operand, after *state) {
	var values strings.Builder
	switch i := &b.chunk.Instructions[ip]; i.Op {
	case bytecode.OpPrimMethodLocal, bytecode.OpPrimMethodGlobal:
		before := after.clone()
		before.stack = append(before.stack, operands...)
		fmt.Fprintf(&values, ", %s", b.variable(after, int(i.Operands[0]), i.Op == bytecode.OpPrimMethodGlobal, b.exit(b.start(ip), before, leave)))
	default:
		if len(localOperands(i)) > 0 {
			b.failure = fmt.Errorf("instruction %d (%d) reads a variable that the VM cannot see", ip, i.Op)
		}
	}
	for _, o := range operands {
		values.WriteString(", " + o.kind.box(o.expr))
	}
	b.line("if tv, ok = vm.CompiledGeneral(%d, d, %d, %v%s); !ok { goto %s }%s", ip, pushes, b.start(ip) != ip, values.String(), b.exit(ip, after, unwind), b.source(ip, 0))
}

// alone runs an instruction that has no other form.
func (b *body) alone(ip int, s *state) {
	if !b.direct {
		b.runInPlace(ip, s)
		return
	}
	pops, pushes, _ := b.program.effect(&b.chunk.Instructions[ip])
	if !b.need(s, pops) {
		return
	}
	b.storeGlobals(s)
	operands := b.take(s, pops)
	b.general(ip, pushes, operands, s)
	if pushes > 0 {
		b.push(s, boxed, "tv")
	}
}

// start is where the VM has to begin to run the instruction at ip: at the one before when that only prepares it.
func (b *body) start(ip int) int {
	if ip > 0 && b.chunk.Instructions[ip-1].Op == bytecode.OpPlantIntLiteralArgs && b.plants(ip-1) {
		return ip - 1
	}
	return ip
}

// plants reports whether the instruction at ip marks the literal arguments of a call that compiled code makes itself.
func (b *body) plants(ip int) bool {
	next := ip + 1
	if b.chunk.Instructions[ip].Op != bytecode.OpPlantIntLiteralArgs || b.leaders[next] || next >= len(b.chunk.Instructions) {
		return false
	}
	switch b.chunk.Instructions[next].Op {
	case bytecode.OpPrimMethod, bytecode.OpPrimMethodLocal, bytecode.OpPrimMethodGlobal:
		return true
	}
	return b.covers(&b.chunk.Instructions[next])
}

// slowPath runs the instruction on the VM out of line and comes back with the same variables as the quick way; kept is how many operands it leaves alone.
func (b *body) slowPath(number, ip, kept int, result kind, before, after *state) {
	b.line("Y%d:", number)
	b.flush(before)
	if start := b.start(ip); start != ip {
		b.line("vm.CompiledDo(%d)", start)
	}
	b.doInPlace(ip, before)
	memory := after.clone()
	if result != inMemory {
		b.line("tv = vm.CompiledPop()")
		memory.stack[len(memory.stack)-1] = operand{kind: boxed, expr: "tv", local: -1}
	}
	// Go variables still hold the operands below the instruction's own.
	if kept > 0 {
		b.line("vm.CompiledDrop(%d)", kept)
	}
	b.reload(ip+1, memory, after)
	if result != inMemory {
		name := after.stack[len(after.stack)-1].expr
		if result.typed() {
			for slot := range memory.globals {
				memory.globals[slot] = inMemory
			}
			b.line("if tv.Kind != %s { goto %s }", result.vmKind(), b.exit(ip+1, memory, leave))
			b.line("%s = %s", name, result.unbox("tv"))
		} else if result == boxed {
			b.line("%s = tv", name)
		}
	}
	b.line("goto Z%d", number)
}

func (b *body) capture(write func()) string {
	saved := b.out
	b.out = &strings.Builder{}
	write()
	text := b.out.String()
	b.out = saved
	return text
}

// flush puts the operands and the changed globals where the VM keeps them.
func (b *body) flush(s *state) {
	for _, slot := range sortedSlots(s.globals) {
		if s.globals[slot].typed() {
			b.storeGlobal(slot, s.globals[slot])
		}
	}
	for _, o := range s.stack {
		b.line("vm.CompiledPush(%s)", o.kind.box(o.expr))
	}
}

// doInPlace runs the instruction and leaves when it did not simply go on.
func (b *body) doInPlace(ip int, s *state) {
	instruction := &b.chunk.Instructions[ip]
	for _, slot := range localOperands(instruction) {
		if k := s.locals[slot]; k.typed() {
			b.line("%s = %s", b.local(slot), k.box(localVar(slot, k)))
		}
	}
	saves := ""
	for slot, k := range s.locals {
		if k.typed() {
			saves += fmt.Sprintf("W[%d] = %s\n", slot, k.box(localVar(slot, k)))
		}
	}
	if !b.emitting {
		return
	}
	if b.handovers[saves] == nil {
		b.handovers[saves] = &handover{number: len(b.handovers)}
	}
	h := b.handovers[saves]
	h.from = append(h.from, ip)
	b.line("at = %d", ip)
	b.line("goto D%d", h.number)
	b.line("V%d:", ip)
}

// handover runs the instruction at one of several places on the VM; those with the same Go variables to keep share the code.
type handover struct {
	number int
	from   []int
}

func (b *body) writeHandover(saves string, h *handover) {
	b.line("D%d:", h.number)
	b.line("bp = vm.CompiledBase()")
	b.line("if nx, ok = vm.CompiledDo(at); !ok {")
	if saves != "" {
		b.line("if W := vm.CompiledFrameLocals(bp, %d); W != nil {\n%s}", b.unit.locals, saves)
	}
	b.line("return nx")
	b.line("}")
	if b.unit.locals > 0 {
		b.line("L = (*[%d]runtime.VMValue)(vm.CompiledLocals(%d))", b.unit.locals, b.unit.locals)
		b.line("_ = L")
	}
	if b.globals > 0 {
		b.line("G = (*[%d]runtime.VMValue)(vm.CompiledGlobals(%d))", b.globals, b.globals)
		b.line("_ = G")
	}
	if b.calls {
		b.line("d = vm.CompiledCallBudget()")
	}
	b.line("switch at {")
	for _, ip := range h.from[1:] {
		b.line("case %d: goto V%d", ip, ip)
	}
	b.line("}")
	b.line("goto V%d", h.from[0])
}

// reload reads the globals that Go variables hold again, since the instruction may have run any code.
func (b *body) reload(next int, memory, after *state) {
	if len(b.written) == 0 {
		return
	}
	memory = memory.clone()
	for slot := range memory.globals {
		memory.globals[slot] = inMemory
	}
	for _, slot := range sortedSlots(after.globals) {
		if k := after.globals[slot]; k.typed() {
			b.line("if %s.Kind != %s { goto %s }", global(slot), k.vmKind(), b.exit(next, memory, leave))
			b.line("%s = %s", globalVar(slot, k), k.unbox(global(slot)))
		}
	}
}

// runInPlace is the only form of an instruction without a helper; afterwards the whole stack is with the VM.
func (b *body) runInPlace(ip int, s *state) {
	b.flush(s)
	b.doInPlace(ip, s)
	s.stack, s.base = nil, 0
	for _, slot := range localOperands(&b.chunk.Instructions[ip]) {
		if s.locals[slot].typed() {
			s.locals[slot] = unknown
		}
	}
	for slot := range s.globals {
		s.globals[slot] = inMemory
	}
	b.reload(ip+1, s, s)
}

func boxes(operands []operand) string {
	var parts []string
	for _, o := range operands {
		parts = append(parts, o.kind.box(o.expr))
	}
	return "[]runtime.VMValue{" + strings.Join(parts, ", ") + "}"
}

// take pops n operands.
func (b *body) take(s *state, n int) []operand {
	at := len(s.stack) - n
	taken := slices.Clone(s.stack[at:])
	s.stack = s.stack[:at]
	return taken
}

// variable returns a variable's value in the form the VM keeps, going to fail when it has none.
func (b *body) variable(s *state, slot int, isGlobal bool, fail string) string {
	if isGlobal {
		b.usesGlobal(slot)
		if k := s.globals[slot]; k.typed() {
			return k.box(globalVar(slot, k))
		}
		if b.globalBuffers[slot] {
			b.line("if tv, ok = bytecode.CompiledLoad(%s); !ok { goto %s }", global(slot), fail)
			return "tv"
		}
		b.line("if !bytecode.CompiledPlain(%s) { goto %s }", global(slot), fail)
		return global(slot)
	}
	switch k := s.locals[slot]; {
	case k.typed():
		return k.box(localVar(slot, k))
	case b.captured.has(slot) || b.buffers.has(slot):
		b.line("if tv, ok = bytecode.CompiledLoad(%s); !ok { goto %s }", b.local(slot), fail)
		return "tv"
	}
	b.line("if !bytecode.CompiledPlain(%s) { goto %s }", b.local(slot), fail)
	return b.local(slot)
}

// quickStep writes the Go form of an instruction that has a helper.
func (b *body) quickStep(ip int, s, before *state, fail string) bool {
	instruction := &b.chunk.Instructions[ip]
	operands := instruction.Operands
	boxOf := func(o operand) string { return o.kind.box(o.expr) }
	text := func(index int64) string { return b.chunk.Constants[index].(runtime.String).Value }
	switch op := instruction.Op; op {
	case bytecode.OpNullCoalesce, bytecode.OpOptionalChain:
		o := b.pop(s)
		isNull := "false"
		switch o.kind {
		case boxed:
			isNull = o.expr + ".IsNull()"
		case null:
			isNull = "true"
		}
		b.pushSame(s, o)
		if op == bytecode.OpNullCoalesce {
			b.branch("!("+isNull+")", int(operands[0]), s)
			b.pop(s)
		} else {
			b.branch(isNull, int(operands[0]), s)
		}
	case bytecode.OpGetField:
		o := b.take(s, 1)
		b.quick(ip, s, before, 1, func(fail string) {
			b.line("if tv, ok = vm.CompiledGetField(%s, %q, %d); !ok { goto %s }", boxOf(o[0]), text(operands[0]), ip, fail)
		})
	case bytecode.OpSetField:
		o := b.take(s, 2)
		mode := int64(0)
		if len(operands) > 1 {
			mode = operands[1]
		}
		b.quick(ip, s, before, 2, func(fail string) {
			b.line("if tv, ok = vm.CompiledSetField(%s, %s, %q, %d, %d); !ok { goto %s }", boxOf(o[0]), boxOf(o[1]), text(operands[0]), mode, ip, fail)
		})
	case bytecode.OpIndex:
		o := b.take(s, 2)
		b.quick(ip, s, before, 2, func(fail string) {
			b.line("if tv, ok = vm.CompiledIndex(%s, %s); !ok { goto %s }", boxOf(o[0]), boxOf(o[1]), fail)
		})
	case bytecode.OpSetIndex:
		o := b.take(s, 3)
		b.quick(ip, s, before, 3, func(fail string) {
			b.line("tv = %s", boxOf(o[2]))
			b.line("if !vm.CompiledSetIndex(%s, %s, tv) { goto %s }", boxOf(o[0]), boxOf(o[1]), fail)
		})
	case bytecode.OpPrimMethod:
		o := b.take(s, int(operands[1])+1)
		b.quick(ip, s, before, len(o), func(fail string) {
			b.line("if tv, ok = vm.CompiledPrimMethod(%d, %s, %s); !ok { goto %s }", operands[2], boxOf(o[0]), boxes(o[1:]), fail)
		})
	case bytecode.OpPrimMethodLocal, bytecode.OpPrimMethodGlobal:
		o := b.take(s, int(operands[2]))
		b.quick(ip, s, before, len(o), func(fail string) {
			receiver := b.variable(s, int(operands[0]), op == bytecode.OpPrimMethodGlobal, fail)
			b.line("if tv, ok = vm.CompiledPrimMethod(%d, %s, %s); !ok { goto %s }", operands[3], receiver, boxes(o), fail)
		})
	case bytecode.OpAppendLocalList, bytecode.OpAppendGlobalList:
		o := b.take(s, 1)
		slot, isGlobal := int(operands[0]), op == bytecode.OpAppendGlobalList
		emit := func(fail string) {
			list := b.variable(s, slot, isGlobal, fail)
			b.line("if !vm.CompiledAppend(%s, %s) { goto %s }", list, boxOf(o[0]), fail)
			if !instruction.Discard && list != "tv" {
				b.line("tv = %s", list)
			}
		}
		if instruction.Discard {
			b.quickStatement(ip, s, before, 1, emit)
		} else {
			b.quick(ip, s, before, 1, emit)
		}
	case bytecode.OpAddString:
		o := b.take(s, 2)
		b.quick(ip, s, before, 2, func(fail string) {
			b.line("if tv, ok = vm.CompiledConcat(%s, %s); !ok { goto %s }", boxOf(o[0]), boxOf(o[1]), fail)
		})
	case bytecode.OpAddStringConst:
		o := b.take(s, 1)
		b.quick(ip, s, before, 1, func(fail string) {
			b.line("if tv, ok = vm.CompiledConcat(%s, vm.CompiledConstant(%d)); !ok { goto %s }", boxOf(o[0]), operands[0], fail)
		})
	case bytecode.OpAppendStringConst, bytecode.OpAppendStringConstStmt, bytecode.OpAppendGlobalStringConst, bytecode.OpAppendGlobalStringConstStmt:
		b.appendConstant(ip, s, before)
	case bytecode.OpBuildList:
		o := b.take(s, int(operands[0]))
		b.push(s, boxed, "bytecode.CompiledList("+boxes(o)+")")
	case bytecode.OpBuildDictConstKeys:
		o := b.take(s, int(operands[0]))
		b.push(s, boxed, fmt.Sprintf("vm.CompiledDict(%#v, %s)", operands, boxes(o)))
	case bytecode.OpDisplayString:
		o := b.take(s, 1)
		b.quick(ip, s, before, 1, func(fail string) {
			b.line("if tv, ok = bytecode.CompiledText(%s); !ok { goto %s }", boxOf(o[0]), fail)
		})
	case bytecode.OpForRangeIter:
		o := b.take(s, 3)
		b.quick(ip, s, before, 3, func(fail string) {
			b.line("if tv, ok = bytecode.CompiledRange(%s, %s, %s, %v); !ok { goto %s }", boxOf(o[0]), boxOf(o[1]), boxOf(o[2]), operands[0] != 0, fail)
		})
	case bytecode.OpIterInit:
		o := b.take(s, 1)
		b.quick(ip, s, before, 1, func(fail string) {
			if len(operands) == 2 {
				b.line("if bytecode.CompiledLoopSource(%s) { goto %s }", b.local(int(operands[1])), fail)
			}
			b.line("if tv, ok = vm.CompiledIter(%s); !ok { goto %s }", boxOf(o[0]), fail)
		})
	case bytecode.OpIterClose:
		b.quickStatement(ip, s, before, 0, func(fail string) {
			b.line("if !bytecode.CompiledIdle(%s) { goto %s }", b.local(int(operands[0])), fail)
		})
	case bytecode.OpIterNext:
		b.iterNext(ip, s, before)
	}
	return true
}

// appendConstant handles x = x + "text".
func (b *body) appendConstant(ip int, s, before *state) {
	instruction := &b.chunk.Instructions[ip]
	slot := int(instruction.Operands[0])
	isGlobal := instruction.Op == bytecode.OpAppendGlobalStringConst || instruction.Op == bytecode.OpAppendGlobalStringConstStmt
	emit := func(fail string) {
		b.line("if tv, ok = vm.CompiledConcat(%s, vm.CompiledConstant(%d)); !ok { goto %s }", b.variable(s, slot, isGlobal, fail), instruction.Operands[1], fail)
		if isGlobal {
			b.writeGlobal(s, slot, operand{kind: boxed, expr: "tv", local: -1}, fail)
		} else {
			b.writeLocal(s, slot, operand{kind: boxed, expr: "tv", local: -1}, false, fail)
		}
	}
	switch {
	case instruction.Op == bytecode.OpAppendGlobalStringConstStmt && !s.globals[slot].typed():
		b.usesGlobal(slot)
		b.quickStatement(ip, s, before, 0, func(fail string) {
			b.line("if !vm.CompiledAppendGlobal(%d, %d) { goto %s }", slot, instruction.Operands[1], fail)
			s.globals[slot] = unknown
		})
		return
	case instruction.Op == bytecode.OpAppendStringConstStmt && !s.locals[slot].typed() && !b.captured.has(slot):
		b.boxedStore[slot] = true
		b.quickStatement(ip, s, before, 0, func(fail string) {
			b.line("if !vm.CompiledAppendText(&%s, %d) { goto %s }", b.local(slot), instruction.Operands[1], fail)
			s.locals[slot] = unknown
		})
		return
	}
	if instruction.Op == bytecode.OpAppendStringConstStmt || instruction.Op == bytecode.OpAppendGlobalStringConstStmt {
		b.quickStatement(ip, s, before, 0, emit)
	} else {
		b.quick(ip, s, before, 0, emit)
	}
}

// iterNext advances a loop.
func (b *body) iterNext(ip int, s, before *state) {
	operands := b.chunk.Instructions[ip].Operands
	iterator, slot := int(operands[1]), int(operands[2])
	b.quickStatement(ip, s, before, 0, func(fail string) {
		if !b.direct && !s.locals[slot].typed() {
			b.line("if !bytecode.CompiledAssignable(%s) { goto %s }", b.local(slot), fail)
		}
		b.line("if tv, tb, ok = bytecode.CompiledNext(%s); !ok { goto %s }", b.local(iterator), fail)
		b.branch("!tb", int(operands[0]), s)
		if b.captured.has(slot) {
			b.line("bytecode.CompiledStore(&%s, tv)", b.local(slot))
			s.locals[slot] = unknown
			return
		}
		b.boxedStore[slot] = true
		b.line("%s = tv", b.local(slot))
		s.locals[slot] = inMemory
	})
}

// bindParams gives a direct call's collections their declared element types.
func (b *body) bindParams(s *state, fail string) {
	values := make([]operand, len(b.program.direct[b.fn].params))
	for slot := range values {
		k := s.locals[slot]
		values[slot] = operand{kind: k, expr: localVar(slot, k)}
		if !k.typed() {
			values[slot] = operand{kind: boxed, expr: b.local(slot)}
		}
	}
	b.line("if !vm.CompiledBind(%d, %s) { goto %s }", b.fn, boxes(values), fail)
}
