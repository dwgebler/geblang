package gocompile

import (
	"slices"

	"geblang/internal/bytecode"
)

// unit is one function of a chunk, or its top level, as the set of instructions reachable from its entries.
type unit struct {
	chunk  *bytecode.Chunk
	fn     int // -1 at the top level
	name   string
	starts []int
	params int
	locals int

	reach         []int // reachable positions in order
	index         map[int]int
	returns       []bool // by position in reach: a return can follow
	assigned      []slotSet
	live          []slotSet
	captured      slotSet // slots that may hold a cell shared with a closure
	buffers       slotSet // slots that may hold the buffer of a string that is being built
	globalBuffers map[int]bool
}

type slotSet []uint64

func newSlotSet(n int) slotSet { return make(slotSet, (n+63)/64) }

func (s slotSet) has(slot int) bool { return s[slot/64]&(1<<(slot%64)) != 0 }
func (s slotSet) add(slot int)      { s[slot/64] |= 1 << (slot % 64) }

func (s slotSet) fill() {
	for i := range s {
		s[i] = ^uint64(0)
	}
}

// merge ors other in and reports a change.
func (s slotSet) merge(other slotSet) bool {
	changed := false
	for i, bits := range other {
		if s[i]|bits != s[i] {
			s[i] |= bits
			changed = true
		}
	}
	return changed
}

func (s slotSet) intersect(other slotSet) bool {
	changed := false
	for i, bits := range other {
		if s[i]&bits != s[i] {
			s[i] &= bits
			changed = true
		}
	}
	return changed
}

func newUnit(chunk *bytecode.Chunk, fn int) *unit {
	u := &unit{chunk: chunk, fn: fn, name: "top level", locals: int(chunk.TopLevelLocalCount), starts: []int{0}}
	if fn >= 0 {
		f := &chunk.Functions[fn]
		u.name, u.locals, u.params = f.Name, int(f.LocalCount), len(f.ParamSlots)+int(f.UpvalueCount)
		u.starts = []int{int(f.Entry)}
		if f.ParameterEntry != f.Entry {
			u.starts = append(u.starts, int(f.ParameterEntry))
		}
	}
	u.trace()
	return u
}

// next returns where control can go after the instruction at ip within this function.
func (u *unit) next(ip int) []int {
	instruction := &u.chunk.Instructions[ip]
	target, jumps := instruction.JumpTarget()
	var out []int
	switch instruction.Op {
	case bytecode.OpJump, bytecode.OpReturn, bytecode.OpThrow, bytecode.OpRethrow, bytecode.OpTailCall, bytecode.OpRuntimeError, bytecode.OpMatchError:
	default:
		if ip+1 < len(u.chunk.Instructions) {
			out = append(out, ip+1)
		}
	}
	if jumps && target < len(u.chunk.Instructions) {
		out = append(out, target)
	}
	return out
}

func (u *unit) trace() {
	u.index = map[int]int{}
	work := []int{}
	visit := func(ip int) {
		if _, seen := u.index[ip]; !seen && ip >= 0 && ip < len(u.chunk.Instructions) {
			u.index[ip] = 0
			work = append(work, ip)
		}
	}
	for _, ip := range u.starts {
		visit(ip)
	}
	for len(work) > 0 {
		ip := work[len(work)-1]
		work = work[:len(work)-1]
		u.reach = append(u.reach, ip)
		for _, next := range u.next(ip) {
			visit(next)
		}
	}
	slices.Sort(u.reach)
	for i, ip := range u.reach {
		u.index[ip] = i
		for _, slot := range localOperands(&u.chunk.Instructions[ip]) {
			u.locals = max(u.locals, slot+1)
		}
	}
	u.captured, u.buffers, u.globalBuffers = newSlotSet(u.locals), newSlotSet(u.locals), map[int]bool{}
	if u.fn >= 0 {
		for slot := range min(int(u.chunk.Functions[u.fn].UpvalueCount), u.locals) {
			u.captured.add(slot)
		}
		if u.chunk.Functions[u.fn].SharesParentFrame {
			u.captured.fill()
		}
	}
	for _, ip := range u.reach {
		instruction := &u.chunk.Instructions[ip]
		switch instruction.Op {
		case bytecode.OpAppendStringConstStmt:
			u.buffers.add(int(instruction.Operands[0]))
		case bytecode.OpAppendGlobalStringConstStmt:
			u.globalBuffers[int(instruction.Operands[0])] = true
		}
		if instruction.Op == bytecode.OpMakeClosure {
			for _, slot := range localOperands(instruction) {
				u.captured.add(slot)
			}
		}
		if u.sharesFrame(instruction) {
			u.captured.fill()
		}
	}
}

