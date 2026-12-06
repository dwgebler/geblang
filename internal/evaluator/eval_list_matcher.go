package evaluator

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
)

func (e *Evaluator) listMatcher() native.Matcher {
	return native.Matcher{Equal: e.valuesEqual, HasEq: func(instance *runtime.Instance) bool {
		return len(lookupMethodOverloads(instance.Class, "__eq")) > 0
	}}
}
