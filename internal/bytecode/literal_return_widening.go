package bytecode

import (
	"slices"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

type moduleVMRunner interface {
	WithModuleVM(module string, run func(*VM))
}

// overloadCall is one static or parent call whose overloads may continue in an imported ancestor.
type overloadCall struct {
	name   string
	static bool
	args   []runtime.Value
	names  []string
	// fromSpread marks the names of a dict spread, which an overload may lack.
	fromSpread []bool
	literals   []bool
	site       returnSite
	expected   *ast.TypeRef
	typeArgs   []string
}

// widenLiteralsForReturn types integer literals by the overload to run when no overload that takes them as ints returns a fitting type.
func (vm *VM) widenLiteralsForReturn(classInfo *ClassInfo, name string, static bool, args []runtime.Value, names []string, fromSpread, literals []bool, site returnSite) {
	if !slices.Contains(literals, true) {
		return
	}
	expected := site.expected()
	if expected == nil {
		return
	}
	call := overloadCall{name: name, static: static, args: args, names: names, fromSpread: fromSpread, literals: literals, site: site, expected: expected}
	if len(vm.callIndices(classInfo, call)) == 0 {
		return
	}
	if widened, exact := vm.fittingLiterals(classInfo, call); !exact && widened != nil {
		copy(args, widened)
	}
}

// fittingLiterals looks for an overload of a fitting return type that takes the arguments as given, else types the literals for the most derived one that widens them.
func (vm *VM) fittingLiterals(classInfo *ClassInfo, call overloadCall) (widened []runtime.Value, exact bool) {
	var matches []int64
	for _, index := range vm.callIndices(classInfo, call) {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) || vm.returnFit(&vm.curMod.Chunk.Functions[index], call.site, call.expected) == runtime.ReturnMisfit {
			continue
		}
		if vm.callApplies(index, call, false) {
			return nil, true
		}
		if vm.callApplies(index, call, true) {
			matches = append(matches, index)
		}
	}
	vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) { widened, exact = home.fittingLiterals(parent, call) })
	if exact || len(matches) == 0 {
		return widened, exact
	}
	if matches = vm.preferDerivedOverloads(matches); len(matches) > 1 {
		return nil, false
	}
	widened = slices.Clone(call.args)
	if call.names != nil {
		vm.typeNamedLiterals(matches, call.paramOffset(), widened, call.names, call.literals, nil)
	} else {
		vm.typeLiteralArgs(&vm.curMod.Chunk.Functions[matches[0]], widened, call.paramOffset(), call.literals, nil)
	}
	return widened, false
}

func (vm *VM) callApplies(index int64, call overloadCall, widen bool) bool {
	if call.names != nil {
		return vm.localNamedApplies([]int64{index}, call.static, call.args, call.names, call.fromSpread, widen, call.typeArgs)
	}
	return vm.localOverloadApplies([]int64{index}, call.args, call.paramOffset(), widen, call.typeArgs)
}
