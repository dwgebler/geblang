package gocompile

import (
	"fmt"
	"math"
	"regexp"
	"strconv"

	"geblang/internal/bytecode"
	"geblang/internal/runtime"
)

// exactInts is the range in which every int is also a float64.
const exactInts = 1 << 53

func intLiteral(v int64) string {
	if v == math.MinInt64 {
		return "int64(math.MinInt64)"
	}
	return "int64(" + strconv.FormatInt(v, 10) + ")"
}

func (b *body) pop(s *state) operand {
	o := s.stack[len(s.stack)-1]
	s.stack = s.stack[:len(s.stack)-1]
	return o
}

// need brings n operands into Go variables, taking from the VM's stack what it still holds.
func (b *body) need(s *state, n int) bool {
	for len(s.stack) < n {
		if b.direct {
			b.failure = errUnderflow
			return false
		}
		s.base--
		name := stackVar(s.base, boxed)
		b.line("%s = vm.CompiledPop()", name)
		s.stack = append([]operand{{kind: boxed, expr: name, local: -1}}, s.stack...)
	}
	return true
}

// push adds a value held in a variable of its own.
func (b *body) push(s *state, k kind, expr string) {
	if k == null {
		s.stack = append(s.stack, operand{kind: null, local: -1})
		return
	}
	name := stackVar(s.base+len(s.stack), k)
	if name != expr {
		b.line("%s = %s", name, expr)
	}
	s.stack = append(s.stack, operand{kind: k, expr: name, local: -1})
}

func (b *body) pushInt(s *state, v int64) {
	s.stack = append(s.stack, operand{kind: intKind, expr: intLiteral(v), known: true, value: v, local: -1})
}

// pushSame puts o back after a store; its variable still holds it.
func (b *body) pushSame(s *state, o operand) {
	if o.known || o.kind == null {
		s.stack = append(s.stack, o)
		return
	}
	b.push(s, o.kind, o.expr)
}

// as returns o as a k, going to fail when a boxed value is not one; ok is false when o can never be one.
func (b *body) as(o operand, k kind, fail string) (string, bool) {
	if o.kind == k {
		return o.expr, true
	}
	if o.kind != boxed {
		return "", false
	}
	b.hint(o.local, k)
	b.line("if %s.Kind != %s { goto %s }", o.expr, k.vmKind(), fail)
	return k.unbox(o.expr), true
}

// readLocal pushes a local's value.
func (b *body) readLocal(s *state, slot int, fail string) {
	k := s.locals[slot]
	if k.typed() {
		b.push(s, k, localVar(slot, k))
		return
	}
	mem := b.local(slot)
	if b.captured.has(slot) {
		b.line("if tv, ok = bytecode.CompiledLoad(%s); !ok { goto %s }", mem, fail)
		b.push(s, boxed, "tv")
		return
	}
	if b.buffers.has(slot) {
		b.line("if tv, ok = bytecode.CompiledLoad(%s); !ok { goto %s }", mem, fail)
		b.push(s, boxed, "tv")
		s.stack[len(s.stack)-1].local = slot
		return
	}
	if want := b.guess[slot]; want.typed() {
		b.line("if %s.Kind != %s { goto %s }", mem, want.vmKind(), fail)
		if k == inMemory {
			b.line("%s = %s", localVar(slot, want), want.unbox(mem))
			s.locals[slot] = want
			b.push(s, want, localVar(slot, want))
			return
		}
		b.push(s, want, want.unbox(mem))
		return
	}
	if !b.direct {
		b.line("if !bytecode.CompiledPlain(%s) { goto %s }", mem, fail)
	} else if k == unknown {
		b.line("if %s.Kind == runtime.VMKindUnset { goto %s }", mem, fail)
	}
	b.push(s, boxed, mem)
	s.stack[len(s.stack)-1].local = slot
}

func (b *body) readGlobal(s *state, slot int, fail string) {
	b.usesGlobal(slot)
	k := s.globals[slot]
	if k.typed() {
		b.push(s, k, globalVar(slot, k))
		return
	}
	mem := global(slot)
	want := b.globalGuess[slot]
	if b.globalBuffers[slot] {
		b.line("if tv, ok = bytecode.CompiledLoad(%s); !ok { goto %s }", mem, fail)
		b.push(s, boxed, "tv")
		s.stack[len(s.stack)-1].local = globalOrigin(slot)
		return
	}
	if !want.typed() {
		b.line("if !bytecode.CompiledPlain(%s) { goto %s }", mem, fail)
		b.push(s, boxed, mem)
		s.stack[len(s.stack)-1].local = globalOrigin(slot)
		return
	}
	b.line("if %s.Kind != %s { goto %s }", mem, want.vmKind(), fail)
	if b.written[slot] {
		b.line("%s = %s", globalVar(slot, want), want.unbox(mem))
		s.globals[slot] = want
		b.push(s, want, globalVar(slot, want))
		return
	}
	b.push(s, want, want.unbox(mem))
}