// sharesFrame reports whether the instruction may run a function that works on this one's variables.
func (u *unit) sharesFrame(i *bytecode.Instruction) bool {
	switch i.Op {
	case bytecode.OpCall, bytecode.OpTailCall, bytecode.OpCallSpread:
		return i.Operands[0] >= 0 && int(i.Operands[0]) < len(u.chunk.Functions) && u.chunk.Functions[i.Operands[0]].SharesParentFrame
	case bytecode.OpBindFunction, bytecode.OpMakeOverloaded:
		return true
	}
	return false
}

// solve runs the per-slot and per-instruction analyses that do not depend on types.
func (u *unit) solve() {
	n := len(u.reach)
	u.returns = make([]bool, n)
	u.assigned = make([]slotSet, n)
	u.live = make([]slotSet, n)
	for i := range u.reach {
		u.assigned[i], u.live[i] = newSlotSet(u.locals), newSlotSet(u.locals)
		u.assigned[i].fill()
	}
	for _, start := range u.starts {
		set := newSlotSet(u.locals)
		for slot := range min(u.params, u.locals) {
			set.add(slot)
		}
		u.assigned[u.index[start]] = set
	}
	for changed := true; changed; {
		changed = false
		for i, ip := range u.reach {
			out := slices.Clone(u.assigned[i])
			if slot, ok := assignedLocal(&u.chunk.Instructions[ip]); ok {
				out.add(slot)
			}
			for _, next := range u.next(ip) {
				changed = u.assigned[u.index[next]].intersect(out) || changed
			}
		}
	}
	// A fault inside try can reach a handler that reads any variable.
	if slices.ContainsFunc(u.reach, func(ip int) bool { return u.chunk.Instructions[ip].Op == bytecode.OpPushExceptionHandler }) {
		for i := range u.live {
			u.live[i].fill()
		}
	}
	for changed := true; changed; {
		changed = false
		for i := n - 1; i >= 0; i-- {
			ip := u.reach[i]
			instruction := &u.chunk.Instructions[ip]
			out := newSlotSet(u.locals)
			returns := instruction.Op == bytecode.OpReturn || instruction.Op == bytecode.OpTailCall
			for _, next := range u.next(ip) {
				out.merge(u.live[u.index[next]])
				returns = returns || u.returns[u.index[next]]
			}
			if returns && !u.returns[i] {
				u.returns[i] = true
				changed = true
			}
			if compiles(instruction) || quick(instruction) || inPlace[instruction.Op] {
				if instruction.Op == bytecode.OpDefineLocal {
					slot := int(instruction.Operands[0])
					out[slot/64] &^= 1 << (slot % 64)
				} else {
					for _, slot := range localOperands(instruction) {
						out.add(slot)
					}
				}
			} else if instruction.Op != bytecode.OpReturn && (!mayEnter(instruction) || u.sharesFrame(instruction)) {
				out.fill()
			}
			changed = u.live[i].merge(out) || changed
		}
	}
}

