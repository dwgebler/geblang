package evaluator

import (
	"maps"

	"geblang/internal/runtime"
)

// parentConstructors is parent's constructors with the types the extends clauses below it wrote for its type parameters.
func parentConstructors(parent *runtime.Class, this *runtime.Instance) []runtime.Function {
	bindings := parentTypeBindings(parent, this)
	if len(bindings) == 0 {
		return parent.Constructors
	}
	bound := make([]runtime.Function, len(parent.Constructors))
	for i, constructor := range parent.Constructors {
		bound[i] = withTypeBindings(constructor, bindings)
	}
	return bound
}

func bindParentConstructor(constructor runtime.Function, parent *runtime.Class, this *runtime.Instance) runtime.Function {
	return withTypeBindings(constructor, parentTypeBindings(parent, this))
}

func parentTypeBindings(parent *runtime.Class, this *runtime.Instance) map[string]string {
	if len(parent.TypeParameters) == 0 {
		return nil
	}
	return runtime.DeclaringClassBindings(this, parent)
}

func withTypeBindings(fn runtime.Function, bindings map[string]string) runtime.Function {
	if len(bindings) == 0 {
		return fn
	}
	merged := maps.Clone(fn.TypeBindings)
	if merged == nil {
		merged = make(map[string]string, len(bindings))
	}
	maps.Copy(merged, bindings)
	fn.TypeBindings = merged
	return fn
}
