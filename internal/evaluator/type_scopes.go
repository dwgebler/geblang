package evaluator

import (
	"slices"

	"geblang/internal/runtime"
)

// typeNamedIn reports the classes, interfaces, enums and aliases of env and the type parameters of the methods of class.
func typeNamedIn(env *runtime.Environment, class *runtime.Class) func(string) bool {
	return func(name string) bool {
		if _, alias := env.GetTypeAlias(name); alias {
			return true
		}
		value, _ := env.Get(name)
		switch value.(type) {
		case *runtime.Class, *runtime.Interface, *runtime.EnumDef:
			return true
		}
		for _, overloads := range class.Methods {
			for _, method := range overloads {
				if slices.Contains(method.TypeParameters, name) {
					return true
				}
			}
		}
		return false
	}
}