// localOperands returns the local slots a compiled instruction names.
func localOperands(i *bytecode.Instruction) []int {
	switch i.Op {
	case bytecode.OpGetLocal, bytecode.OpSetLocal, bytecode.OpDefineLocal, bytecode.OpIncLocalInt, bytecode.OpDecLocalInt,
		bytecode.OpLocalAddIntConst, bytecode.OpLocalSubIntConst, bytecode.OpAddLocalIntConst, bytecode.OpSubLocalIntConst,
		bytecode.OpAddLocalIntGlobal, bytecode.OpSubLocalIntGlobal,
		bytecode.OpAppendLocalList, bytecode.OpAppendStringConst, bytecode.OpAppendStringConstStmt, bytecode.OpPrimMethodLocal, bytecode.OpIterClose, bytecode.OpStoreDefaultArg:
		return []int{int(i.Operands[0])}
	case bytecode.OpIterInit:
		if len(i.Operands) > 0 {
			return []int{int(i.Operands[len(i.Operands)-1])}
		}
		return nil
	case bytecode.OpLoopSource:
		var slots []int
		for _, slot := range []int64{i.Operands[0], i.Operands[2]} {
			if slot >= 0 {
				slots = append(slots, int(slot))
			}
		}
		return slots
	case bytecode.OpIterNext:
		return []int{int(i.Operands[1]), int(i.Operands[2])}
	case bytecode.OpMakeClosure:
		slots := make([]int, 0, len(i.Operands))
		for _, slot := range i.Operands[min(2, len(i.Operands)):] {
			slots = append(slots, int(slot))
		}
		return slots
	case bytecode.OpAddLocalIntLocal, bytecode.OpSubLocalIntLocal:
		return []int{int(i.Operands[0]), int(i.Operands[1])}
	case bytecode.OpJumpIfLocalCmpIntConst, bytecode.OpJumpIfLocalCmpIntGlobal, bytecode.OpJumpIfModNotZero, bytecode.OpJumpIfModZero,
		bytecode.OpAddGlobalIntLocal, bytecode.OpSubGlobalIntLocal, bytecode.OpJumpIfArgPresent:
		return []int{int(i.Operands[1])}
	case bytecode.OpPlantBranchLiteralArgs:
		// After the literal positions come pairs of a position and the variable that marks it.
		var slots []int
		for at := 2 + int(i.Operands[0]); at < len(i.Operands); at += 2 {
			slots = append(slots, int(i.Operands[at]))
		}
		return slots
	}
	return nil
}

func assignedLocal(i *bytecode.Instruction) (int, bool) {
	switch i.Op {
	case bytecode.OpSetLocal, bytecode.OpDefineLocal, bytecode.OpIncLocalInt, bytecode.OpDecLocalInt,
		bytecode.OpAddLocalIntConst, bytecode.OpSubLocalIntConst, bytecode.OpAddLocalIntLocal, bytecode.OpSubLocalIntLocal,
		bytecode.OpAddLocalIntGlobal, bytecode.OpSubLocalIntGlobal:
		return int(i.Operands[0]), true
	}
	return 0, false
}

// globalOperands returns the global slots a compiled instruction reads and the one it writes, or -1.
func globalOperands(i *bytecode.Instruction) (reads []int, write int) {
	switch i.Op {
	case bytecode.OpGetGlobal:
		return []int{int(i.Operands[0])}, -1
	case bytecode.OpAppendGlobalList, bytecode.OpPrimMethodGlobal:
		return []int{int(i.Operands[0])}, -1
	case bytecode.OpAppendGlobalStringConst, bytecode.OpAppendGlobalStringConstStmt:
		return []int{int(i.Operands[0])}, int(i.Operands[0])
	case bytecode.OpSetGlobal:
		return nil, int(i.Operands[0])
	case bytecode.OpIncGlobalInt, bytecode.OpDecGlobalInt, bytecode.OpAddGlobalIntConst, bytecode.OpSubGlobalIntConst,
		bytecode.OpAddGlobalIntLocal, bytecode.OpSubGlobalIntLocal:
		return []int{int(i.Operands[0])}, int(i.Operands[0])
	case bytecode.OpAddGlobalIntGlobal, bytecode.OpSubGlobalIntGlobal:
		return []int{int(i.Operands[0]), int(i.Operands[1])}, int(i.Operands[0])
	case bytecode.OpAddLocalIntGlobal, bytecode.OpSubLocalIntGlobal:
		return []int{int(i.Operands[1])}, -1
	case bytecode.OpJumpIfLocalCmpIntGlobal:
		return []int{int(i.Operands[2])}, -1
	}
	return nil, -1
}

