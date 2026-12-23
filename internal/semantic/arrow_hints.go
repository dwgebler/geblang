package semantic

import (
	"strings"

	"geblang/internal/ast"
)

// recordArrowHints notes the parameter types an untyped arrow argument takes from a signature-typed parameter of a callee declared in this module.
func (a *Analyzer) recordArrowHints(call *ast.CallExpression) {
	if a.arrowHints == nil || !hasUntypedArrowArg(call) {
		return
	}
	candidates, classTypeParams, receiverArgs := a.hintCandidates(call.Callee)
	if len(candidates) == 0 {
		return
	}
	typeArgs := call.TypeArguments
	if receiverArgs != nil {
		typeArgs = append(receiverArgs, call.TypeArguments...)
	}
	args := make([]typeInfo, len(call.Arguments))
	for i, arg := range call.Arguments {
		if arg.Spread {
			return
		}
		args[i] = a.expressionTypeName(arg.Value)
	}
	for i, arg := range call.Arguments {
		fn, ok := arg.Value.(*ast.FunctionLiteral)
		if !ok || !fn.Arrow || !hasInferredParam(fn) {
			continue
		}
		if sig, generic := a.agreedSignature(call, i, args, candidates, classTypeParams, typeArgs); sig != nil {
			a.arrowHints[fn] = arrowParamHints(fn, sig, generic)
		}
	}
}

func hasUntypedArrowArg(call *ast.CallExpression) bool {
	for _, arg := range call.Arguments {
		if fn, ok := arg.Value.(*ast.FunctionLiteral); ok && fn.Arrow && hasInferredParam(fn) {
			return true
		}
	}
	return false
}

func hasInferredParam(fn *ast.FunctionLiteral) bool {
	for _, p := range fn.Parameters {
		if p.Type != nil && p.Type.Inferred {
			return true
		}
	}
	return false
}

// hintCandidates returns the overloads a call may reach among declarations this module can see, with the receiver's type arguments for a generic class instance.
func (a *Analyzer) hintCandidates(callee ast.Expression) ([]methodInfo, []string, []*ast.TypeRef) {
	switch c := callee.(type) {
	case *ast.Identifier:
		if c.Value == "parent" {
			if this, found := a.lookup("this"); found {
				if cls, ok := a.classes[a.classes[this.name].parent]; ok {
					return cls.overloads(strings.ToLower(cls.name), true), cls.typeParams, nil
				}
			}
			return nil, nil, nil
		}
		if cls, ok := a.unshadowedClass(c.Value); ok {
			return cls.overloads(strings.ToLower(cls.name), true), cls.typeParams, nil
		}
		if bound, found := a.lookup(c.Value); found {
			if bound.signature != nil {
				return []methodInfo{a.signatureMethod(bound.signature)}, nil, nil
			}
			if bound.functionDeclaration == nil {
				return nil, nil, nil
			}
			if a.shadowsModuleFunction(c.Value) {
				return []methodInfo{a.methodInfoFromFunction(bound.functionDeclaration)}, nil, nil
			}
		}
		return a.functions[strings.ToLower(c.Value)], nil, nil
	case *ast.SelectorExpression:
		if c.Name == nil || c.Optional {
			return nil, nil, nil
		}
		if ident, ok := c.Object.(*ast.Identifier); ok {
			if cls, ok := a.unshadowedClass(ident.Value); ok {
				return a.staticOverloads(cls, strings.ToLower(c.Name.Value)), nil, nil
			}
		}
		recv := a.receiverTypeName(c.Object)
		if !recv.known || recv.nullable {
			return nil, nil, nil
		}
		var receiverArgs []*ast.TypeRef
		for _, arg := range recv.args {
			ref := a.methodTypeRef(arg)
			if ref == nil {
				return nil, nil, nil
			}
			receiverArgs = append(receiverArgs, ref)
		}
		if cls, ok := a.classes[recv.name]; ok && len(receiverArgs) == len(cls.typeParams) {
			return a.classMethods(recv.name, c.Name.Value), cls.typeParams, receiverArgs
		}
		if iface, ok := a.interfaces[recv.name]; ok && len(receiverArgs) == len(iface.typeParams) {
			return iface.methods[strings.ToLower(c.Name.Value)], iface.typeParams, receiverArgs
		}
	}
	return nil, nil, nil
}

func (a *Analyzer) signatureMethod(sig *ast.TypeRef) methodInfo {
	info := methodInfo{minArgs: len(sig.Params), paramNames: sig.ParamNames}
	for _, p := range sig.Params {
		info.parameters = append(info.parameters, a.typeInfoFromRef(p))
	}
	return info
}

// agreedSignature is the signature every arity-matching candidate declares at the argument, with other arguments' bindings applied; nil when they differ or none declares one.
func (a *Analyzer) agreedSignature(call *ast.CallExpression, index int, args []typeInfo, candidates []methodInfo, classTypeParams []string, typeArgs []*ast.TypeRef) (*ast.TypeRef, map[string]bool) {
	var agreed *ast.TypeRef
	var generic map[string]bool
	for _, candidate := range candidates {
		position, ok := argumentPosition(call, index, candidate)
		if !ok {
			continue
		}
		params := a.bindCallTypeParams(candidate, classTypeParams, typeArgs, args)
		sig := params[position].signature
		if sig == nil {
			continue
		}
		if agreed != nil && !strings.EqualFold(agreed.String(), sig.String()) {
			return nil, nil
		}
		agreed = sig
		generic = map[string]bool{}
		for _, name := range classTypeParams {
			generic[name] = true
		}
		for _, tp := range candidate.typeParams {
			generic[tp.name] = true
		}
	}
	return agreed, generic
}

