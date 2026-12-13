package semantic

import (
	"slices"

	"geblang/internal/ast"
)

// localMethodSignatures resolves method overloads, bound to the receiver's type arguments, for classes declared in program; ok is false whenever a class on the chain lies outside it.
func localMethodSignatures(program *ast.Program) func(string, string, []*ast.TypeRef) ([]MethodSignature, bool) {
	classes := ExtractModel(program).Classes
	return func(className, methodLower string, typeArguments []*ast.TypeRef) ([]MethodSignature, bool) {
		var sigs []MethodSignature
		seen := map[string]bool{}
		for name, args := className, typeArguments; name != ""; {
			c, ok := classes[name]
			if !ok || seen[name] || c.HasCall || c.Decorated {
				return nil, false
			}
			seen[name] = true
			// Interface defaults are not resolved here, so an inherited default leaves the call untyped.
			if !c.Methods[methodLower] && len(c.Implements) > 0 {
				return nil, false
			}
			bindings := map[string]*ast.TypeRef{}
			for i, param := range c.TypeParams {
				if i < len(args) {
					bindings[param] = args[i]
				}
			}
			for _, sig := range c.MethodSigs[methodLower] {
				bound := sig
				bound.Params = make([]*ast.TypeRef, len(sig.Params))
				for i, ref := range sig.Params {
					bound.Params[i] = boundLocalRef(ref, c.TypeParams, sig.TypeParams, bindings)
				}
				bound.Return = boundLocalRef(sig.Return, c.TypeParams, sig.TypeParams, bindings)
				sigs = append(sigs, bound)
			}
			parentArgs := make([]*ast.TypeRef, len(c.ParentArguments))
			for i, ref := range c.ParentArguments {
				parentArgs[i] = boundLocalRef(ref, c.TypeParams, nil, bindings)
			}
			name, args = c.Parent, parentArgs
		}
		return sigs, len(sigs) > 0
	}
}

// localBoundFieldType resolves a field's declared type, own or inherited, bound to the receiver's type arguments, for classes declared in program.
func localBoundFieldType(program *ast.Program) func(string, string, []*ast.TypeRef) (*ast.TypeRef, bool) {
	classes := ExtractModel(program).Classes
	return func(className, fieldLower string, typeArguments []*ast.TypeRef) (*ast.TypeRef, bool) {
		seen := map[string]bool{}
		for name, args := className, typeArguments; name != ""; {
			c, ok := classes[name]
			if !ok || seen[name] {
				return nil, false
			}
			seen[name] = true
			bindings := map[string]*ast.TypeRef{}
			for i, param := range c.TypeParams {
				if i < len(args) {
					bindings[param] = args[i]
				}
			}
			if c.Fields[fieldLower] {
				ref := boundLocalRef(c.FieldTypes[fieldLower], c.TypeParams, nil, bindings)
				return ref, ref != nil
			}
			parentArgs := make([]*ast.TypeRef, len(c.ParentArguments))
			for i, ref := range c.ParentArguments {
				parentArgs[i] = boundLocalRef(ref, c.TypeParams, nil, bindings)
			}
			name, args = c.Parent, parentArgs
		}
		return nil, false
	}
}

// boundLocalRef substitutes the class's type arguments into ref; nil when a class parameter it names is unbound.
func boundLocalRef(ref *ast.TypeRef, classParams, methodParams []string, bindings map[string]*ast.TypeRef) *ast.TypeRef {
	if ref == nil || slices.Contains(methodParams, ref.Name) {
		return ref
	}
	if slices.Contains(classParams, ref.Name) {
		bound := bindings[ref.Name]
		switch {
		case bound == nil:
			return nil
		case ref.ListAlias:
			return &ast.TypeRef{Token: ref.Token, Name: "list", Arguments: []*ast.TypeRef{bound}, Nullable: ref.Nullable}
		case ref.Nullable:
			return bound.NullableForm()
		}
		out := *bound
		return &out
	}
	out := *ref
	out.Arguments = nil
	for _, arg := range ref.Arguments {
		bound := boundLocalRef(arg, classParams, methodParams, bindings)
		if bound == nil {
			return nil
		}
		out.Arguments = append(out.Arguments, bound)
	}
	out.Params = nil
	for _, param := range ref.Params {
		bound := boundLocalRef(param, classParams, methodParams, bindings)
		if bound == nil {
			return nil
		}
		out.Params = append(out.Params, bound)
	}
	for _, side := range []**ast.TypeRef{&out.Left, &out.Right, &out.Return} {
		if *side != nil {
			if *side = boundLocalRef(*side, classParams, methodParams, bindings); *side == nil {
				return nil
			}
		}
	}
	return &out
}