// globalOrigin marks, in operand.local, a value that came from a global.
func globalOrigin(slot int) int { return -2 - slot }

func (b *body) usesGlobal(slot int) { b.globals = max(b.globals, slot+1, int(b.chunk.GlobalCount)) }

// writeLocal stores o in a local; fresh replaces whatever the slot holds, even a captured variable.
func (b *body) writeLocal(s *state, slot int, o operand, fresh bool, fail string) {
	if b.captured.has(slot) {
		if fresh {
			b.line("%s = %s", b.local(slot), o.kind.box(o.expr))
		} else {
			b.line("if !bytecode.CompiledStore(&%s, %s) { goto %s }", b.local(slot), o.kind.box(o.expr), fail)
		}
		s.locals[slot] = unknown
		return
	}
	if !fresh && !b.direct && !s.locals[slot].typed() {
		b.line("if !bytecode.CompiledReplaceable(%s) { goto %s }", b.local(slot), fail)
	}
	if o.kind.typed() {
		note(b.seen, slot, o.kind)
		b.line("%s = %s", localVar(slot, o.kind), o.expr)
		s.locals[slot] = o.kind
		return
	}
	b.boxedStore[slot] = true
	b.line("%s = %s", b.local(slot), o.kind.box(o.expr))
	s.locals[slot] = inMemory
}

func (b *body) writeGlobal(s *state, slot int, o operand, fail string) {
	b.usesGlobal(slot)
	if !s.globals[slot].typed() {
		b.line("if !bytecode.CompiledReplaceable(%s) { goto %s }", global(slot), fail)
	}
	if o.kind.typed() {
		note(b.globalSeen, slot, o.kind)
		b.line("%s = %s", globalVar(slot, o.kind), o.expr)
		b.line("d%d = true", slot)
		b.line("if vm.CompiledShared() { vm.CompiledStoreGlobal(%d, %s); d%d = false }", slot, o.kind.box(globalVar(slot, o.kind)), slot)
		s.globals[slot] = o.kind
		return
	}
	b.line("vm.CompiledStoreGlobal(%d, %s)", slot, o.kind.box(o.expr))
	b.line("d%d = false", slot)
	s.globals[slot] = inMemory
}

type intOp byte

// intArith writes l op r to ti, going to fail where the VM would leave int64 or report an error.
func (b *body) intArith(op intOp, l, r operand, fail string) {
	// Go rejects literals whose result it can see is out of range or a division by zero.
	if l.known {
		b.line("xi = %s", l.expr)
		l = operand{kind: intKind, expr: "xi"}
	}
	if r.known && (r.value == 0 && (op == '%' || op == '/') || (r.value < 0 || r.value > 62) && (op == '<' || op == '>')) {
		b.line("yi = %s", r.expr)
		r = operand{kind: intKind, expr: "yi"}
	}
	switch op {
	case '+':
		b.line("ti = %s + %s", l.expr, r.expr)
		switch {
		case r.known && r.value >= 0:
			b.line("if ti < %s { goto %s }", l.expr, fail)
		case r.known:
			b.line("if ti > %s { goto %s }", l.expr, fail)
		default:
			b.line("if (%s^ti)&(%s^ti) < 0 { goto %s }", l.expr, r.expr, fail)
		}
	case '-':
		b.line("ti = %s - %s", l.expr, r.expr)
		switch {
		case r.known && r.value >= 0:
			b.line("if ti > %s { goto %s }", l.expr, fail)
		case r.known:
			b.line("if ti < %s { goto %s }", l.expr, fail)
		default:
			b.line("if (%s^%s)&(%s^ti) < 0 { goto %s }", l.expr, r.expr, l.expr, fail)
		}
	case '*':
		b.line("if ti, ok = runtime.MulInt64(%s, %s); !ok { goto %s }", l.expr, r.expr, fail)
	case '%':
		if r.known && r.value > 0 {
			b.line("if ti = %s %% %d; ti < 0 { ti += %d }", l.expr, r.value, r.value)
			return
		}
		b.line("if %s == 0 { goto %s }", r.expr, fail)
		b.line("if ti = %s %% %s; ti != 0 && (%s < 0) != (%s < 0) { ti += %s }", l.expr, r.expr, l.expr, r.expr, r.expr)
	case '/':
		if r.known && r.value > 0 {
			b.line("if ti = %s / %d; ti*%d > %s { ti-- }", l.expr, r.value, r.value, l.expr)
			return
		}
		b.line("if %s == 0 || %s == -1 { goto %s }", r.expr, r.expr, fail)
		b.line("if ti = %s / %s; ti*%s != %s && (%s < 0) != (%s < 0) { ti-- }", l.expr, r.expr, r.expr, l.expr, l.expr, r.expr)
	case '&', '|', '^':
		b.line("ti = %s %c %s", l.expr, op, r.expr)
	case '<':
		b.line("if %s < 0 || %s > 62 { goto %s }", r.expr, r.expr, fail)
		b.line("if ti = %s << uint64(%s); ti >> uint64(%s) != %s { goto %s }", l.expr, r.expr, r.expr, l.expr, fail)
	case '>':
		b.line("if %s < 0 { goto %s }", r.expr, fail)
		b.line("ti = %s >> uint64(%s)", l.expr, r.expr)
	}
}

