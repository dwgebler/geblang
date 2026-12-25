package semantic

import "geblang/internal/runtime"

// errorClassRelation answers for a built-in error class as target, which only another error class can stand in for; known is false when actual's ancestry is not visible.
func (a *Analyzer) errorClassRelation(target, actual string) (assignable, known bool) {
	if !a.namesBuiltinError(target) {
		return false, false
	}
	name := actual
	for steps := 0; steps <= len(a.classes); steps++ {
		class, local := a.classes[name]
		if !local {
			break
		}
		if class.parent == "" {
			return false, true
		}
		name = class.parent
	}
	if a.namesBuiltinError(name) {
		return builtinErrorDescends(name, target), true
	}
	if a.staticKind(name) == "primitive" || isCallableTypeName(name) {
		return false, true
	}
	if _, isEnum := a.enums[name]; isEnum {
		return false, true
	}
	if a.sourceTypes == nil {
		return false, false
	}
	module, end, closed := a.sourceTypes.ancestryEnd(name)
	switch {
	case closed:
		return false, a.sourceTypes.isClass(name)
	case module != a.sourceTypes.root && runtime.IsBuiltinErrorClass(end):
		return builtinErrorDescends(end, target), true
	}
	return false, false
}

// namesBuiltinError reports whether name, as this file reads it, is a built-in error class.
func (a *Analyzer) namesBuiltinError(name string) bool {
	if !runtime.IsBuiltinErrorClass(name) || a.importedNames[name] {
		return false
	}
	_, isClass := a.classes[name]
	_, isInterface := a.interfaces[name]
	_, isEnum := a.enums[name]
	return !isClass && !isInterface && !isEnum
}

func builtinErrorDescends(name, ancestor string) bool {
	for ; name != ""; name = runtime.BuiltinErrorParent(name) {
		if name == ancestor {
			return true
		}
	}
	return false
}
