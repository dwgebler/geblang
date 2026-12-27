package bytecode

import (
	"cmp"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// returnSite names the call whose expected type settles a tie between overloads; the expectation is read in vm's scope.
type returnSite struct {
	vm *VM
	// name is the call's method-name constant plus one, 0 meaning no expectation.
	name int64
}

func (vm *VM) returnSiteOf(instruction Instruction) returnSite {
	if len(instruction.Operands) == 0 {
		return vm.pendingReturn
	}
	if vm.curMod.Chunk.ExpectedReturns == nil {
		return returnSite{}
	}
	name := instruction.Operands[0]
	switch instruction.Op {
	case OpMethodCall, OpMethodCallNamed, OpMethodCallSpread:
	case OpCallStaticMethod, OpCallStaticMethodSpread, OpCallParentMethod, OpCallParentMethodNamed:
		name = instruction.Operands[1]
	default:
		return returnSite{}
	}
	return returnSite{vm: vm, name: name + 1}
}

// expectsReturn reports whether receiver's callee is chosen among declared overloads, so the call's expected type travels with it.
func (vm *VM) expectsReturn(instruction Instruction, receiver runtime.Value) bool {
	if !vm.curMod.expecting.has(instruction.Operands[0]) {
		return false
	}
	switch receiver := receiver.(type) {
	case runtime.OverloadedFunction:
		if receiver.DirectCall {
			return false
		}
	case runtime.BytecodeClass, runtime.EnumVariant:
	case *runtime.Instance:
		if receiver.Class == nil || receiver.Class.Module != vm.moduleName && native.IsNativeModule(receiver.Class.Module) {
			return false
		}
	case *runtime.Module:
		if native.IsNativeModule(receiver.Canonical) {
			return false
		}
	case runtime.Function:
		if receiver.NativeKey != "" || receiver.PrimitiveMethod != "" {
			return false
		}
	default:
		return false
	}
	return true
}

func (s returnSite) expected() *ast.TypeRef {
	if s.name == 0 {
		return nil
	}
	written, ok := s.vm.curMod.Chunk.ExpectedReturns[s.name-1]
	if !ok {
		return nil
	}
	return s.vm.castTypeRef(s.vm.expandTypeAliases(written))
}

// returnScopes resolves an expected type where the call is written and a declared one in the chunk of the overload.
type returnScopes struct{ site, home *VM }

func (s returnScopes) ExpectedIdentity(ref *ast.TypeRef) (string, string, bool) {
	return s.site.nominalIdentity(ref.Name)
}

func (s returnScopes) DeclaredIdentity(ref *ast.TypeRef) (string, string, bool) {
	return s.home.nominalIdentity(ref.Name)
}

func (s returnScopes) DeclaredNominal(ref *ast.TypeRef) runtime.Value {
	module, name, ok := s.DeclaredIdentity(ref)
	if !ok {
		return nil
	}
	return s.home.declaredNominal(module, name)
}

// canonicalReturns is returnScopes for an overload whose types are spelled for any module.
type canonicalReturns struct{ returnScopes }

func (s canonicalReturns) DeclaredIdentity(ref *ast.TypeRef) (string, string, bool) {
	id := canonicalNominalID(ref.Name)
	return id.module, id.name, id.ok
}

func (s canonicalReturns) DeclaredNominal(ref *ast.TypeRef) runtime.Value {
	module, name, ok := s.DeclaredIdentity(ref)
	if !ok {
		return nil
	}
	return s.home.declaredNominal(module, name)
}

func (vm *VM) declaredNominal(module, name string) runtime.Value {
	if class, ok := vm.runtimeClassByIdentity(module, name); ok {
		return class
	}
	chunk := &vm.curMod.Chunk
	if module != vm.moduleName {
		if vm.moduleLoader == nil {
			return nil
		}
		home, ok := vm.moduleLoader.ModuleChunk(module)
		if !ok {
			return nil
		}
		chunk = home
	}
	for _, constant := range chunk.Constants {
		if enum, ok := constant.(*runtime.EnumDef); ok && enum.Name == name {
			if module == vm.moduleName {
				vm.bindEnum(enum)
			}
			return enum
		}
	}
	for i := range chunk.Interfaces {
		if chunk.Interfaces[i].Name == name {
			return vm.interfaceWithMethods(module, &chunk.Interfaces[i], map[*InterfaceInfo]bool{})
		}
	}
	return nil
}

// interfaceWithMethods is buildRuntimeInterface with method names, which decide whether a value of it can be iterated or called.
func (vm *VM) interfaceWithMethods(module string, info *InterfaceInfo, seen map[*InterfaceInfo]bool) *runtime.Interface {
	iface := &runtime.Interface{Name: info.Name, Module: module}
	if seen[info] {
		return iface
	}
	seen[info] = true
	for _, method := range info.Methods {
		iface.Methods = append(iface.Methods, &ast.FunctionSignature{Name: &ast.Identifier{Value: method.Name}})
	}
	for _, parent := range info.Parents {
		owner, bare, qualified := splitQualifiedClassName(parent)
		if !qualified {
			owner, bare = module, parent
		}
		if up, ok := vm.declaredNominal(owner, bare).(*runtime.Interface); ok {
			iface.Parents = append(iface.Parents, up)
		}
	}
	return iface
}

func (vm *VM) returnFit(function *FunctionInfo, site returnSite, expected *ast.TypeRef) runtime.ReturnFit {
	if expected == nil {
		return runtime.ReturnExact
	}
	return runtime.FitCall(expected, vm.declaredReturn(function), function.matchTypeParams, function.Async && !function.IsGenerator, returnScopes{site: site.vm, home: vm})
}

func (vm *VM) returnRank(function *FunctionInfo, site returnSite, expected *ast.TypeRef) runtime.ReturnRank {
	return runtime.RankReturn(expected, vm.declaredReturn(function), function.matchTypeParams, function.Async && !function.IsGenerator, returnScopes{site: site.vm, home: vm})
}

func (vm *VM) declaredReturn(function *FunctionInfo) *ast.TypeRef {
	if written := cmp.Or(function.ReturnCheckType, function.ReturnType); written != "" {
		return vm.castTypeRef(vm.expandTypeAliases(written))
	}
	return nil
}

// preferredOverloads settles a tie by the most derived class, then by the return type closest to what the call expects; more than one left is ambiguous.
func (vm *VM) preferredOverloads(matches []int64, site returnSite) []int64 {
	matches = vm.preferDerivedOverloads(matches)
	if len(matches) < 2 {
		return matches
	}
	expected := site.expected()
	if expected == nil {
		return matches
	}
	pick := runtime.ClosestReturn(len(matches), func(i int) runtime.ReturnRank {
		return vm.returnRank(&vm.curMod.Chunk.Functions[matches[i]], site, expected)
	})
	if pick < 0 {
		return matches
	}
	return matches[pick : pick+1]
}