// pairKind decides how to treat two operands; 0 means the VM has to.
func pairKind(l, r operand) kind {
	switch {
	case l.kind == null || r.kind == null || l.kind == boolean || r.kind == boolean:
		return 0
	case l.kind == float || r.kind == float:
		return float
	}
	return intKind
}

// numbers returns both operands as k, turning an int into the equal float.
func (b *body) numbers(l, r operand, k kind, fail string) (operand, operand) {
	convert := func(o operand) operand {
		if k == float && o.kind == intKind {
			return operand{kind: float, expr: "float64(" + o.expr + ")"}
		}
		expr, _ := b.as(o, k, fail)
		return operand{kind: k, expr: expr, known: o.known, value: o.value}
	}
	return convert(l), convert(r)
}

var intOps = map[bytecode.Op]intOp{
	bytecode.OpAdd: '+', bytecode.OpAddInt: '+', bytecode.OpSub: '-', bytecode.OpSubInt: '-', bytecode.OpMul: '*', bytecode.OpMulInt: '*',
	bytecode.OpMod: '%', bytecode.OpModInt: '%', bytecode.OpIntDiv: '/',
	bytecode.OpBitAnd: '&', bytecode.OpBitOr: '|', bytecode.OpBitXor: '^', bytecode.OpLShift: '<', bytecode.OpRShift: '>',
}

func (b *body) arithmetic(s *state, op bytecode.Op, fail string) bool {
	r, l := b.pop(s), b.pop(s)
	k := pairKind(l, r)
	code, hasInt := intOps[op]
	if k == intKind && hasInt {
		l, r = b.numbers(l, r, k, fail)
		b.intArith(code, l, r, fail)
		b.push(s, intKind, "ti")
		return true
	}
	if k != float || code == '&' || code == '|' || code == '^' || code == '<' || code == '>' {
		return false
	}
	l, r = b.numbers(l, r, k, fail)
	// The conversions stop Go from fusing a multiplication with what follows it.
	switch op {
	case bytecode.OpAdd, bytecode.OpAddInt:
		b.push(s, float, fmt.Sprintf("float64(%s + %s)", l.expr, r.expr))
	case bytecode.OpSub, bytecode.OpSubInt:
		b.push(s, float, fmt.Sprintf("float64(%s - %s)", l.expr, r.expr))
	case bytecode.OpMul, bytecode.OpMulInt:
		b.push(s, float, fmt.Sprintf("float64(%s * %s)", l.expr, r.expr))
	case bytecode.OpDiv:
		b.line("tf = %s", r.expr)
		b.push(s, float, fmt.Sprintf("float64(%s / tf)", l.expr))
	case bytecode.OpPow:
		b.push(s, float, fmt.Sprintf("math.Pow(%s, %s)", l.expr, r.expr))
	case bytecode.OpIntDiv, bytecode.OpMod, bytecode.OpModInt:
		b.line("tf = %s", r.expr)
		b.line("if tf == 0 { goto %s }", fail)
		if op == bytecode.OpIntDiv {
			b.push(s, float, fmt.Sprintf("math.Floor(%s / tf)", l.expr))
		} else {
			b.push(s, float, fmt.Sprintf("bytecode.CompiledFloatMod(%s, tf)", l.expr))
		}
	default:
		return false
	}
	return true
}

