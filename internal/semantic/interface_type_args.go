package semantic

import (
	"geblang/internal/ast"
)

// implementedArgsAssignable compares target's arguments with those actual's extends and implements clauses bind; resolved is false when they cannot be found.
func (a *Analyzer) implementedArgsAssignable(target, actual typeInfo) (assignable, resolved bool) {
	bound, ok := a.ancestorTypeArgs(actual, target.name)
	if !ok {
		return true, false
	}
	for i, want := range target.args {
		if i >= len(bound) || bound[i] == nil {
			continue
		}
		if !a.concreteTypeArg(want) || !a.concreteTypeArg(*bound[i]) {
			continue
		}
		if !sameTypeInfo(want, *bound[i]) {
			return false, true
		}
	}
	return true, true
}

func (a *Analyzer) concreteTypeArg(t typeInfo) bool {
	if !t.known || len(t.union) > 0 || t.name == "any" {
		return false
	}
	if ast.IsBuiltinTypeName(t.name) {
		return true
	}
	return a.isConcreteTypeName(t.name)
}

// ancestorTypeArgs resolves the arguments actual's class chain binds to the class or interface named ancestor; nil marks an unbound or unresolved one.
func (a *Analyzer) ancestorTypeArgs(actual typeInfo, ancestor string) ([]*typeInfo, bool) {
	class, ok := a.classes[actual.name]
	if !ok {
		if _, isIface := a.interfaces[actual.name]; isIface {
			return a.interfaceChainArgs(actual.name, ownBindings(a.interfaces[actual.name].typeParams, actual.args), ancestor, map[string]bool{})
		}
		if enum, isEnum := a.enums[actual.name]; isEnum {
			return a.enumInterfaceArgs(enum, ancestor)
		}
		return nil, false
	}
	bindings := ownBindings(class.typeParams, actual.args)
	for steps := 0; steps <= len(a.classes); steps++ {
		if class.name == ancestor {
			out := make([]*typeInfo, len(class.typeParams))
			for i, param := range class.typeParams {
				out[i] = bindings[param]
			}
			return out, true
		}
		for i, name := range class.implements {
			var args []*ast.TypeRef
			if i < len(class.implementsArgs) {
				args = class.implementsArgs[i]
			}
			info, known := a.interfaces[name]
			if !known {
				continue
			}
			clause := a.bindClause(info.typeParams, args, bindings)
			if out, found := a.interfaceChainArgs(name, clause, ancestor, map[string]bool{}); found {
				return out, true
			}
		}
		parent, ok := a.classes[class.parent]
		if class.parent == "" || !ok {
			return nil, false
		}
		bindings = a.bindClause(parent.typeParams, class.parentArgs, bindings)
		class = parent
	}
	return nil, false
}

func (a *Analyzer) interfaceChainArgs(name string, bindings map[string]*typeInfo, target string, seen map[string]bool) ([]*typeInfo, bool) {
	if seen[name] {
		return nil, false
	}
	seen[name] = true
	info, ok := a.interfaces[name]
	if !ok {
		return nil, false
	}
	if name == target {
		out := make([]*typeInfo, len(info.typeParams))
		for i, param := range info.typeParams {
			out[i] = bindings[param]
		}
		return out, true
	}
	for i, parent := range info.parents {
		parentInfo, known := a.interfaces[parent]
		if !known {
			continue
		}
		var args []*ast.TypeRef
		if i < len(info.parentArgs) {
			args = info.parentArgs[i]
		}
		if out, found := a.interfaceChainArgs(parent, a.bindClause(parentInfo.typeParams, args, bindings), target, seen); found {
			return out, true
		}
	}
	return nil, false
}

func ownBindings(params []string, args []typeInfo) map[string]*typeInfo {
	out := map[string]*typeInfo{}
	for i, param := range params {
		out[param] = nil
		if i < len(args) {
			arg := args[i]
			out[param] = &arg
		}
	}
	return out
}

// bindClause binds params to a clause's written args; an arg naming an owner type parameter takes that parameter's binding.
func (a *Analyzer) bindClause(params []string, args []*ast.TypeRef, owner map[string]*typeInfo) map[string]*typeInfo {
	out := map[string]*typeInfo{}
	for i, param := range params {
		out[param] = nil
		if i >= len(args) || args[i] == nil {
			continue
		}
		arg := args[i]
		if arg.Operator == "" && len(arg.Arguments) == 0 && !arg.ListAlias {
			if bound, isParam := owner[arg.Name]; isParam {
				out[param] = bound
				continue
			}
		}
		if mentionsAny(arg, owner) {
			continue
		}
		info := a.typeInfoFromRef(arg)
		out[param] = &info
	}
	return out
}

func mentionsAny(ref *ast.TypeRef, names map[string]*typeInfo) bool {
	if ref == nil {
		return false
	}
	if _, ok := names[ref.Name]; ok {
		return true
	}
	if mentionsAny(ref.Left, names) || mentionsAny(ref.Right, names) {
		return true
	}
	for _, arg := range ref.NestedTypes() {
		if mentionsAny(arg, names) {
			return true
		}
	}
	return false
}

func (a *Analyzer) enumInterfaceArgs(enum enumInfo, ancestor string) ([]*typeInfo, bool) {
	for i, name := range enum.implements {
		info, known := a.interfaces[name]
		if !known {
			continue
		}
		var args []*ast.TypeRef
		if i < len(enum.implementsArgs) {
			args = enum.implementsArgs[i]
		}
		if out, found := a.interfaceChainArgs(name, a.bindClause(info.typeParams, args, nil), ancestor, map[string]bool{}); found {
			return out, true
		}
	}
	return nil, false
}
