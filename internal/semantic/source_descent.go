package semantic

import (
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// Descent answers from module source whether one declared type is, extends or implements another, loading modules only when asked.
func Descent(load func(string) (*ast.Program, bool)) func(targetModule, target, actualModule, actual string) (assignable, known bool) {
	return NewSourceTypeGraph(nil, "", load).descends
}

// descends takes "" as the module of a built-in error class; known is false when either type or a supertype cannot be resolved.
func (g *SourceTypeGraph) descends(targetModule, target, actualModule, actual string) (assignable, known bool) {
	wanted, ok := g.declaredID(targetModule, target)
	if !ok {
		return false, false
	}
	start, ok := g.decl(actualModule, actual)
	if !ok {
		return false, false
	}
	known = true
	seen := map[string]bool{start.id(): true}
	for queue := []sourceDecl{start}; len(queue) > 0; queue = queue[1:] {
		current := queue[0]
		if current.id() == wanted {
			return true, true
		}
		for _, ref := range current.parents {
			if parent, ok := g.decl(current.module, ref.Name); ok {
				if !seen[parent.id()] {
					seen[parent.id()] = true
					queue = append(queue, parent)
				}
				continue
			}
			if runtime.IsBuiltinErrorClass(ref.Name) {
				for name := ref.Name; name != ""; name = runtime.BuiltinErrorParent(name) {
					if id, _ := g.declaredID("", name); id == wanted {
						return true, true
					}
				}
				continue
			}
			class, isNative := g.nativeClassNamed(current.module, ref.Name)
			if !isNative {
				known = false
			} else if class == wanted {
				return true, true
			}
		}
	}
	return false, known
}

func (g *SourceTypeGraph) declaredID(module, name string) (string, bool) {
	if d, ok := g.decl(module, name); ok {
		return d.id(), true
	}
	if module == "" && runtime.IsBuiltinErrorClass(name) || native.IsNativeType(module, name) {
		return module + "." + name, true
	}
	return "", false
}