var comparisons = map[bytecode.Op]string{
	bytecode.OpLess: "<", bytecode.OpLessInt: "<", bytecode.OpGreater: ">", bytecode.OpGreaterInt: ">",
	bytecode.OpLessEqual: "<=", bytecode.OpLessEqualInt: "<=", bytecode.OpGreaterEqual: ">=", bytecode.OpGreaterEqualInt: ">=",
	bytecode.OpEqual: "==", bytecode.OpEqualInt: "==",
	// A jump is taken when its comparison fails, except the last.
	bytecode.OpJumpIfNotLessInt: ">=", bytecode.OpJumpIfNotLessEqualInt: ">", bytecode.OpJumpIfNotGreaterInt: "<=",
	bytecode.OpJumpIfNotGreaterEqualInt: "<", bytecode.OpJumpIfNotEqualInt: "!=", bytecode.OpJumpIfEqualInt: "==",
}

// comparison returns the Go condition for l op r; ok is false when the VM has to decide.
func (b *body) comparison(op string, l, r operand, fail string) (string, bool) {
	if op == "==" || op == "!=" {
		if l.kind == null || r.kind == null || l.kind == boxed && r.kind == boxed {
			same := "true"
			switch {
			case l.kind.typed() || r.kind.typed():
				same = "false"
			case l.kind == null && r.kind == boxed:
				same = r.expr + ".IsNull()"
			case r.kind == null && l.kind == boxed:
				same = l.expr + ".IsNull()"
			case l.kind == boxed:
				b.line("if tb, ok = bytecode.CompiledEqual(%s, %s); !ok { goto %s }", l.expr, r.expr, fail)
				same = "tb"
			}
			if op == "!=" {
				return "!" + same, true
			}
			return same, true
		}
		if l.kind == boolean || r.kind == boolean {
			left, lok := b.as(l, boolean, fail)
			right, rok := b.as(r, boolean, fail)
			return left + " " + op + " " + right, lok && rok
		}
	}
	k := pairKind(l, r)
	if k == 0 {
		return "", false
	}
	if k == float {
		for _, o := range []operand{l, r} {
			if o.kind == intKind && !(o.known && o.value >= -exactInts && o.value <= exactInts) {
				b.line("if %s < -%d || %s > %d { goto %s }", o.expr, exactInts, o.expr, exactInts, fail)
			}
		}
	}
	mixed := [2]kind{l.kind, r.kind}
	l, r = b.numbers(l, r, k, fail)
	if k == float {
		// The VM treats NaN as equal to everything.
		for i, o := range []operand{l, r} {
			if mixed[i] != intKind {
				b.line("if %s != %s { goto %s }", o.expr, o.expr, fail)
			}
		}
	}
	return l.expr + " " + op + " " + r.expr, true
}

// branch leaves for target when condition holds.
func (b *body) branch(condition string, target int, s *state) {
	b.line("if %s {", condition)
	b.edge(target, s)
	b.line("}")
}

// step writes the Go form of the instruction at ip and reports whether control goes on to the next one.
func (b *body) step(ip int, s *state) bool {
	instruction := &b.chunk.Instructions[ip]
	pops, pushes, alone := b.program.effect(instruction)
	_, leaf := b.program.leaf(instruction)
	if !b.direct || leaf || pushes != 1 || !alone || !compiles(instruction) || !b.need(s, pops) {
		return b.stepOr(ip, s, "")
	}
	before, written := s.clone(), b.out.Len()
	fail := fmt.Sprintf("Y%d", b.slows)
	b.slows++
	goesOn := b.stepOr(ip, s, fail)
	if !goesOn || b.failure != nil || !regexp.MustCompile("goto "+fail+`\b`).MatchString(b.out.String()[written:]) {
		return goesOn
	}
	result := s.stack[len(s.stack)-1]
	after := s.clone()
	after.stack = after.stack[:len(after.stack)-1]
	b.slowly(ip, fail, pops, pushes, result.kind, before, after, s)
	return true
}

