package gocompile

import (
	"slices"
	"strings"

	"geblang/internal/bytecode"
)

// Function tells what became of one function of a program.
type Function struct {
	Name     string
	Line     int
	Compiled bool   // at least its loops or its calls have a Go form
	Left     []Left // what the VM runs in it
	Reason   string // why nothing was compiled, when Left does not say
}

// Left is a part of a function that the VM runs.
type Left struct {
	Line int
	What string
}

// coverage describes u; entered reports that b, its form with VM frames, has code.
func (p *program) coverage(u *unit, b *body, entered bool) Function {
	f := Function{Name: u.name, Line: int(p.chunk.Instructions[u.starts[0]].Line), Compiled: entered}
	if p.direct[u.fn] != nil {
		f.Compiled = true
		return f
	}
	for _, ip := range u.reach {
		instruction := &p.chunk.Instructions[ip]
		if b.only != nil && !b.only(ip) {
			continue
		}
		if b.handles(ip) && !b.onVM(ip) {
			continue
		}
		if what := p.describe(instruction); what != "" {
			left := Left{Line: int(instruction.Line), What: what}
			if !slices.Contains(f.Left, left) {
				f.Left = append(f.Left, left)
			}
		}
	}
	if !entered && len(f.Left) == 0 {
		f.Reason = "no loop or calculation worth compiling"
	}
	return f
}

var instructionText = map[bytecode.Op]string{
	bytecode.OpPushExceptionHandler: "try", bytecode.OpAwait: "await", bytecode.OpYield: "yield", bytecode.OpDeferCall: "defer",
	bytecode.OpTypeAssert: "check of a value's type", bytecode.OpCast: "cast", bytecode.OpSetTypeBindings: "type arguments", bytecode.OpLoadTypeParam: "type parameter",
	bytecode.OpBuildDict: "dict literal", bytecode.OpBuildSet: "set literal", bytecode.OpSlice: "slice", bytecode.OpFormatSpec: "format in a string",
	bytecode.OpDictSpread: "spread", bytecode.OpSetSpread: "spread", bytecode.OpMatchListShape: "match on a list", bytecode.OpMatchTypeKind: "match on a type",
	bytecode.OpGetStaticValue: "static field", bytecode.OpSetStaticValue: "static field", bytecode.OpCallParentConstructor: "call of the parent's constructor",
	bytecode.OpCallImportedStatic: "call of an imported class's static method", bytecode.OpUnpackList: "destructuring",
}

// describe names what the instruction does in the source, or nothing for a step that takes the VM no longer or is part of another.
func (p *program) describe(i *bytecode.Instruction) string {
	switch i.Op {
	case bytecode.OpNativeCall, bytecode.OpNativeCallNamed:
		if name := p.text(i.Operands[0]); strings.HasPrefix(name, "async.") {
			return "call of " + name
		}
		return ""
	case bytecode.OpCall, bytecode.OpCallResolvedMethod, bytecode.OpCallResolvedStatic:
		fn := i.Operands[0]
		if i.Op == bytecode.OpCallResolvedStatic {
			fn = i.Operands[3]
		}
		if fn >= 0 && int(fn) < len(p.chunk.Functions) {
			return "call of " + p.chunk.Functions[fn].Name
		}
		return "call"
	case bytecode.OpCallGuardedMethod, bytecode.OpMethodCall, bytecode.OpMethodCallNamed, bytecode.OpCallImported:
		if name := p.text(i.Operands[0]); name != "" && !strings.HasPrefix(name, "__") {
			return "call of " + name
		}
		return "call of a function value"
	case bytecode.OpConstructClass:
		return "creation of a " + p.chunk.Classes[i.Operands[0]].Name
	}
	return instructionText[i.Op]
}