// compiles reports whether the generator has a Go form for the instruction, calls and returns aside.
func compiles(i *bytecode.Instruction) bool {
	switch i.Op {
	case bytecode.OpNoop, bytecode.OpConstant, bytecode.OpPop, bytecode.OpDup, bytecode.OpJump, bytecode.OpJumpIfFalse,
		bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpIntDiv, bytecode.OpMod, bytecode.OpPow,
		bytecode.OpAddInt, bytecode.OpSubInt, bytecode.OpMulInt, bytecode.OpModInt,
		bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpLShift, bytecode.OpRShift,
		bytecode.OpEqual, bytecode.OpLess, bytecode.OpGreater, bytecode.OpLessEqual, bytecode.OpGreaterEqual,
		bytecode.OpEqualInt, bytecode.OpLessInt, bytecode.OpGreaterInt, bytecode.OpLessEqualInt, bytecode.OpGreaterEqualInt,
		bytecode.OpJumpIfNotLessInt, bytecode.OpJumpIfNotLessEqualInt, bytecode.OpJumpIfNotGreaterInt,
		bytecode.OpJumpIfNotGreaterEqualInt, bytecode.OpJumpIfNotEqualInt, bytecode.OpJumpIfEqualInt,
		bytecode.OpNot, bytecode.OpNegate, bytecode.OpBoolXor,
		bytecode.OpTypeAssert, bytecode.OpCast,
		bytecode.OpGetLocal, bytecode.OpSetLocal, bytecode.OpGetGlobal, bytecode.OpSetGlobal,
		bytecode.OpIncLocalInt, bytecode.OpDecLocalInt, bytecode.OpIncGlobalInt, bytecode.OpDecGlobalInt,
		bytecode.OpLocalAddIntConst, bytecode.OpLocalSubIntConst,
		bytecode.OpJumpIfLocalCmpIntConst, bytecode.OpJumpIfLocalCmpIntGlobal,
		bytecode.OpAddLocalIntLocal, bytecode.OpSubLocalIntLocal, bytecode.OpAddLocalIntConst, bytecode.OpSubLocalIntConst,
		bytecode.OpAddLocalIntGlobal, bytecode.OpSubLocalIntGlobal,
		bytecode.OpAddGlobalIntGlobal, bytecode.OpSubGlobalIntGlobal, bytecode.OpAddGlobalIntConst, bytecode.OpSubGlobalIntConst,
		bytecode.OpAddGlobalIntLocal, bytecode.OpSubGlobalIntLocal:
		return true
	case bytecode.OpDefineLocal:
		return len(i.Operands) == 1
	case bytecode.OpJumpIfModNotZero, bytecode.OpJumpIfModZero:
		return len(i.Operands) == 3 && i.Operands[2] != 0
	}
	return false
}

// looped returns a test for positions that are in a loop.
func (u *unit) looped() func(ip int) bool {
	inLoop := newSlotSet(len(u.reach))
	for at, ip := range u.reach {
		for _, next := range u.next(ip) {
			if next <= ip {
				for i := u.index[next]; i <= at; i++ {
					inLoop.add(i)
				}
			}
		}
	}
	return func(ip int) bool {
		at, reached := u.index[ip]
		return reached && at >= 0 && inLoop.has(at)
	}
}