func (b *body) stepOr(ip int, s *state, fail string) bool {
	instruction := &b.chunk.Instructions[ip]
	operands := instruction.Operands
	op := instruction.Op
	need, leaf := b.program.leaf(instruction)
	if !leaf {
		need = stackNeed(instruction)
		if b.direct && need == 0 {
			need, _, _ = b.program.effect(instruction)
		}
	}
	if !b.need(s, need) {
		return false
	}
	before := s.clone()
	if fail == "" {
		fail = b.exit(b.start(ip), before, leave)
	}
	// giveUp leaves the instruction to the VM for good.
	giveUp := func() bool {
		if b.returns[b.index[ip]] {
			b.mismatch = true
		}
		if _, jumps := instruction.JumpTarget(); !jumps && (b.direct && b.program.runsAlone(instruction) || !b.direct && !noValue(instruction)) {
			*s = *before.clone()
			b.alone(ip, s)
			return true
		}
		b.line("goto %s", fail)
		return false
	}
	switch op {
	case bytecode.OpNoop:
	case bytecode.OpConstant:
		if operands[0] < 0 || int(operands[0]) >= len(b.chunk.Constants) {
			return giveUp()
		}
		switch v := b.chunk.Constants[operands[0]].(type) {
		case runtime.SmallInt:
			b.pushInt(s, v.Value)
		case runtime.Bool:
			b.push(s, boolean, strconv.FormatBool(v.Value))
		case runtime.Float:
			b.push(s, float, fmt.Sprintf("math.Float64frombits(0x%x)", math.Float64bits(v.Value)))
		case runtime.Null:
			b.push(s, null, "")
		case runtime.String, runtime.Decimal, runtime.Int:
			b.push(s, boxed, fmt.Sprintf("vm.CompiledConstant(%d)", operands[0]))
		case runtime.BytecodeClass:
			b.push(s, boxed, fmt.Sprintf("vm.CompiledClass(%d)", operands[0]))
		default:
			return giveUp()
		}
	case bytecode.OpJumpIfArgPresent:
		b.branch("!bytecode.CompiledPending("+b.local(int(operands[1]))+")", int(operands[0]), s)
	case bytecode.OpStoreDefaultArg:
		if len(s.stack) == 0 {
			b.failure = errUnderflow
			return false
		}
		o, slot := b.pop(s), int(operands[0])
		b.boxedStore[slot] = true
		b.line("if !vm.CompiledParam(%d, %d, %s) { goto %s }", operands[1], operands[2], o.kind.box(o.expr), fail)
		b.line("%s = %s", b.local(slot), o.kind.box(o.expr))
	case bytecode.OpUnpackList:
		targets := operands[2:]
		b.line("if items, whole := bytecode.CompiledUnpack(%s, %d); !whole { goto %s } else {", b.variable(s, int(operands[0]), false, fail), len(targets), fail)
		for i, slot := range targets {
			b.boxedStore[int(slot)] = true
			b.line("if !bytecode.CompiledStore(&%s, runtime.VMValueOfResult(items[%d])) { goto %s }", b.local(int(slot)), i, fail)
			s.locals[slot] = unknown
		}
		b.line("}")
	case bytecode.OpPushExceptionHandler:
		if !b.direct {
			b.runInPlace(ip, s)
			break
		}
		s.tries = append(s.tries, int(operands[0]), len(s.stack))
	case bytecode.OpPopExceptionHandler:
		if !b.direct {
			b.runInPlace(ip, s)
			break
		}
		if len(s.tries) == 0 {
			b.failure = errUnderflow
			return false
		}
		s.tries = s.tries[:len(s.tries)-2]
	case bytecode.OpPop:
		b.pop(s)
	case bytecode.OpDup:
		b.pushSame(s, s.stack[len(s.stack)-1])
	case bytecode.OpJump:
		b.edge(int(operands[0]), s)
		return false
	case bytecode.OpJumpIfFalse:
		condition, ok := b.as(b.pop(s), boolean, fail)
		if !ok {
			return giveUp()
		}
		b.branch("!"+condition, int(operands[0]), s)
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpIntDiv, bytecode.OpMod, bytecode.OpPow,
		bytecode.OpAddInt, bytecode.OpSubInt, bytecode.OpMulInt, bytecode.OpModInt,
		bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpLShift, bytecode.OpRShift:
		if l, r := s.stack[len(s.stack)-2], s.stack[len(s.stack)-1]; generic(op, l, r) {
			b.pop(s)
			b.pop(s)
			b.quick(ip, s, before, 2, func(fail string) {
				b.line("if tv, ok = vm.CompiledArith(%d, %s, %s); !ok { goto %s }", op, l.kind.box(l.expr), r.kind.box(r.expr), fail)
			})
			return true
		}
		if !b.arithmetic(s, op, fail) {
			return giveUp()
		}
	case bytecode.OpEqual, bytecode.OpLess, bytecode.OpGreater, bytecode.OpLessEqual, bytecode.OpGreaterEqual,
		bytecode.OpEqualInt, bytecode.OpLessInt, bytecode.OpGreaterInt, bytecode.OpLessEqualInt, bytecode.OpGreaterEqualInt:
		r, l := b.pop(s), b.pop(s)
		if generic(op, l, r) {
			b.line("if nx, ok = bytecode.CompiledCompare(%s, %s); !ok { goto %s }", l.kind.box(l.expr), r.kind.box(r.expr), fail)
			b.push(s, boolean, "nx "+comparisons[op]+" 0")
			return true
		}
		condition, ok := b.comparison(comparisons[op], l, r, fail)
		if !ok {
			return giveUp()
		}
		b.push(s, boolean, condition)
	case bytecode.OpJumpIfNotLessInt, bytecode.OpJumpIfNotLessEqualInt, bytecode.OpJumpIfNotGreaterInt,
		bytecode.OpJumpIfNotGreaterEqualInt, bytecode.OpJumpIfNotEqualInt, bytecode.OpJumpIfEqualInt:
		r, l := b.pop(s), b.pop(s)
		if pairKind(l, r) != intKind {
			return giveUp()
		}
		l, r = b.numbers(l, r, intKind, fail)
		b.branch(l.expr+" "+comparisons[op]+" "+r.expr, int(operands[0]), s)
	case bytecode.OpNot:
		value, ok := b.as(b.pop(s), boolean, fail)
		if !ok {
			return giveUp()
		}
		b.push(s, boolean, "!"+value)
	case bytecode.OpBoolXor:
		r, l := b.pop(s), b.pop(s)
		left, lok := b.as(l, boolean, fail)
		right, rok := b.as(r, boolean, fail)
		if !lok || !rok {
			return giveUp()
		}
		b.push(s, boolean, left+" != "+right)
	case bytecode.OpNegate:
		o := b.pop(s)
		switch o.kind {
		case float:
			b.push(s, float, "-"+o.expr)
		case intKind, boxed:
			value, _ := b.as(o, intKind, fail)
			b.line("if ti = %s; ti == math.MinInt64 { goto %s }", value, fail)
			b.push(s, intKind, "-ti")
		default:
			return giveUp()
		}
	case bytecode.OpTypeAssert, bytecode.OpCast:
		if !b.convert(s, instruction, fail) {
			if f := b.fn; f >= 0 && (len(b.chunk.Functions[f].TypeParameters) > 0 || len(b.chunk.Functions[f].OuterTypeParameters) > 0) {
				return giveUp()
			}
			*s = *before.clone()
			o := b.pop(s)
			helper := "CompiledAssert"
			if op == bytecode.OpCast {
				helper = "CompiledCast"
			}
			b.quick(ip, s, before, 1, func(fail string) {
				if op == bytecode.OpCast && operands[1] != 0 && b.program.text(operands[0]) == "string" {
					b.line("if tv = %s; !bytecode.CompiledIsString(tv) {", o.kind.box(o.expr))
					b.line("if tv, ok = vm.CompiledCast(%d, tv); !ok { goto %s }", ip, fail)
					b.line("}")
					return
				}
				b.line("if tv, ok = vm.%s(%d, %s); !ok { goto %s }", helper, ip, o.kind.box(o.expr), fail)
			})
		}
	case bytecode.OpGetLocal:
		slot := int(operands[0])
		if !b.direct && !s.locals[slot].typed() && (b.captured.has(slot) || !b.guess[slot].typed()) {
			b.quick(ip, s, before, 0, func(fail string) {
				b.line("if tv, ok = bytecode.CompiledLoad(%s); !ok { goto %s }", b.local(slot), fail)
			})
			if !b.captured.has(slot) {
				s.stack[len(s.stack)-1].local = slot
			}
			break
		}
		b.readLocal(s, slot, fail)
	case bytecode.OpSetLocal, bytecode.OpDefineLocal:
		o := b.pop(s)
		b.writeLocal(s, int(operands[0]), o, op == bytecode.OpDefineLocal, fail)
		if op == bytecode.OpSetLocal && !instruction.Discard {
			b.pushSame(s, o)
		}
	case bytecode.OpGetGlobal:
		b.readGlobal(s, int(operands[0]), fail)
	case bytecode.OpSetGlobal:
		o := b.pop(s)
		b.writeGlobal(s, int(operands[0]), o, fail)
		if !instruction.Discard {
			b.pushSame(s, o)
		}
	case bytecode.OpTailCall:
		return b.tailCall(ip, s, fail, giveUp)
	case bytecode.OpCall, bytecode.OpCallResolvedMethod, bytecode.OpCallGuardedMethod, bytecode.OpMethodCall, bytecode.OpCallImported, bytecode.OpCallResolvedStatic,
		bytecode.OpConstructClass, bytecode.OpCallParentConstructor:
		if leaf {
			b.leafStep(ip, s, before)
			return true
		}
		return b.call(ip, s, before, giveUp)
	case bytecode.OpPlantIntLiteralArgs:
		if !b.plants(ip) {
			b.alone(ip, s)
		}
	case bytecode.OpReturn:
		return b.giveBack(s, fail, giveUp)
	case bytecode.OpBindCollectionParams:
		b.bindParams(s, fail)
	default:
		if leaf {
			b.leafStep(ip, s, before)
			return true
		}
		if quick(instruction) {
			return b.quickStep(ip, s, before, fail)
		}
		if inPlace[op] || b.direct && b.program.runsAlone(instruction) {
			b.alone(ip, s)
			return true
		}
		return b.fused(ip, s, fail, giveUp)
	}
	return true
}

