package gocompile

import (
	"fmt"
	"strings"

	"geblang/internal/bytecode"
	"geblang/internal/runtime"
)

// noValue reports an instruction that always moves to another frame, which the VM does best by itself.
func noValue(i *bytecode.Instruction) bool {
	return i.Op == bytecode.OpCall || i.Op == bytecode.OpTailCall || i.Op == bytecode.OpReturn
}

// plainNew reports the construction of a class without any constructor.
func (b *body) plainNew(i *bytecode.Instruction) bool {
	if i.Op != bytecode.OpConstructClass || len(i.Operands) != 2 || i.Operands[1] != 0 {
		return false
	}
	class := b.chunk.Classes[i.Operands[0]]
	return len(class.ConstructorIndices) == 0 && len(class.TypeParameters) == 0 && class.ParentIndex < 0 && class.ParentName == ""
}

// arguments writes the checks that a call of fn with these operands needs, and returns them in the form that its Go function takes; ok is false when they never fit.
func (b *body) arguments(fn int, operands []operand, fail string) (string, bool) {
	callee := b.program.direct[fn]
	operands = b.withDefaults(fn, operands)
	var args strings.Builder
	for i, want := range callee.params {
		o := operands[i]
		switch {
		case want == boxed:
			if callee.checked[i] {
				b.line("if !vm.CompiledParam(%d, %d, %s) { goto %s }", fn, i, o.kind.box(o.expr), fail)
			}
			args.WriteString(", " + o.kind.box(o.expr))
		case want == float && o.kind == intKind:
			args.WriteString(", float64(" + o.expr + ")")
		default:
			expr, ok := b.as(o, want, fail)
			if !ok {
				return "", false
			}
			args.WriteString(", " + expr)
		}
	}
	return args.String(), true
}

// storeGlobals puts changed globals back before a call that uses globals.
func (b *body) storeGlobals(s *state) {
	for _, slot := range sortedSlots(s.globals) {
		if s.globals[slot].typed() {
			b.storeGlobal(slot, s.globals[slot])
		}
		s.globals[slot] = inMemory
	}
}

func (b *body) tailCall(ip int, s *state, fail string, giveUp func() bool) bool {
	fn := int(b.chunk.Instructions[ip].Operands[0])
	callee := b.program.direct[fn]
	args, ok := b.arguments(fn, b.take(s, int(b.chunk.Instructions[ip].Operands[1])), fail)
	if !ok {
		return giveUp()
	}
	b.calls = true
	b.line("if d <= 0 { goto %s }", fail)
	b.storeGlobals(s)
	b.line("if t%c, ok = %s(vm, d-1%s); !ok { goto %s }%s", callee.result, b.program.directName(fn), args, b.exit(ip, s, unwindTo), b.source(ip, bytecode.CompiledLineTail))
	b.line("return t%c, true", callee.result)
	return false
}

// call runs the function that an instruction calls as a Go function.
func (b *body) call(ip int, s, before *state, giveUp func() bool) bool {
	instruction := &b.chunk.Instructions[ip]
	o := instruction.Operands
	callees := b.program.callees(instruction)
	construct := instruction.Op == bytecode.OpConstructClass
	if b.program.invokes(instruction) {
		b.invoke("CompiledInvoke", ip, s, before)
		return true
	}
	if b.program.foreign(instruction) && callees == nil {
		if _, plain := b.program.plainMethod(instruction); !plain || instruction.Op == bytecode.OpCallImported {
			b.invoke(foreignCall[instruction.Op], ip, s, before)
			return true
		}
	}
	if callees == nil && !b.plainNew(instruction) {
		b.alone(ip, s)
		return true
	}
	operands := b.take(s, stackNeed(instruction))
	receiver := ""
	if construct {
		operands = append([]operand{{kind: boxed, expr: "vn", local: -1}}, operands...)
	}
	if instruction.Op != bytecode.OpCall && instruction.Op != bytecode.OpCallResolvedStatic {
		if operands[0].kind != boxed {
			return giveUp()
		}
		receiver = operands[0].expr
	}
	for _, fn := range callees {
		if callee := b.program.direct[fn]; callee.readsGlobals || callee.writesGlobals {
			b.storeGlobals(s)
			break
		}
	}
	b.calls = b.calls || len(callees) > 0
	never := false
	// one makes the call, or goes to fail when its arguments do not suit.
	one := func(fn int, fail string) {
		args, ok := b.arguments(fn, operands, fail)
		if !ok {
			b.line("goto %s", fail)
			never = len(callees) == 1
			return
		}
		failed := b.exit(ip, s, unwind)
		b.called(ip, fmt.Sprintf("t%c, ok = %s(vm, d-1%s)", b.program.direct[fn].result, b.program.directName(fn), args))
		b.line("goto %s }", failed)
	}
	emit := func(fail string) (kind, string) {
		if len(callees) > 0 {
			b.line("if d <= 0 { goto %s }", fail)
		}
		switch instruction.Op {
		case bytecode.OpConstructClass:
			constructor := -1
			if len(callees) > 0 {
				constructor = callees[0]
			}
			b.line("if vn, ok = vm.CompiledNew(%d, %d); !ok { goto %s }", o[0], constructor, fail)
			if len(callees) > 0 {
				one(constructor, fail)
			}
			b.line("vm.CompiledBuilt(%d, vn)", o[0])
			return boxed, "vn"
		case bytecode.OpCallParentConstructor:
			parent := b.chunk.Classes[o[0]].ParentIndex
			b.line("if !vm.CompiledParent(%s, %d, %d, %v) { goto %s }", receiver, parent, callees[0], o[1] == 0, fail)
			one(callees[0], fail)
			b.line("vm.CompiledParentBuilt(%d, %s)", parent, receiver)
			return null, ""
		case bytecode.OpCallResolvedStatic:
			b.line("if !vm.CompiledDeclared(%d) { goto %s }", o[0], fail)
		case bytecode.OpCallResolvedMethod:
			b.line("if !bytecode.CompiledReceiver(%s) { goto %s }", receiver, fail)
		case bytecode.OpMethodCall, bytecode.OpCallGuardedMethod:
			name := b.chunk.Constants[o[0]].(runtime.String).Value
			target := fmt.Sprintf("vm.CompiledMethod(%s, %q, %d, %d, %d, %v)", receiver, name, o[0], o[1], ip, b.start(ip) != ip)
			if grows, plain := b.program.plainMethod(instruction); plain {
				return boxed, b.oneOf(target, callees, one, fail, func() { b.primitive(ip, s, grows, boxes(operands), fail) })
			}
			if b.program.foreign(instruction) {
				return boxed, b.oneOf(target, callees, one, fail, func() {
					b.ranOr(ip, s, b.foreignMethod(ip, boxes(operands)), fail)
				})
			}
			if len(callees) > 1 {
				return boxed, b.oneOf(target, callees, one, fail, nil)
			}
			b.line("if %s != %d { goto %s }", target, callees[0], fail)
		}
		one(callees[0], fail)
		result := b.program.direct[callees[0]].result
		return result, "t" + string(result)
	}
	if noValue(instruction) && !b.direct {
		k, expr := emit(b.exit(b.start(ip), before, leave))
		b.push(s, k, expr)
	} else {
		b.quickly(ip, s, before, len(before.stack)-len(s.stack), emit)
	}
	if never && b.returns[b.index[ip]] {
		b.mismatch = true
	}
	return true
}

