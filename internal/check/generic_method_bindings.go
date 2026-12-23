package check

import (
	"slices"
	"sort"
	"strings"

	"geblang/internal/ast"
)

func (g *classGraph) boundMethodRef(scope *moduleScope, ref *ast.TypeRef, classParams, methodParams []string, bindings map[string]*ast.TypeRef) *ast.TypeRef {
	return g.boundRef(scope, ref, classParams, methodParams, bindings, false)
}

// boundParamRef is boundMethodRef for a parameter type, spelled only with names the checked file itself resolves.
func (g *classGraph) boundParamRef(scope *moduleScope, ref *ast.TypeRef, classParams, methodParams []string, bindings map[string]*ast.TypeRef) *ast.TypeRef {
	return g.boundRef(scope, ref, classParams, methodParams, bindings, true)
}

func (g *classGraph) boundRef(scope *moduleScope, ref *ast.TypeRef, classParams, methodParams []string, bindings map[string]*ast.TypeRef, fileNamed bool) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	if slices.Contains(methodParams, ref.Name) {
		return ref
	}
	if slices.Contains(classParams, ref.Name) {
		bound := bindings[ref.Name]
		if bound == nil {
			return nil
		}
		if ref.ListAlias {
			return &ast.TypeRef{Token: ref.Token, Name: "list", Arguments: []*ast.TypeRef{bound}, Nullable: ref.Nullable}
		}
		if ref.Nullable {
			return bound.NullableForm()
		}
		out := *bound
		return &out
	}
	ref = scope.nativeSpelling(ref)
	if ref.Signature {
		failed := false
		mapped := ref.WithSignatureMapped(func(part *ast.TypeRef) *ast.TypeRef {
			bound := g.boundRef(scope, part, classParams, methodParams, bindings, fileNamed)
			if bound == nil {
				failed = true
				return part
			}
			return bound
		})
		if failed {
			return nil
		}
		return mapped
	}
	base := *ref
	base.Arguments, base.Left, base.Right = nil, nil, nil
	portable := g.portableMethodBase(scope, &base, fileNamed)
	if portable == nil {
		if scope.canonicalize != nil {
			expanded := scope.canonicalize(ref)
			if expanded != nil && expanded.String() != ref.String() {
				return g.boundRef(scope, expanded, classParams, methodParams, bindings, fileNamed)
			}
		}
		return nil
	}
	out := *portable
	for _, arg := range ref.Arguments {
		bound := g.boundRef(scope, arg, classParams, methodParams, bindings, fileNamed)
		if bound == nil {
			return nil
		}
		out.Arguments = append(out.Arguments, bound)
	}
	if ref.Left != nil {
		out.Left = g.boundRef(scope, ref.Left, classParams, methodParams, bindings, fileNamed)
		if out.Left == nil {
			return nil
		}
	}
	if ref.Right != nil {
		out.Right = g.boundRef(scope, ref.Right, classParams, methodParams, bindings, fileNamed)
		if out.Right == nil {
			return nil
		}
	}
	return &out
}

func (g *classGraph) portableMethodBase(scope *moduleScope, ref *ast.TypeRef, fileNamed bool) *ast.TypeRef {
	// The analyzer cannot follow a bare name the graph resolves only through its fallback index.
	if !fileNamed || scope == g.file || ref.Name == "" || namesSameTypeEverywhere(ref.Name) {
		if portable := g.portableReturn(scope, ref); portable != nil {
			return portable
		}
	}
	var target *moduleScope
	var name string
	if class, ok := g.lookupClass(scope, ref.Name); ok {
		target, name = class.scope, class.decl.Name
	} else if iface, found, _ := g.lookupInterface(scope, ref.Name); found {
		target, name = iface.scope, iface.decl.Name
	} else if !fileNamed {
		return nil
	} else if mod, bare, ok := g.canonicalDecl(ref.Name); ok {
		target, name = mod, bare
	} else {
		return nil
	}
	names := []string{}
	if target == g.file {
		names = append(names, name)
	}
	for local, imported := range g.file.from {
		if g.modules[imported[0]] == target && imported[1] == name {
			names = append(names, local)
		}
	}
	for alias, canonical := range g.file.imports {
		if !strings.Contains(alias, ".") && g.modules[canonical] == target {
			names = append(names, alias+"."+name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	out := *ref
	out.Name = names[0]
	return &out
}

// canonicalDecl resolves the module-qualified class or interface name an alias expansion spells.
func (g *classGraph) canonicalDecl(name string) (*moduleScope, string, bool) {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return nil, "", false
	}
	mod, bare := g.module(name[:dot]), name[dot+1:]
	if mod == nil {
		return nil, "", false
	}
	_, isClass := mod.model.Classes[bare]
	_, isIface := mod.model.Interfaces[bare]
	return mod, bare, isClass || isIface
}
