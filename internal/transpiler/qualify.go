package transpiler

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/token"
)

// declaredTypes lists the class, interface, enum and type alias names a module declares at top level.
func declaredTypes(prog *ast.Program) map[string]token.Token {
	out := map[string]token.Token{}
	if prog == nil {
		return out
	}
	for _, stmt := range prog.Statements {
		s := stmt
		if exp, ok := s.(*ast.ExportStatement); ok {
			s = exp.Statement
		}
		switch n := s.(type) {
		case *ast.ClassStatement:
			out[n.Name.Value] = n.Token
		case *ast.InterfaceStatement:
			out[n.Name.Value] = n.Token
		case *ast.EnumStatement:
			out[n.Name.Value] = n.Token
		case *ast.TypeAliasStatement:
			out[n.Name.Value] = n.Token
		}
	}
	return out
}

// qualifyImportedTypes rewrites `m.Type` and aliased type imports to the bare name all modules share in one Go package.
func qualifyImportedTypes(input Input, canonicals []string) (map[string]map[string]token.Token, []Diagnostic) {
	declared := map[string]map[string]token.Token{}
	owner := map[string]string{}
	var diags []Diagnostic
	for _, canonical := range canonicals {
		declared[canonical] = declaredTypes(input.Modules[canonical])
		names := make([]string, 0, len(declared[canonical]))
		for name := range declared[canonical] {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if first, dup := owner[name]; dup {
				tok := declared[canonical][name]
				diags = append(diags, Diagnostic{
					Severity: SeverityError, File: sourceOf(input, canonical), Line: tok.Line, Column: tok.Column,
					Message: fmt.Sprintf("type %s is declared in both %s and %s; geblang build --native compiles all modules into one namespace", name, first, canonical),
					Hint:    "rename one of the types, or use 'geblang build'",
				})
				continue
			}
			owner[name] = canonical
		}
	}
	for _, canonical := range canonicals {
		prog := input.Modules[canonical]
		if prog == nil {
			continue
		}
		bindings := map[string]string{}
		aliases := map[string]string{}
		for _, stmt := range prog.Statements {
			switch s := stmt.(type) {
			case *ast.ImportStatement:
				if _, ok := input.Modules[strings.Join(s.Path, ".")]; ok && len(s.Path) > 0 {
					bindings[s.ModuleName()] = strings.Join(s.Path, ".")
				}
			case *ast.FromImportStatement:
				from := strings.Join(s.Path, ".")
				for _, n := range s.Names {
					if n.Name == nil {
						continue
					}
					if _, ok := declared[from][n.Name.Value]; ok && n.Local() != n.Name.Value {
						aliases[n.Local()] = n.Name.Value
					}
				}
			}
		}
		if len(bindings) == 0 && len(aliases) == 0 {
			continue
		}
		q := qualifier{declared: declared, bindings: bindings, aliases: aliases, file: sourceOf(input, canonical)}
		ast.Inspect(prog, func(n any) {
			if ref, ok := n.(*ast.TypeRef); ok {
				q.typeRef(ref)
			}
		})
		rewriteExpressions(reflect.ValueOf(prog), q.expression)
		diags = append(diags, q.diags...)
	}
	return declared, diags
}

func sourceOf(input Input, canonical string) string {
	if src := input.Sources[canonical]; src != "" {
		return src
	}
	return canonical
}

type qualifier struct {
	declared map[string]map[string]token.Token
	bindings map[string]string
	aliases  map[string]string
	file     string
	diags    []Diagnostic
}

func (q *qualifier) typeRef(ref *ast.TypeRef) {
	if real, ok := q.aliases[ref.Name]; ok {
		ref.Name = real
		return
	}
	dot := strings.IndexByte(ref.Name, '.')
	if dot < 0 {
		return
	}
	module, ok := q.bindings[ref.Name[:dot]]
	if !ok {
		return
	}
	name := ref.Name[dot+1:]
	if _, ok := q.declared[module][name]; ok {
		ref.Name = name
		return
	}
	q.diags = append(q.diags, Diagnostic{
		Severity: SeverityError, File: q.file, Line: ref.Token.Line, Column: ref.Token.Column,
		Message: fmt.Sprintf("type %s does not name a type declared in module %s", ref.Name, module),
		Hint:    "import the type from the module that declares it, or use 'geblang build'",
	})
}

func (q *qualifier) expression(e ast.Expression) ast.Expression {
	switch x := e.(type) {
	case *ast.Identifier:
		if real, ok := q.aliases[x.Value]; ok {
			return &ast.Identifier{Token: x.Token, Value: real}
		}
		// instanceof folds `m.Type` into one dotted identifier.
		head, rest, dotted := strings.Cut(x.Value, ".")
		if module, ok := q.bindings[head]; ok && dotted {
			name, _, _ := strings.Cut(rest, ".")
			if _, ok := q.declared[module][name]; ok {
				return &ast.Identifier{Token: x.Token, Value: rest}
			}
		}
	case *ast.SelectorExpression:
		base, ok := x.Object.(*ast.Identifier)
		if !ok || x.Optional || x.Name == nil {
			return nil
		}
		module, ok := q.bindings[base.Value]
		if !ok {
			return nil
		}
		if _, ok := q.declared[module][x.Name.Value]; ok {
			return &ast.Identifier{Token: x.Name.Token, Value: x.Name.Value}
		}
	}
	return nil
}

var (
	expressionType = reflect.TypeOf((*ast.Expression)(nil)).Elem()
	tokenValueType = reflect.TypeOf(token.Token{})
)

// rewriteExpressions replaces every expression slot reachable from v for which fn returns a non-nil node.
func rewriteExpressions(v reflect.Value, fn func(ast.Expression) ast.Expression) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			rewriteExpressions(v.Elem(), fn)
		}
	case reflect.Struct:
		if v.Type() == tokenValueType {
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if !v.Type().Field(i).IsExported() {
				continue
			}
			rewriteSlot(v.Field(i), fn)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			rewriteSlot(v.Index(i), fn)
		}
	case reflect.Map:
		iter := v.MapRange()
		for iter.Next() {
			rewriteExpressions(iter.Value(), fn)
		}
	}
}

func rewriteSlot(slot reflect.Value, fn func(ast.Expression) ast.Expression) {
	if slot.Type() == expressionType && !slot.IsNil() && slot.CanSet() {
		if repl := fn(slot.Interface().(ast.Expression)); repl != nil {
			slot.Set(reflect.ValueOf(repl))
			return
		}
	}
	rewriteExpressions(slot, fn)
}
