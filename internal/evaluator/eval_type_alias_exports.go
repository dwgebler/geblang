package evaluator

import (
	"os"
	"slices"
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

// Child evaluators start with an empty module table, so lookups fall back to the parent chain.
func (e *Evaluator) moduleForPrefix(prefix string, env *runtime.Environment) *runtime.Module {
	// The scope's own import wins over the last-write-wins importNames map.
	if value, ok := env.Get(prefix); ok {
		if module, ok := value.(*runtime.Module); ok {
			return module
		}
	}
	canonical := prefix
	if target, ok := e.importNames[prefix]; ok {
		canonical = target
	}
	for ev := e; ev != nil; ev = ev.parent {
		if module, ok := ev.modules[canonical]; ok {
			return module
		}
	}
	return nil
}

func (e *Evaluator) exportedTypeAliasTarget(name string, env *runtime.Environment) (string, bool) {
	prefix, member, ok := cutLastDot(name)
	if !ok {
		return "", false
	}
	module := e.moduleForPrefix(prefix, env)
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

// An alias naming a class, interface or enum is exported as that type so it can be constructed and imported.
func (e *Evaluator) exportAliasedTypes(canonical string, exports map[string]runtime.Value, aliases map[string]string, env *runtime.Environment) {
	for name, target := range aliases {
		if _, taken := exports[name]; taken || strings.ContainsAny(target, "<>|&?") {
			continue
		}
		if value, ok := e.aliasTargetValue(canonical, target, exports, env); ok {
			exports[name] = value
		}
	}
}

func (e *Evaluator) aliasTargetValue(canonical, target string, exports map[string]runtime.Value, env *runtime.Environment) (runtime.Value, bool) {
	prefix, member, qualified := cutLastDot(target)
	if !qualified {
		return nil, false
	}
	var value runtime.Value
	var found bool
	if prefix == canonical {
		value, found = exports[member]
	} else if module := e.moduleForPrefix(prefix, env); module != nil {
		value, found = module.Exports[member]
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
		value, exists := env.Get(target.Name)
		return value, exists && isTypeValue(value)
	}
	module := e.moduleForPrefix(prefix, env)
	if module == nil {
		return nil, false
	}
	value, exists := module.Exports[member]
	if !exists || !isTypeValue(value) {
		return nil, false
	}
	return value, true
}

func (e *Evaluator) sourceTypeAliasTargets() *typealias.SourceLookup {
	return typealias.NewSourceLookup(e.sourceTypeProgram)
}

func (e *Evaluator) sourceTypeProgram(canonical string) (*ast.Program, bool) {
	path, err := e.resolveModulePath(canonical)
	if err != nil {
		return nil, false
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	return program, len(p.Errors()) == 0
}

// noteImportName records an import that calls a module by a different name.
func (e *Evaluator) noteImportName(alias, canonical string) {
	if alias == canonical || e.renamedModules[alias] {
		return
	}
	if e.renamedModules == nil {
		e.renamedModules = map[string]bool{}
	}
	e.renamedModules[alias] = true
	e.moduleNameReused = e.moduleNameReused || native.IsNativeModule(alias)
	for ev := e; ev != nil && !e.moduleNameReused; ev = ev.parent {
		_, e.moduleNameReused = ev.modules[alias]
	}
}

// misreadsCanonical reports whether a full type name in ref means another type when read in env.
func (e *Evaluator) misreadsCanonical(ref *ast.TypeRef, env *runtime.Environment) bool {
	if ref == nil {
		return false
	}
	if prefix, _, qualified := cutLastDot(ref.Name); qualified {
		if module := e.moduleForPrefix(prefix, env); module != nil && module.Canonical != "" && module.Canonical != prefix {
			return true
		}
	}
	if e.misreadsCanonical(ref.Left, env) || e.misreadsCanonical(ref.Right, env) {
		return true
	}
	return slices.ContainsFunc(ref.Arguments, func(arg *ast.TypeRef) bool { return e.misreadsCanonical(arg, env) })
}

func (e *Evaluator) typeAliasLookup(env *runtime.Environment) typealias.Lookup {
	return func(name string) (string, bool) {
		if target, ok := env.GetTypeAlias(name); ok {
			return target.String(), true
		}
		return e.exportedTypeAliasTarget(name, env)
	}
}