var foreignCall = map[bytecode.Op]string{bytecode.OpCallImported: "CompiledImported", bytecode.OpMethodCall: "CompiledForeign"}

// foreign reports a call that may reach a function or a method of another module in the program.
func (p *program) foreign(i *bytecode.Instruction) bool {
	switch i.Op {
	case bytecode.OpCallImported:
		return p.others.functions.elsewhere(p.text(i.Operands[0]), p.number)
	case bytecode.OpMethodCall:
		return p.others.methods.elsewhere(strings.ToLower(p.text(i.Operands[0])), p.number)
	}
	return false
}

func (b *body) foreignMethod(ip int, values string) string {
	return fmt.Sprintf("tv, ok = vm.CompiledForeign(%d, %d, d, %v, %s...)", b.program.site(ip), ip, b.start(ip) != ip, values)
}

// invoke calls a function value, or what the VM finds in another module, through one of the VM's helpers.
func (b *body) invoke(helper string, ip int, s, before *state) {
	operands := b.take(s, stackNeed(&b.chunk.Instructions[ip]))
	b.storeGlobals(s)
	b.calls = true
	b.quick(ip, s, before, len(operands), func(fail string) {
		var args strings.Builder
		for _, o := range operands {
			args.WriteString(", " + o.kind.box(o.expr))
		}
		switch helper {
		case "CompiledForeign":
			b.ranOr(ip, s, b.foreignMethod(ip, boxes(operands)), fail)
			return
		}
		b.ranOr(ip, s, fmt.Sprintf("tv, ok = vm.%s(%d, %d, d, %v%s)", helper, b.program.site(ip), ip, b.start(ip) != ip, args.String()), fail)
	})
}

// oneOf calls whichever of several methods the receiver's class has.
func (b *body) oneOf(target string, callees []int, one func(fn int, fail string), fail string, otherwise func()) string {
	b.line("switch %s {", target)
	for _, fn := range callees {
		b.line("case %d:", fn)
		one(fn, fail)
		if result := b.program.direct[fn].result; result != boxed {
			b.line("tv = %s", result.box("t"+string(result)))
		}
	}
	b.line("default:")
	if otherwise != nil {
		otherwise()
	} else {
		b.line("goto %s", fail)
	}
	b.line("}")
	return "tv"
}

// called writes a call that may run any function, up to the code for when it returns false.
func (b *body) called(ip int, call string) {
	if b.direct || b.unit.locals == 0 {
		b.line("if %s; !ok {%s", call, b.source(ip, 0))
		return
	}
	b.line("%s%s", call, b.source(ip, 0))
	// The VM's stack of locals moves when a deeper call makes it grow.
	b.line("L = (*[%d]runtime.VMValue)(vm.CompiledFrame())", b.unit.locals)
	b.line("_ = L")
	b.line("if !ok {")
}

// ranOr writes a helper's call of a function that it may find unsuitable, when it goes to fail, or that may end in an error.
func (b *body) ranOr(ip int, s *state, call, fail string) {
	b.called(ip, call)
	b.line("if vm.CompiledFailed() { goto %s }", b.exit(ip, s, unwind))
	b.line("goto %s", fail)
	b.line("}")
}

// site numbers the place of a call whose target the VM remembers.
func (p *program) site(ip int) int {
	if p.sites == nil {
		p.sites = map[int]int{}
	}
	number, known := p.sites[ip]
	if !known {
		number = len(p.sites)
		p.sites[ip] = number
	}
	return number
}
