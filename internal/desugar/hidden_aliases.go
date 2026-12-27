package desugar

import (
	"reflect"
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/token"
	"geblang/internal/typealias"
)

// TypeParamsHideAliases renames each top-level type alias that shares its name with a type parameter of the file, so the name means the parameter wherever that is in scope. aliases tells which from-imported names are aliases. Idempotent.
func TypeParamsHideAliases(program *ast.Program, aliases typealias.Lookup) {
	if program == nil || !namesTypeAtTopLevel(program) {
		return
	}
	params := program.TypeParameterNames()
	if len(params) == 0 {
		return
	}
	renames := aliasRenames{}
	fresh := freshNames{program: program, suffix: "_alias"}
	var statements []ast.Statement
	for _, stmt := range program.Statements {
		statements = append(statements, stmt)
		if from, ok := stmt.(*ast.FromImportStatement); ok {
			for i, item := range from.Names {
				local := item.Local()
				if item.Name == nil || aliases == nil || !params[strings.ToLower(local)] {
					continue
				}
				if _, isAlias := aliases(strings.Join(from.Path, ".") + "." + item.Name.Value); isAlias {
					renames[strings.ToLower(local)] = rename{from: local, to: fresh.name(local), exact: true}
					from.Names[i].Alias = &ast.Identifier{Token: item.Name.Token, Value: renames[strings.ToLower(local)].to}
				}
			}
			continue
		}
		alias, ok := typealias.Declared(stmt)
		if !ok || alias.ExportOnly || !params[strings.ToLower(alias.Name.Value)] {
			continue
		}
		name := alias.Name.Value
		to := fresh.name(name)
		renames[strings.ToLower(name)] = rename{from: name, to: to}
		if _, exported := stmt.(*ast.ExportStatement); exported {
			alias.ExportOnly = true
			statements = append(statements, &ast.TypeAliasStatement{Token: alias.Token, Name: &ast.Identifier{Token: alias.Name.Token, Value: to}, Type: alias.Type})
			continue
		}
		alias.Name = &ast.Identifier{Token: alias.Name.Token, Value: to}
	}
	if len(renames) == 0 {
		return
	}
	program.Statements = statements
	if program.RenamedAliases == nil {
		program.RenamedAliases = map[string]string{}
	}
	for _, entry := range renames {
		program.RenamedAliases[entry.to] = entry.from
	}
	renames.apply(reflect.ValueOf(program), boundNames(program, true))
}

// namesTypeAtTopLevel reports a declared alias or a from-import, without which there is nothing to rename.
func namesTypeAtTopLevel(program *ast.Program) bool {
	return slices.ContainsFunc(program.Statements, func(stmt ast.Statement) bool {
		_, from := stmt.(*ast.FromImportStatement)
		_, alias := typealias.Declared(stmt)
		return from || alias
	})
}

type rename struct {
	from, to string
	// exact marks a from-imported name, which is matched by case where a declared alias is not.
	exact bool
}

type aliasRenames map[string]rename

// renamed is the new spelling of name, which may qualify an enum variant, unless a type parameter in hidden is meant.
func (r aliasRenames) renamed(name string, hidden map[string]bool) (string, bool) {
	head, rest, dotted := strings.Cut(name, ".")
	entry, ok := r[strings.ToLower(head)]
	if !ok || hidden[head] || entry.exact && entry.from != head {
		return "", false
	}
	if dotted {
		return entry.to + "." + rest, true
	}
	return entry.to, true
}

// boundNames are the names of the variables, parameters and functions declared under root, or without nested only those that are not inside a function in it; reading one as a value is left alone.
func boundNames(root any, nested bool) map[string]bool {
	bound := map[string]bool{}
	bind := func(name *ast.Identifier) {
		if name != nil {
			bound[name.Value] = true
		}
	}
	ast.Walk(root, func(node any) bool {
		switch n := node.(type) {
		case *ast.FunctionLiteral:
			return nested || node == root
		case *ast.DeclarationStatement:
			bind(n.Name)
		case *ast.Parameter:
			bind(n.Name)
		case *ast.FunctionStatement:
			bind(n.Name)
			return nested || node == root
		case *ast.CatchClause:
			bind(n.Name)
		case *ast.ForStatement:
			bind(n.VarName)
			for _, name := range n.VarNames {
				bind(name)
			}
		case *ast.DestructuringStatement:
			for _, name := range n.Names {
				bind(name)
			}
		case *ast.MatchCase:
			bind(n.Name)
		}
		return true
	})
	return bound
}

