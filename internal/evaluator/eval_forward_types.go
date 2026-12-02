package evaluator

import (
	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// forwardTypeScope lets a top-level class or interface extend or implement one declared later in the same module.
type forwardTypeScope struct {
	env      *runtime.Environment
	decls    map[string]ast.Statement
	aliases  map[string]*ast.TypeRef
	built    map[ast.Statement]runtime.Value
	building map[ast.Statement]bool
	// pending holds an early-built class's side effects, run when its declaration is reached so they keep source order.
	pending map[ast.Statement][]func() error
}

func newForwardTypeScope(stmts []ast.Statement, env *runtime.Environment) *forwardTypeScope {
	scope := &forwardTypeScope{env: env, decls: map[string]ast.Statement{}, aliases: map[string]*ast.TypeRef{}, built: map[ast.Statement]runtime.Value{}, building: map[ast.Statement]bool{}, pending: map[ast.Statement][]func() error{}}
	for _, stmt := range stmts {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		switch s := stmt.(type) {
		case *ast.ClassStatement:
			scope.decls[s.Name.Value] = s
		case *ast.InterfaceStatement:
			scope.decls[s.Name.Value] = s
		case *ast.TypeAliasStatement:
			if s.Type != nil && s.Type.Operator == "" && !s.Type.Nullable {
				scope.aliases[s.Name.Value] = s.Type
			}
		}
	}
	return scope
}

// declaration follows same-module aliases from name to the class or interface declaration it names.
func (scope *forwardTypeScope) declaration(name string) (ast.Statement, bool) {
	for depth := 0; depth < 16; depth++ {
		if stmt, ok := scope.decls[name]; ok {
			return stmt, true
		}
		target, ok := scope.aliases[name]
		if !ok {
			return nil, false
		}
		name = target.Name
	}
	return nil, false
}

// resolveLinkedType resolves an extends/implements target, building a later same-module declaration early when needed.
func (e *Evaluator) resolveLinkedType(ref *ast.TypeRef, env *runtime.Environment) (runtime.Value, bool, error) {
	value, ok, err := e.resolveTypeValue(ref, env)
	if ok || err != nil {
		return value, ok, err
	}
	scope := e.forwardTypes
	if scope == nil || scope.env != env || ref == nil || ref.Operator != "" {
		return nil, false, nil
	}
	stmt, found := scope.declaration(ref.Name)
	if !found || scope.building[stmt] {
		return nil, false, nil
	}
	if built, done := scope.built[stmt]; done {
		return built, true, nil
	}
	scope.building[stmt] = true
	defer delete(scope.building, stmt)
	var built runtime.Value
	switch s := stmt.(type) {
	case *ast.ClassStatement:
		class, effects, err := e.buildClass(s, env)
		if err != nil {
			return nil, false, err
		}
		scope.pending[stmt] = effects
		built = class
	case *ast.InterfaceStatement:
		iface, err := e.buildInterface(s, env)
		if err != nil {
			return nil, false, err
		}
		built = iface
	}
	scope.built[stmt] = built
	return built, true, nil
}

// prebuiltType returns the value built early for stmt, so its declaration keeps one identity, plus its pending side effects.
func (e *Evaluator) prebuiltType(stmt ast.Statement, env *runtime.Environment) (runtime.Value, []func() error, bool) {
	if e.forwardTypes == nil || e.forwardTypes.env != env {
		return nil, nil, false
	}
	value, ok := e.forwardTypes.built[stmt]
	if !ok {
		return nil, nil, false
	}
	effects := e.forwardTypes.pending[stmt]
	delete(e.forwardTypes.pending, stmt)
	return value, effects, true
}
