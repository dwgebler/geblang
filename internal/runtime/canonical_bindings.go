package runtime

import "geblang/internal/ast"

// CanonicalBindingRef copies a parsed type binding with each nominal leaf pinned to its own spelling, since bindings are stored module-canonical (a bare name is the entry module's).
func CanonicalBindingRef(ref *ast.TypeRef) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if out.Operator == "" && out.CanonicalName == "" && out.Name != "" && !IsBuiltinTypeName(out.Name) {
		out.CanonicalName = out.Name
	}
	out.Left = CanonicalBindingRef(ref.Left)
	out.Right = CanonicalBindingRef(ref.Right)
	if len(ref.Arguments) > 0 {
		out.Arguments = make([]*ast.TypeRef, len(ref.Arguments))
		for i, arg := range ref.Arguments {
			out.Arguments[i] = CanonicalBindingRef(arg)
		}
	}
	return out.WithSignatureMapped(CanonicalBindingRef)
}

// CanonicalBindingNames collects the nominal names the binding values spell canonically.
func CanonicalBindingNames(bindings map[string]string) map[string]bool {
	var out map[string]bool
	for _, bound := range bindings {
		for _, token := range typeNameToken.FindAllString(bound, -1) {
			if IsBuiltinTypeName(token) {
				continue
			}
			if out == nil {
				out = map[string]bool{}
			}
			out[token] = true
		}
	}
	return out
}