// stackNeed is how many operands the instruction takes.
func stackNeed(i *bytecode.Instruction) int {
	switch i.Op {
	case bytecode.OpPop, bytecode.OpDup, bytecode.OpJumpIfFalse, bytecode.OpNot, bytecode.OpNegate, bytecode.OpTypeAssert, bytecode.OpCast,
		bytecode.OpSetLocal, bytecode.OpDefineLocal, bytecode.OpSetGlobal, bytecode.OpReturn:
		return 1
	case bytecode.OpCall, bytecode.OpTailCall:
		return int(i.Operands[1])
	case bytecode.OpBoolXor:
		return 2
	case bytecode.OpCallResolvedMethod, bytecode.OpCallGuardedMethod:
		return int(i.Operands[1]) + 1
	case bytecode.OpMethodCall, bytecode.OpCallImported:
		return int(i.Operands[1]) + 1
	case bytecode.OpConstructClass:
		return int(i.Operands[1])
	case bytecode.OpCallParentConstructor:
		return max(0, int(i.Operands[1])+1)
	case bytecode.OpCallResolvedStatic:
		return int(i.Operands[2])
	}
	if quick(i) {
		return quickNeed(i)
	}
	_, arithmetic := intOps[i.Op]
	_, compares := comparisons[i.Op]
	if arithmetic || compares || i.Op == bytecode.OpDiv || i.Op == bytecode.OpPow {
		return 2
	}
	return 0
}

