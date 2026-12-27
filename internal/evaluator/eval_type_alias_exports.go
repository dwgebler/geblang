package evaluator

import (
	"os"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
)

func isTypeValue(value runtime.Value) bool {
	switch value.(type) {
	case *runtime.Class, *runtime.Interface, *runtime.EnumDef:
		return true
	}
	return false
}

func cutLastDot(name string) (string, string, bool) {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 || dot == len(name)-1 {
		return "", "", false
	}
	return name[:dot], name[dot+1:], true
}

// importedModule resolves a module as env's own imports name it.
func (e *Evaluator) importedModule(prefix string, env *runtime.Environment) *runtime.Module {
	if value, ok := env.Get(prefix); ok {
		if module, ok := value.(*runtime.Module); ok {
			return module
		}
	}
	return nil
}

// loadedModule finds a module by its path; child evaluators start with an empty table, so it searches the parent chain.
func (e *Evaluator) loadedModule(path string) *runtime.Module {
	for ev := e; ev != nil; ev = ev.parent {
		if module, ok := ev.modules[path]; ok {
			return module
		}
	}
	module, _ := e.isolation.programModule(path)
	return module
}

// typeModule is the path of the module that prefix names in a type. A module path always names its own module, since desugar.ModuleTypeNames spells out any import alias that is one.
func (e *Evaluator) typeModule(prefix string, env *runtime.Environment) string {
	if native.IsNativeModule(prefix) || e.loadedModule(prefix) != nil {
		return prefix
	}
	if env != nil {
		if module, ok := env.GetModule(prefix); ok && module.Canonical != "" {
			return module.Canonical
		}
	}
	return prefix
}

// typeInModule finds the type that a module declares or exports as name.
func (e *Evaluator) typeInModule(path, name string) runtime.Value {
	if value := e.exportInModule(path, name); value != nil {
		return value
	}
	if class, ok := e.classInModule(path, name); ok {
		return class
	}
	if iface, ok := e.interfaceInModule(path, name); ok {
		return iface
	}
	if enum, ok := e.enumInModule(path, name); ok {
		return enum
	}
	return nil
}

func (e *Evaluator) exportInModule(path, name string) runtime.Value {
	if module := e.loadedModule(path); module != nil {
		if value, _ := module.ExportedValue(name); value != nil {
			return value
		}
	}
	return e.nativeTypeInModule(path, name)
}

func (e *Evaluator) nativeTypeInModule(path, name string) runtime.Value {
	if !native.IsNativeModule(path) {
		return nil
	}
	cached, ok := e.nativeTypeModules.Load(path)
	if !ok {
		if e.ensureBuiltinTypes() != nil {
			return nil
		}
		cached, _ = e.nativeTypeModules.LoadOrStore(path, e.builtinModuleValue(path, ""))
	}
	if value := cached.(*runtime.Module).Exports[name]; isTypeValue(value) {
		return value
	}
	return nil
}

func (e *Evaluator) exportedTypeAliasTarget(name string, env *runtime.Environment) (string, bool) {
	prefix, member, ok := cutLastDot(name)
	if !ok {
		return "", false
	}
	module := e.loadedModule(e.typeModule(prefix, env))
	if module == nil {
		return "", false
	}
	target, ok := module.TypeAliases[member]
	return target, ok
}

func (e *Evaluator) exportedTypeAlias(name string, env *runtime.Environment) (*ast.TypeRef, bool) {
	target, ok := e.exportedTypeAliasTarget(name, env)
	if !ok {
		return nil, false
	}
	ref, err := parser.ParseTypeRef(target)
	if err != nil {
		return nil, false
	}
	return ref, true
}

// An alias naming a class, interface, enum or native constructor is exported as that value so it can be constructed and imported.
func (e *Evaluator) exportAliasedTypes(canonical string, exports map[string]runtime.Value, aliases map[string]string) {
	for name, target := range aliases {
		if _, taken := exports[name]; taken || strings.ContainsAny(target, "<>|&?") {
			continue
		}
		if value, ok := e.aliasTargetValue(canonical, target, exports); ok {
			exports[name] = value
		}
	}
}

func (e *Evaluator) aliasTargetValue(canonical, target string, exports map[string]runtime.Value) (runtime.Value, bool) {
	prefix, member, qualified := cutLastDot(target)
	if !qualified {
		class, ok := runtime.BuiltinErrorClass(target)
		return class, ok
	}
	var value runtime.Value
	var found bool
	if prefix == canonical {
		value, found = exports[member]
	} else {
		value = e.exportInModule(prefix, member)
		found = value != nil
	}
	if !found && native.IsNativeModule(prefix) {
		constructor, _ := e.NativeMemberValue(prefix, member)
		_, found = constructor.(runtime.Function)
		return constructor, found
	}
	return value, found && isTypeValue(value)
}

func (e *Evaluator) resolveAliasedTypeValue(ref *ast.TypeRef, env *runtime.Environment) (runtime.Value, bool) {
	target := e.resolveTypeRef(ref, env)
	if target == nil || target.Operator != "" {
		return nil, false
	}
	prefix, member, qualified := cutLastDot(target.Name)
	if !qualified {
		if value, exists := env.Get(target.Name); exists {
			return value, isTypeValue(value)
		}
		class, ok := runtime.BuiltinErrorClass(target.Name)
		return class, ok
	}
	value := e.exportInModule(e.typeModule(prefix, env), member)
	return value, isTypeValue(value)
}

func (e *Evaluator) sourceTypeProgram(path string) (*ast.Program, bool) {
	if program, ok := e.modulePrograms[path]; ok {
		return program, true
	}
	if program, ok := e.typeSources[path]; ok {
		return program, true
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, false
	}
	if len(e.loading) > 0 {
		if e.typeSources == nil {
			e.typeSources = map[string]*ast.Program{}
		}
		e.typeSources[path] = program
	}
	return program, true
}

func (e *Evaluator) typeAliasLookup(env *runtime.Environment) typealias.Lookup {
	return func(name string) (string, bool) {
		if target, ok := env.GetTypeAlias(name); ok {
			return target.String(), true
		}
		return e.exportedTypeAliasTarget(name, env)
	}
}
