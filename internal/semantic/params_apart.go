package semantic

import (
	"slices"
	"strings"

	"geblang/internal/ast"
)

// SetParamsApart gives each type parameter that shares its name with a type of the file its own name while the file is analysed; restore puts the source names back.
func SetParamsApart(program *ast.Program) (restore func()) {
	if len(program.ParamsApart) == 0 {
		return func() {}
	}
	var undo []func()
	renamed := map[*string]bool{}
	rename := func(name *string) {
		apart, ok := program.ParamsApart[*name]
		if !ok || renamed[name] {
			return
		}
		written := *name
		*name, renamed[name] = apart, true
		undo = append(undo, func() { *name = written })
	}
	ast.Inspect(program, func(node any) {
		params, heads := genericDeclaration(node)
		scope := map[string]bool{}
		for _, param := range params {
			if param != nil && param.Name != nil && program.ParamsApart[param.Name.Value] != "" {
				scope[param.Name.Value] = true
				rename(&param.Name.Value)
			}
		}
		if len(scope) == 0 {
			return
		}
		outside := outerDecorators(node)
		ast.Walk(node, func(inner any) bool {
			switch n := inner.(type) {
			case *ast.Decorator:
				return !outside[n]
			case *ast.TypeRef:
				if scope[n.Name] && n.Operator == "" && !n.Signature && !slices.Contains(heads, n) {
					rename(&n.Name)
				}
			case *ast.InfixExpression:
				if target, ok := n.Right.(*ast.Identifier); ok && n.Operator == "instanceof" && scope[target.Value] {
					rename(&target.Value)
				}
			}
			return true
		})
	})
	return func() {
		for _, back := range undo {
			back()
		}
	}
}

// outerDecorators are the decorators that run when node is declared, where its type parameters have no value.
func outerDecorators(node any) map[*ast.Decorator]bool {
	outside := map[*ast.Decorator]bool{}
	ast.Walk(node, func(inner any) bool {
		switch n := inner.(type) {
		case *ast.Decorator:
			outside[n] = true
			return false
		case *ast.BlockStatement, *ast.FunctionLiteral:
			return false
		}
		return true
	})
	return outside
}

// genericDeclaration returns a declaration's type parameters and the types it extends or implements, which never name a parameter themselves.
func genericDeclaration(node any) (params []*ast.TypeParam, heads []*ast.TypeRef) {
	switch n := node.(type) {
	case *ast.FunctionStatement:
		return n.Generics, nil
	case *ast.ClassStatement:
		return n.Generics, append(slices.Clone(n.Implements), n.Extends)
	case *ast.InterfaceStatement:
		return n.Generics, n.Parents
	case *ast.FunctionSignature:
		return n.Generics, nil
	}
	return nil, nil
}

// sourceParamNames spells renamed parameters as the source does, saying which is the parameter where message names the type too.
func sourceParamNames(program *ast.Program, message string) string {
	for written, apart := range program.ParamsApart {
		parts := strings.Split(message, apart)
		if strings.Contains(strings.Join(parts, " "), written) {
			message = strings.ReplaceAll(message, "type parameter "+apart, "type parameter "+written)
			parts, written = strings.Split(message, apart), "type parameter "+written
		}
		message = strings.Join(parts, written)
	}
	return message
}

// apartNamesAssignable accepts a type parameter where the type it shares its name with fits; the value is checked when the code runs.
func (a *Analyzer) apartNamesAssignable(target, actual string) bool {
	if len(a.paramsApart()) == 0 {
		return false
	}
	writtenTarget, writtenActual := a.sharedName(target), a.sharedName(actual)
	return (writtenTarget != target || writtenActual != actual) && a.typeNamesAssignable(writtenTarget, writtenActual)
}

// apartTypesAssignable is apartNamesAssignable for types with arguments.
func (a *Analyzer) apartTypesAssignable(target, actual typeInfo) bool {
	if len(a.paramsApart()) == 0 {
		return false
	}
	writtenTarget, inTarget := a.sharedType(target)
	writtenActual, inActual := a.sharedType(actual)
	return (inTarget || inActual) && a.typesAssignable(writtenTarget, writtenActual)
}

func (a *Analyzer) sharedName(name string) string {
	for written, apart := range a.paramsApart() {
		if apart == name {
			return written
		}
	}
	return name
}

func (a *Analyzer) sharedType(info typeInfo) (typeInfo, bool) {
	written := a.sharedName(info.name)
	changed := written != info.name
	info.name = written
	args := slices.Clone(info.args)
	for i := range args {
		arg, shared := a.sharedType(args[i])
		args[i], changed = arg, changed || shared
	}
	info.args = args
	return info, changed
}

// namesSharedParam reports a type whose values are known only when the code runs, so they cannot make overloads ambiguous before.
func (a *Analyzer) namesSharedParam(info typeInfo) bool {
	_, shared := a.sharedType(info)
	return shared
}

func (a *Analyzer) paramsApart() map[string]string {
	if a.program == nil {
		return nil
	}
	return a.program.ParamsApart
}
