package desugar

import (
	"reflect"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/token"
	"geblang/internal/typealias"
)

// TypeParamsHideNames makes each name that the file declares or imports as a type, and also uses as a type parameter, mean the parameter wherever that is in scope. aliases tells which from-imported names are aliases. Idempotent.
func TypeParamsHideNames(program *ast.Program, aliases typealias.Lookup) {
	if program == nil {
		return
	}
	TypeParamsHideAliases(program, aliases)
	if program.ParamsApart != nil {
		return
	}
	program.ParamsApart = map[string]string{}
	params := program.TypeParameterNames()
	if len(params) == 0 {
		return
	}
	fresh := freshNames{program: program, suffix: "_param"}
	shared := map[string]string{}
	values := map[string]bool{}
	for _, stmt := range program.Statements {
		names, native := declaredTypeNames(stmt)
		for _, name := range names {
			if params[strings.ToLower(name)] {
				shared[name] = fresh.name(name)
				values[name] = !native
			}
		}
	}
	if len(shared) == 0 {
		return
	}
	program.ParamsApart = shared
	(&paramValues{apart: shared, renames: values}).walk(reflect.ValueOf(program), nil)
}

// declaredTypeNames are the type names a top-level statement brings into the file; native marks an import from a native module, whose members are mostly functions and constants.
func declaredTypeNames(stmt ast.Statement) (names []string, fromNative bool) {
	if export, ok := stmt.(*ast.ExportStatement); ok {
		stmt = export.Statement
	}
	var name *ast.Identifier
	switch s := stmt.(type) {
	case *ast.ClassStatement:
		name = s.Name
	case *ast.InterfaceStatement:
		name = s.Name
	case *ast.EnumStatement:
		name = s.Name
	case *ast.FromImportStatement:
		for _, item := range s.Names {
			names = append(names, item.Local())
		}
		return names, native.IsNativeModule(strings.Join(s.Path, "."))
	}
	if name == nil {
		return nil, false
	}
	return []string{name.Value}, false
}

// paramValues points each value that reads a shared name inside its parameter's scope at the parameter.
type paramValues struct {
	apart   map[string]string
	renames map[string]bool
}

func (p *paramValues) walk(v reflect.Value, scope map[string]bool) {
	switch v.Kind() {
	case reflect.Interface:
		ident, ok := v.Interface().(*ast.Identifier)
		if !ok {
			if !v.IsNil() {
				p.walk(v.Elem(), scope)
			}
			return
		}
		if ident != nil && ident.TypeParam == "" && scope[ident.Value] && v.CanSet() {
			v.Set(reflect.ValueOf(&ast.Identifier{Token: ident.Token, Value: p.apart[ident.Value], TypeParam: ident.Value}))
		}
	case reflect.Pointer:
		if v.IsNil() || v.Type() == identifierType {
			return
		}
		switch n := v.Interface().(type) {
		case *ast.TypeRef:
			return
		case *ast.ClassStatement:
			p.class(n, scope)
			return
		case *ast.FunctionStatement:
			scope = p.within(p.adding(scope, n.Generics), n)
		case *ast.FunctionLiteral:
			scope = p.within(scope, n)
		case *ast.InterfaceStatement:
			scope = p.adding(scope, n.Generics)
		case *ast.InfixExpression:
			if n.Operator == "instanceof" {
				p.walk(reflect.ValueOf(&n.Left).Elem(), scope)
				return
			}
		}
		p.walk(v.Elem(), scope)
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[token.Token]() {
			return
		}
		// Only a decorator of a module-level declaration may name a type, and no parameter has a value there.
		if v.Type() == reflect.TypeFor[ast.Decorator]() {
			scope = nil
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				p.walk(v.Field(i), scope)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			p.walk(v.Index(i), scope)
		}
	case reflect.Map:
		for iter := v.MapRange(); iter.Next(); {
			p.walk(iter.Value(), scope)
		}
	}
}

// class leaves the class's own parameters out of its static methods, which have no instance to bind them.
func (p *paramValues) class(class *ast.ClassStatement, outer map[string]bool) {
	scope := p.adding(outer, class.Generics)
	for i := range class.Members {
		if fn, ok := class.Members[i].(*ast.FunctionStatement); ok && fn.Static {
			p.walk(reflect.ValueOf(fn), outer)
			continue
		}
		p.walk(reflect.ValueOf(class.Members).Index(i), scope)
	}
	p.walk(reflect.ValueOf(class.Destructor), scope)
}

func (p *paramValues) adding(scope map[string]bool, params []*ast.TypeParam) map[string]bool {
	var inner map[string]bool
	for _, param := range params {
		if param == nil || param.Name == nil || !p.renames[param.Name.Value] {
			continue
		}
		if inner == nil {
			inner = map[string]bool{}
			for name := range scope {
				inner[name] = true
			}
		}
		inner[param.Name.Value] = true
	}
	if inner == nil {
		return scope
	}
	return inner
}

// within drops the names that fn binds itself, as a parameter, variable or nested function.
func (p *paramValues) within(scope map[string]bool, fn any) map[string]bool {
	if len(scope) == 0 {
		return scope
	}
	bound := boundNames(fn, false)
	inner := map[string]bool{}
	for name := range scope {
		if !bound[name] {
			inner[name] = true
		}
	}
	return inner
}