var identifierType = reflect.TypeOf((*ast.Identifier)(nil))

func (r aliasRenames) apply(root reflect.Value, bound map[string]bool) {
	done := map[*ast.TypeRef]bool{}
	var walk func(v reflect.Value, hidden map[string]bool)
	value := func(ident *ast.Identifier, hidden map[string]bool) (*ast.Identifier, bool) {
		to, ok := r.renamed(ident.Value, hidden)
		entry := r[strings.ToLower(ident.Value)]
		if !ok || entry.from != ident.Value || bound[ident.Value] {
			return nil, false
		}
		return &ast.Identifier{Token: ident.Token, Value: to}, true
	}
	walk = func(v reflect.Value, hidden map[string]bool) {
		switch v.Kind() {
		case reflect.Interface:
			if ident, ok := v.Interface().(*ast.Identifier); ok && ident != nil && v.CanSet() {
				if to, ok := value(ident, hidden); ok {
					v.Set(reflect.ValueOf(to))
				}
				return
			}
			if !v.IsNil() {
				walk(v.Elem(), hidden)
			}
		case reflect.Pointer:
			if v.IsNil() || v.Type() == identifierType {
				return
			}
			if ref, ok := v.Interface().(*ast.TypeRef); ok {
				if done[ref] {
					return
				}
				done[ref] = true
				if to, ok := r.renamed(ref.Name, hidden); ok && ref.Operator == "" && !ref.Signature {
					ref.Name, ref.Written = to, ref.Name
				}
			}
			if pattern, ok := v.Interface().(*ast.EnumVariantPattern); ok && pattern.Enum != nil {
				if to, ok := r.renamed(pattern.Enum.Value, hidden); ok {
					pattern.Enum = &ast.Identifier{Token: pattern.Enum.Token, Value: to}
				}
			}
			walk(v.Elem(), hidden)
		case reflect.Struct:
			if v.Type() == reflect.TypeFor[token.Token]() {
				return
			}
			// Only a decorator of a module-level declaration may name a type, and no parameter has a value there.
			if v.Type() == reflect.TypeFor[ast.Decorator]() {
				hidden = nil
			}
			if generics := v.FieldByName("Generics"); generics.IsValid() {
				hidden = hiding(hidden, generics.Interface().([]*ast.TypeParam))
			}
			for i := 0; i < v.NumField(); i++ {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i), hidden)
				}
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i), hidden)
			}
		case reflect.Map:
			for iter := v.MapRange(); iter.Next(); {
				walk(iter.Value(), hidden)
			}
		}
	}
	walk(root, nil)
}

func hiding(hidden map[string]bool, params []*ast.TypeParam) map[string]bool {
	if len(params) == 0 {
		return hidden
	}
	inner := make(map[string]bool, len(hidden)+len(params))
	for name := range hidden {
		inner[name] = true
	}
	for _, param := range params {
		if param != nil && param.Name != nil {
			inner[param.Name.Value] = true
		}
	}
	return inner
}

type freshNames struct {
	program *ast.Program
	suffix  string
	taken   map[string]bool
}

func (f *freshNames) name(base string) string {
	if f.taken == nil {
		f.taken = map[string]bool{}
		ast.Inspect(f.program, func(node any) {
			switch n := node.(type) {
			case *ast.Identifier:
				f.taken[strings.ToLower(n.Value)] = true
			case *ast.TypeRef:
				f.taken[strings.ToLower(n.Name)] = true
			}
		})
	}
	name := base + f.suffix
	for f.taken[strings.ToLower(name)] {
		name += "_"
	}
	f.taken[strings.ToLower(name)] = true
	return name
}