// convert handles a declared type check or a cast to a simple type.
func (b *body) convert(s *state, instruction *bytecode.Instruction, fail string) bool {
	if b.fn >= 0 && (len(b.chunk.Functions[b.fn].TypeParameters) > 0 || len(b.chunk.Functions[b.fn].OuterTypeParameters) > 0) {
		return false
	}
	name, ok := b.chunk.Constants[instruction.Operands[0]].(runtime.String)
	// A cast's second operand is 0 when its type may be an alias that only looks like a simple type.
	if !ok || instruction.Op == bytecode.OpCast && instruction.Operands[1] == 0 {
		return false
	}
	o := b.pop(s)
	if name.Value == "string" {
		if o.kind != boxed || instruction.Op == bytecode.OpCast {
			return false
		}
		b.line("if !bytecode.CompiledIsString(%s) { goto %s }", o.expr, fail)
		b.push(s, boxed, o.expr)
		return true
	}
	k, ok := kindOfType(name.Value)
	switch {
	case !ok || !k.typed():
		return false
	case k == float && o.kind == intKind:
		b.push(s, float, "float64("+o.expr+")")
		return true
	case o.known && k == intKind:
		b.pushSame(s, o)
		return true
	}
	value, ok := b.as(o, k, fail)
	if !ok {
		return false
	}
	b.push(s, k, value)
	return true
}

func (b *body) readInt(s *state, slot int, isGlobal bool, fail string) (operand, bool) {
	if isGlobal {
		b.readGlobal(s, slot, fail)
	} else {
		b.readLocal(s, slot, fail)
	}
	o := b.pop(s)
	if o.kind == boxed && o.local <= -2 {
		note(b.globalSeen, slot, intKind)
	}
	expr, ok := b.as(o, intKind, fail)
	return operand{kind: intKind, expr: expr, local: -1}, ok
}

