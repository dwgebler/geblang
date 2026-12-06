package native

import (
	"fmt"

	"geblang/internal/runtime"
)

// GeneratorMethods is the canonical method list for dir/catalog guards.
var GeneratorMethods = []string{"next", "done", "close"}

// GeneratorMethod is the manual-stepping dispatcher shared by both backends.
func GeneratorMethod(g *runtime.Generator, name string, args []runtime.Value) (runtime.Value, error) {
	return GeneratorMethodFor(g, name, args, nil)
}

// GeneratorMethodFor is GeneratorMethod with the advancing runtime named (see runtime.Generator.NextFor).
func GeneratorMethodFor(g *runtime.Generator, name string, args []runtime.Value, consumer any) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("generator.%s expects no arguments", name)
	}
	switch name {
	case "next":
		value, ok, err := g.NextFor(consumer)
		if err != nil {
			return nil, err
		}
		if !ok {
			return runtime.Null{}, nil
		}
		return value, nil
	case "done":
		done, err := g.PeekDoneFor(consumer)
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: done}, nil
	case "close":
		if err := g.Close(); err != nil {
			return nil, err
		}
		return runtime.Null{}, nil
	default:
		return nil, fmt.Errorf("generator has no method %s", name)
	}
}
