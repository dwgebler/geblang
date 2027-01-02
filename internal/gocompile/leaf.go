package gocompile

import (
	"fmt"
	"strings"

	"geblang/internal/bytecode"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// pureModules hold functions that do nothing but return a value or an error.
var pureModules = words("math encoding vecmath json re unicode bytes string datetime time uuid html url semver stats complex csv")

// plainMethods are the methods of built-in values that take no callback, by whether they change the receiver.
var plainMethods = map[bool]map[string]bool{
	false: words(`byteLength chars codePointAt codePoints contains endsWith get indexOf isEmpty lastIndexOf length lower upper padEnd padStart repeat
		replace slice split startsWith substring toBool toDecimal toFloat toInt toIntOrNull toDecimalOrNull toFloatOrNull trim trimEnd trimStart capitalize title
		isBlank lines removePrefix removeSuffix equalsIgnoreCase isInt isDecimal isNumeric isDigits isAlpha isAlphanumeric isLower isUpper
		first last reversed copy concat toList hasKey keys values items entries union toHex toBase64`),
	true: words("push append pop shift unshift set add delete insert clear removeAt takeFirst takeLast"),
}

func words(text string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(text) {
		set[word] = true
	}
	return set
}

func (p *program) text(index int64) string {
	if index < 0 || int(index) >= len(p.chunk.Constants) {
		return ""
	}
	s, _ := p.chunk.Constants[index].(runtime.String)
	return s.Value
}

// plainMethod reports a method call that suits a built-in receiver, and whether it changes it.
func (p *program) plainMethod(i *bytecode.Instruction) (grows, ok bool) {
	if i.Op != bytecode.OpMethodCall {
		return false, false
	}
	name := p.text(i.Operands[0])
	return plainMethods[true][name], plainMethods[true][name] || plainMethods[false][name]
}

// leaf reports whether the instruction has a helper that runs no Geblang code, and how many operands it takes.
func (p *program) leaf(i *bytecode.Instruction) (need int, ok bool) {
	o := i.Operands
	switch i.Op {
	case bytecode.OpInstanceOf:
		return 2, true
	case bytecode.OpInstanceOfLocal, bytecode.OpTypeOf:
		return 1, true
	case bytecode.OpBuildDict:
		return 2 * int(o[0]), o[0] >= 0
	case bytecode.OpCheckInvokable:
		return 1, true
	case bytecode.OpCheckClassDeclared:
		return 0, true
	case bytecode.OpGetStaticValue:
		_, _, ok := p.chunk.StaticMember(o[0], p.text(o[1]))
		return 0, ok
	case bytecode.OpSetStaticValue:
		_, _, ok := p.chunk.StaticMember(o[0], p.text(o[1]))
		return 1, ok
	case bytecode.OpNativeCall:
		module, function, _ := strings.Cut(p.text(o[0]), ".")
		return int(o[1]), pureModules[module] && native.IsPureBuiltin(module, function)
	case bytecode.OpMakeClosure:
		return 0, !p.chunk.Functions[o[0]].SourceOrderDecorated
	case bytecode.OpMethodCall:
		_, plain := p.plainMethod(i)
		return int(o[1]) + 1, plain && p.callees(i) == nil
	}
	return 0, false
}

func (b *body) leafStep(ip int, s, before *state) {
	instruction := &b.chunk.Instructions[ip]
	o := instruction.Operands
	need, _ := b.program.leaf(instruction)
	operands := b.take(s, need)
	boxOf := func(i int) string { return operands[i].kind.box(operands[i].expr) }
	check := func(fail, format string, args ...any) {
		b.line("if tv, ok = "+format+"; !ok { goto %s }", append(args, fail)...)
	}
	value := func(emit func(fail string)) { b.quick(ip, s, before, need, emit) }
	switch instruction.Op {
	case bytecode.OpInstanceOf:
		value(func(fail string) { check(fail, "vm.CompiledInstanceOf(%d, %s, %s)", ip, boxOf(0), boxOf(1)) })
	case bytecode.OpInstanceOfLocal:
		value(func(fail string) { check(fail, "vm.CompiledInstanceOf(%d, %s, runtime.VMValueNull)", ip, boxOf(0)) })
	case bytecode.OpTypeOf:
		value(func(fail string) { check(fail, "bytecode.CompiledTypeOf(%s, %t)", boxOf(0), len(o) > 0) })
	case bytecode.OpBuildDict:
		value(func(fail string) { check(fail, "bytecode.CompiledEntries(%s)", boxes(operands)) })
	case bytecode.OpCheckInvokable:
		b.quickly(ip, s, before, need, func(fail string) (kind, string) {
			if len(o) > 0 {
				b.line("if !vm.CompiledInvokableExport(%d, %d, %s) { goto %s }", b.program.site(ip), ip, boxOf(0), fail)
			} else {
				b.line("if !vm.CompiledInvokable(%s) { goto %s }", boxOf(0), fail)
			}
			return operands[0].kind, operands[0].expr
		})
	case bytecode.OpCheckClassDeclared:
		b.quickStatement(ip, s, before, 0, func(fail string) {
			b.line("if !vm.CompiledDeclared(%d) { goto %s }", o[0], fail)
		})
	case bytecode.OpGetStaticValue:
		index, _, _ := b.chunk.StaticMember(o[0], b.program.text(o[1]))
		value(func(fail string) { check(fail, "vm.CompiledStatic(%d, %d)", o[0], index) })
	case bytecode.OpSetStaticValue:
		index, declared, _ := b.chunk.StaticMember(o[0], b.program.text(o[1]))
		if k, known := kindOfType(declared); known && (k == boxed || k == operands[0].kind) {
			declared = ""
		}
		b.quickly(ip, s, before, 1, func(fail string) (kind, string) {
			b.line("if !vm.CompiledSetStatic(%d, %d, %q, %s) { goto %s }", o[0], index, declared, boxOf(0), fail)
			if operands[0].kind == null {
				return boxed, "runtime.VMValueNull"
			}
			return operands[0].kind, operands[0].expr
		})
	case bytecode.OpNativeCall:
		value(func(fail string) { check(fail, "vm.CompiledNative(%d, %s)", o[0], boxes(operands)) })
	case bytecode.OpMakeClosure:
		value(func(fail string) {
			var cells strings.Builder
			for _, slot := range o[2:] {
				b.line("%s = bytecode.CompiledCell(%s)", b.local(int(slot)), b.local(int(slot)))
				fmt.Fprintf(&cells, ", %s", b.local(int(slot)))
			}
			check(fail, "vm.CompiledClosure(%d, %v%s)", o[0], !b.direct, cells.String())
		})
	case bytecode.OpMethodCall:
		grows, _ := b.program.plainMethod(instruction)
		if b.program.foreign(instruction) {
			b.calls = true
			b.storeGlobals(s)
		}
		value(func(fail string) { b.primitive(ip, s, grows, boxes(operands), fail) })
	}
}

// primitive calls a method of a built-in value, or of another module's object when one declares the name.
func (b *body) primitive(ip int, s *state, grows bool, values, fail string) {
	if instruction := &b.chunk.Instructions[ip]; b.program.foreign(instruction) {
		b.line("if tv, ok = vm.CompiledPrimitive(%d, %q, %v, %s); !ok {", ip, b.program.text(instruction.Operands[0]), grows, values)
		b.ranOr(ip, s, b.foreignMethod(ip, values), fail)
		b.line("}")
		return
	}
	b.line("if tv, ok = vm.CompiledPrimitive(%d, %q, %v, %s); !ok { goto %s }", ip, b.program.text(b.chunk.Instructions[ip].Operands[0]), grows, values, fail)
}