// fused handles the instructions that name their operands' slots.
func (b *body) fused(ip int, s *state, fail string, giveUp func() bool) bool {
	instruction := &b.chunk.Instructions[ip]
	operands := instruction.Operands
	constant := func(v int64) operand { return operand{kind: intKind, expr: intLiteral(v), known: true, value: v} }
	store := func(slot int, isGlobal bool, o operand) {
		if isGlobal {
			b.writeGlobal(s, slot, o, fail)
		} else {
			b.writeLocal(s, slot, o, false, fail)
		}
	}
	code := intOp('+')
	switch instruction.Op {
	case bytecode.OpDecLocalInt, bytecode.OpDecGlobalInt, bytecode.OpLocalSubIntConst, bytecode.OpSubLocalIntLocal, bytecode.OpSubLocalIntConst,
		bytecode.OpSubLocalIntGlobal, bytecode.OpSubGlobalIntGlobal, bytecode.OpSubGlobalIntConst, bytecode.OpSubGlobalIntLocal:
		code = '-'
	}
	result := operand{kind: intKind, expr: "ti", local: -1}
	switch op := instruction.Op; op {
	case bytecode.OpIncLocalInt, bytecode.OpDecLocalInt, bytecode.OpIncGlobalInt, bytecode.OpDecGlobalInt:
		slot, isGlobal := int(operands[0]), op == bytecode.OpIncGlobalInt || op == bytecode.OpDecGlobalInt
		old, ok := b.readInt(s, slot, isGlobal, fail)
		if !ok {
			return giveUp()
		}
		b.intArith(code, old, constant(1), fail)
		if !instruction.Discard {
			b.push(s, intKind, old.expr)
		}
		store(slot, isGlobal, result)
	case bytecode.OpLocalAddIntConst, bytecode.OpLocalSubIntConst:
		value, ok := b.readInt(s, int(operands[0]), false, fail)
		if !ok {
			return giveUp()
		}
		b.intArith(code, value, constant(operands[1]), fail)
		b.push(s, intKind, "ti")
	case bytecode.OpJumpIfLocalCmpIntConst, bytecode.OpJumpIfLocalCmpIntGlobal:
		l, ok := b.readInt(s, int(operands[1]), false, fail)
		if !ok {
			return giveUp()
		}
		r := constant(operands[2])
		if op == bytecode.OpJumpIfLocalCmpIntGlobal {
			b.push(s, intKind, l.expr)
			r, ok = b.readInt(s, int(operands[2]), true, fail)
			l = b.pop(s)
			if !ok {
				return giveUp()
			}
		}
		b.branch(l.expr+" "+comparisons[bytecode.Op(operands[3])]+" "+r.expr, int(operands[0]), s)
	case bytecode.OpJumpIfModNotZero, bytecode.OpJumpIfModZero:
		value, ok := b.readInt(s, int(operands[1]), false, fail)
		if !ok {
			return giveUp()
		}
		test := "=="
		if op == bytecode.OpJumpIfModNotZero {
			test = "!="
		}
		b.branch(fmt.Sprintf("%s %% %s %s 0", value.expr, intLiteral(operands[2]), test), int(operands[0]), s)
	default:
		return b.selfArith(s, instruction, code, constant, store, fail, giveUp)
	}
	return true
}

// selfArith handles x = x + y and x = x - y.
func (b *body) selfArith(s *state, instruction *bytecode.Instruction, code intOp, constant func(int64) operand, store func(int, bool, operand), fail string, giveUp func() bool) bool {
	slot, source := int(instruction.Operands[0]), instruction.Operands[1]
	isGlobal := false
	switch instruction.Op {
	case bytecode.OpAddGlobalIntGlobal, bytecode.OpSubGlobalIntGlobal, bytecode.OpAddGlobalIntConst, bytecode.OpSubGlobalIntConst,
		bytecode.OpAddGlobalIntLocal, bytecode.OpSubGlobalIntLocal:
		isGlobal = true
	}
	l, ok := b.readInt(s, slot, isGlobal, fail)
	if !ok {
		return giveUp()
	}
	r := constant(source)
	switch instruction.Op {
	case bytecode.OpAddLocalIntConst, bytecode.OpSubLocalIntConst, bytecode.OpAddGlobalIntConst, bytecode.OpSubGlobalIntConst:
	default:
		b.push(s, intKind, l.expr)
		r, ok = b.readInt(s, int(source), instruction.Op == bytecode.OpAddLocalIntGlobal || instruction.Op == bytecode.OpSubLocalIntGlobal ||
			instruction.Op == bytecode.OpAddGlobalIntGlobal || instruction.Op == bytecode.OpSubGlobalIntGlobal, fail)
		l = b.pop(s)
		if !ok {
			return giveUp()
		}
	}
	b.intArith(code, l, r, fail)
	store(slot, isGlobal, operand{kind: intKind, expr: "ti", local: -1})
	if !instruction.Discard {
		b.push(s, intKind, "ti")
	}
	return true
}

// giveBack returns from a direct call.
func (b *body) giveBack(s *state, fail string, giveUp func() bool) bool {
	info := b.program.direct[b.fn]
	o := b.pop(s)
	value := ""
	switch {
	case info.result == boxed:
		if info.checkedResult {
			b.line("if !vm.CompiledReturn(%d, %s) { goto %s }", b.fn, o.kind.box(o.expr), fail)
		}
		value = o.kind.box(o.expr)
	case info.result == float && o.kind == intKind:
		value = "float64(" + o.expr + ")"
	default:
		expr, ok := b.as(o, info.result, fail)
		if !ok {
			return giveUp()
		}
		value = expr
	}
	for _, slot := range sortedSlots(s.globals) {
		if s.globals[slot].typed() {
			b.storeGlobal(slot, s.globals[slot])
		}
	}
	b.line("return %s, true", value)
	return false
}