// argumentPosition maps a call argument to the candidate parameter it binds, or false when the call cannot reach the candidate.
func argumentPosition(call *ast.CallExpression, index int, candidate methodInfo) (int, bool) {
	positional := 0
	for _, arg := range call.Arguments {
		if arg.Name == nil {
			positional++
		}
	}
	if positional > len(candidate.parameters) && !candidate.variadic {
		return 0, false
	}
	if positional < candidate.minArgs && len(call.Arguments) == positional {
		return 0, false
	}
	arg := call.Arguments[index]
	if arg.Name != nil {
		for i, name := range candidate.paramNames {
			if name == arg.Name.Value {
				return i, true
			}
		}
		return 0, false
	}
	if index >= len(candidate.parameters) {
		return 0, false
	}
	return index, true
}

func arrowParamHints(fn *ast.FunctionLiteral, sig *ast.TypeRef, generic map[string]bool) []*ast.TypeRef {
	hints := make([]*ast.TypeRef, len(fn.Parameters))
	for j := range fn.Parameters {
		if j < len(sig.Params) && !refMentionsTypeParam(sig.Params[j], generic) && !sig.Params[j].Inferred {
			hints[j] = sig.Params[j]
		}
	}
	return hints
}

// staticOverloads finds a static method on the class or its nearest local ancestor that declares it.
func (a *Analyzer) staticOverloads(cls classInfo, key string) []methodInfo {
	for depth := 0; depth < 64; depth++ {
		if found := cls.statics[key]; len(found) > 0 {
			return found
		}
		parent, ok := a.classes[cls.parent]
		if !ok {
			return nil
		}
		cls = parent
	}
	return nil
}

// elementArgs maps a collection method that stores its arguments to the argument index holding the element; -1 means every argument.
var elementArgs = map[string]map[string]int{
	"list": {"push": -1, "append": -1, "prepend": -1, "unshift": -1, "fill": 0, "insert": 1, "set": 1},
	"dict": {"set": 1, "insert": 1},
	"set":  {"add": -1},
}

// recordSlotHints notes the parameter types untyped arrows in value take from the signature type of the slot they are stored in.
func (a *Analyzer) recordSlotHints(target typeInfo, value ast.Expression) {
	if a.arrowHints == nil || value == nil {
		return
	}
	switch v := value.(type) {
	case *ast.FunctionLiteral:
		if target.signature != nil && v.Arrow && hasInferredParam(v) && a.arrowHints[v] == nil && a.refsResolvable(target.signature.Params) {
			a.arrowHints[v] = arrowParamHints(v, target.signature, nil)
		}
	case *ast.TernaryExpression:
		a.recordSlotHints(target, v.ThenExpr)
		a.recordSlotHints(target, v.ElseExpr)
	case *ast.ListLiteral:
		if elem, ok := collectionElement(target, "list"); ok {
			for _, el := range v.Elements {
				a.recordSlotHints(elem, el)
			}
		}
	case *ast.SetLiteral:
		if elem, ok := collectionElement(target, "set"); ok {
			for _, el := range v.Elements {
				a.recordSlotHints(elem, el)
			}
		}
	case *ast.DictLiteral:
		if elem, ok := collectionElement(target, "dict"); ok {
			for _, entry := range v.Entries {
				if !entry.Spread {
					a.recordSlotHints(elem, entry.Value)
				}
			}
		}
	}
}

// recordElementHints treats the stored argument of a collection method as a slot of the receiver's element type.
func (a *Analyzer) recordElementHints(call *ast.CallExpression) {
	if a.arrowHints == nil || !hasUntypedArrowArg(call) {
		return
	}
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Name == nil || selector.Optional {
		return
	}
	recv := a.expressionTypeName(selector.Object)
	if recv.nullable {
		return
	}
	kind := strings.ToLower(recv.name)
	index, ok := elementArgs[kind][selector.Name.Value]
	if !ok {
		return
	}
	elem, ok := collectionElement(recv, kind)
	if !ok {
		return
	}
	for i, arg := range call.Arguments {
		if arg.Name == nil && !arg.Spread && (index < 0 || index == i) {
			a.recordSlotHints(elem, arg.Value)
		}
	}
}

func collectionElement(info typeInfo, kind string) (typeInfo, bool) {
	if !info.known || !strings.EqualFold(info.name, kind) {
		return typeInfo{}, false
	}
	switch {
	case kind == "dict" && len(info.args) == 2:
		return info.args[1], true
	case kind != "dict" && len(info.args) == 1:
		return info.args[0], true
	}
	return typeInfo{}, false
}

// refsResolvable reports whether every type the refs name can be written at this point, so a hint never names a type parameter out of scope.
func (a *Analyzer) refsResolvable(refs []*ast.TypeRef) bool {
	for _, ref := range refs {
		if ref == nil {
			continue
		}
		if ref.Name != "" && !strings.Contains(ref.Name, ".") && !a.isKnownTypeName(ref.Name) {
			return false
		}
		if !a.refsResolvable(ref.NestedTypes()) || !a.refsResolvable([]*ast.TypeRef{ref.Left, ref.Right}) {
			return false
		}
	}
	return true
}

func (a *Analyzer) recordAssignmentHints(expr *ast.AssignmentExpression) {
	if a.arrowHints == nil {
		return
	}
	switch left := expr.Left.(type) {
	case *ast.Identifier:
		if bound, found := a.lookup(left.Value); found && !bound.untypedLet {
			a.recordSlotHints(bound, expr.Value)
		}
	case *ast.SelectorExpression:
		a.recordSlotHints(a.expressionTypeName(left), expr.Value)
	case *ast.IndexExpression:
		if container, ok := a.taggedCollectionType(left.Left); ok {
			if elem, ok := collectionElementType(container); ok {
				a.recordSlotHints(elem, expr.Value)
			}
		}
	}
}
