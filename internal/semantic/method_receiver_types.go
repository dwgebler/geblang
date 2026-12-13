package semantic

import "geblang/internal/ast"

func (a *Analyzer) methodReceiverArgs(receiver typeInfo) []*ast.TypeRef {
	refs := make([]*ast.TypeRef, len(receiver.args))
	for i, arg := range receiver.args {
		refs[i] = a.methodTypeRef(arg)
	}
	return refs
}

func (a *Analyzer) methodTypeRef(info typeInfo) *ast.TypeRef {
	if len(info.union) > 0 {
		var ref *ast.TypeRef
		for _, member := range info.union {
			next := a.methodTypeRef(member)
			if next == nil {
				return nil
			}
			if ref == nil {
				ref = next
			} else {
				ref = &ast.TypeRef{Operator: "|", Left: ref, Right: next}
			}
		}
		return ref
	}
	if !info.known || a.typeParamScope[info.name] > 0 {
		return nil
	}
	if info.signature != nil {
		return info.signature.NullableFormIf(info.nullable)
	}
	ref := &ast.TypeRef{Name: info.name, Nullable: info.nullable}
	for _, arg := range info.args {
		next := a.methodTypeRef(arg)
		if next == nil {
			return nil
		}
		ref.Arguments = append(ref.Arguments, next)
	}
	return ref
}
