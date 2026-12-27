// Package typealias expands exported cross-module type aliases identically for both backends.
package typealias

import (
	"strings"
	"unicode"

	"geblang/internal/ast"
	"geblang/internal/parser"
	"geblang/internal/token"
)

const maxDepth = 16

// Lookup returns the target type source of an alias reference, or false when name is not an alias.
type Lookup func(name string) (string, bool)

// ApplyReferenceModifiers applies a reference's `?` and `[]` to its resolved target; `X[]` over a list, nullable or union X wraps it rather than merging flags.
func ApplyReferenceModifiers(resolved, ref *ast.TypeRef) *ast.TypeRef {
	if ref.ListAlias && (resolved.ListAlias || resolved.Nullable || resolved.Operator != "") {
		return &ast.TypeRef{Token: ref.Token, Name: "list", Nullable: ref.Nullable, Arguments: []*ast.TypeRef{resolved}}
	}
	if ref.Nullable && resolved.Operator != "" {
		resolved = resolved.NullableForm()
	}
	resolved.Nullable = resolved.Nullable || (ref.Nullable && resolved.Operator == "")
	resolved.ListAlias = resolved.ListAlias || ref.ListAlias
	return resolved
}

// Expand substitutes every alias reference in ref, recursively, leaving other names untouched.
func Expand(ref *ast.TypeRef, lookup Lookup) *ast.TypeRef {
	return expand(ref, lookup, 0)
}

// ExpandOnce is Expand for a lookup whose targets are final, so none is looked up again.
func ExpandOnce(ref *ast.TypeRef, lookup Lookup) *ast.TypeRef {
	return expand(ref, lookup, maxDepth)
}

func expand(ref *ast.TypeRef, lookup Lookup, depth int) *ast.TypeRef {
	if ref == nil || depth > maxDepth {
		return ref
	}
	if ref.Operator != "" {
		left := expand(ref.Left, lookup, depth)
		right := expand(ref.Right, lookup, depth)
		if left == ref.Left && right == ref.Right {
			return ref
		}
		out := *ref
		out.Left, out.Right = left, right
		return &out
	}
	if target, ok := lookup(ref.Name); ok {
		if parsed, err := parser.ParseTypeRef(target); err == nil {
			resolved := *expand(parsed, lookup, depth+1)
			resolved.Token = ref.Token
			if len(resolved.Arguments) == 0 && len(ref.Arguments) > 0 && resolved.Operator == "" {
				resolved.Arguments = make([]*ast.TypeRef, len(ref.Arguments))
				for i, arg := range ref.Arguments {
					resolved.Arguments[i] = expand(arg, lookup, depth)
				}
			}
			return ApplyReferenceModifiers(&resolved, ref)
		}
	}
	if ref.Signature {
		return ref.WithSignatureMapped(func(t *ast.TypeRef) *ast.TypeRef { return expand(t, lookup, depth) })
	}
	var args []*ast.TypeRef
	for i, arg := range ref.Arguments {
		expanded := expand(arg, lookup, depth)
		if expanded != arg && args == nil {
			args = append([]*ast.TypeRef(nil), ref.Arguments...)
		}
		if args != nil {
			args[i] = expanded
		}
	}
	if args == nil {
		return ref
	}
	out := *ref
	out.Arguments = args
	return &out
}

func namesAnyAlias(source string, lookup Lookup) bool {
	for _, name := range strings.FieldsFunc(source, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' }) {
		if _, ok := lookup(name); ok {
			return true
		}
	}
	return false
}

// ExpandString expands aliases inside a type source string; unparsable input is returned unchanged.
func ExpandString(source string, lookup Lookup) string {
	if !strings.ContainsRune(source, '.') && !namesAnyAlias(source, lookup) {
		return source
	}
	ref, err := parser.ParseTypeRef(source)
	if err != nil {
		return source
	}
	expanded := Expand(ref, lookup)
	if expanded == ref {
		return source
	}
	return expanded.String()
}

// Ambient gives the lookup for built-in module types a program names without an import; the package that knows those types sets it.
var Ambient = func(*ast.Program) Lookup { return func(string) (string, bool) { return "", false } }

type programScope struct {
	ambient     Lookup
	canonical   string
	imports     map[string]*ast.ImportStatement
	fromImports map[string]string
	declared    map[string]bool
	local       map[string]*ast.TypeRef
}

func newProgramScope(program *ast.Program, canonical string) *programScope {
	scope := &programScope{ambient: Ambient(program), canonical: canonical, imports: map[string]*ast.ImportStatement{}, fromImports: map[string]string{}, declared: map[string]bool{}, local: map[string]*ast.TypeRef{}}
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		switch s := stmt.(type) {
		case *ast.ImportStatement:
			if name := s.ModuleName(); name != "" {
				scope.imports[name] = s
			}
		case *ast.FromImportStatement:
			for _, item := range s.Names {
				if item.Name != nil {
					scope.fromImports[item.Local()] = strings.Join(s.Path, ".") + "." + item.Name.Value
				}
			}
		case *ast.ClassStatement:
			scope.declared[s.Name.Value] = true
		case *ast.InterfaceStatement:
			scope.declared[s.Name.Value] = true
		case *ast.EnumStatement:
			scope.declared[s.Name.Value] = true
		case *ast.TypeAliasStatement:
			if s.Name != nil && s.Type != nil && !s.ExportOnly {
				scope.local[strings.ToLower(s.Name.Value)] = s.Type
			}
		}
	}
	for _, cycle := range Cycles(program.Statements) {
		delete(scope.local, strings.ToLower(cycle.Alias.Name.Value))
	}
	return scope
}

func (s *programScope) importedModule(prefix string) (string, bool) {
	imp, ok := s.imports[prefix]
	if !ok || imp.TypesSpelled {
		return "", false
	}
	return strings.Join(imp.Path, "."), true
}

func (s *programScope) canonicalize(ref *ast.TypeRef, depth int) *ast.TypeRef {
	if ref == nil || depth > maxDepth {
		return ref
	}
	out := *ref
	if ref.Operator != "" {
		out.Left = s.canonicalize(ref.Left, depth)
		out.Right = s.canonicalize(ref.Right, depth)
		return &out
	}
	if ref.Signature {
		return ref.WithSignatureMapped(func(t *ast.TypeRef) *ast.TypeRef { return s.canonicalize(t, depth) })
	}
	if dot := strings.LastIndexByte(ref.Name, '.'); dot > 0 {
		if target, ok := s.importedModule(ref.Name[:dot]); ok {
			out.Name = target + "." + ref.Name[dot+1:]
		}
	} else if local, ok := s.local[strings.ToLower(ref.Name)]; ok {
		resolved := *s.canonicalize(local, depth+1)
		resolved.Token = ref.Token
		if len(resolved.Arguments) == 0 && len(ref.Arguments) > 0 && resolved.Operator == "" {
			resolved.Arguments = make([]*ast.TypeRef, len(ref.Arguments))
			for i, arg := range ref.Arguments {
				resolved.Arguments[i] = s.canonicalize(arg, depth)
			}
		}
		return ApplyReferenceModifiers(&resolved, ref)
	} else if s.declared[ref.Name] {
		if s.canonical != "" {
			out.Name = s.canonical + "." + ref.Name
		}
	} else if target, ok := s.fromImports[ref.Name]; ok {
		out.Name = target
	} else if target, ok := s.ambient(ref.Name); ok {
		out.Name = target
	}
	if len(ref.Arguments) > 0 {
		out.Arguments = make([]*ast.TypeRef, len(ref.Arguments))
		for i, arg := range ref.Arguments {
			out.Arguments[i] = s.canonicalize(arg, depth)
		}
	}
	return &out
}

// ExportedFromProgram returns a module's exported aliases with every module qualifier canonical.
func ExportedFromProgram(program *ast.Program, canonical string) map[string]string {
	var scope *programScope
	var aliases map[string]string
	for _, stmt := range program.Statements {
		exported, ok := stmt.(*ast.ExportStatement)
		if !ok {
			continue
		}
		alias, ok := exported.Statement.(*ast.TypeAliasStatement)
		if !ok || alias.Name == nil || alias.Type == nil {
			continue
		}
		if scope == nil {
			scope = newProgramScope(program, canonical)
			aliases = map[string]string{}
		}
		aliases[alias.Name.Value] = scope.canonicalize(alias.Type, 0).String()
	}
	return aliases
}

// SourceLookup reads exported aliases from module sources for static analysis.
type SourceLookup struct {
	resolve func(canonical string) (*ast.Program, bool)
	aliases func(canonical string) (map[string]string, bool)
	cache   map[string]map[string]string
}

// NewSourceLookup builds a lookup over modules parsed by resolve.
func NewSourceLookup(resolve func(canonical string) (*ast.Program, bool)) *SourceLookup {
	return &SourceLookup{resolve: resolve, cache: map[string]map[string]string{}}
}

// Target returns the canonical target of canonical.name when it is an exported alias.
func (l *SourceLookup) Target(qualified string) (string, bool) {
	if l == nil {
		return "", false
	}
	dot := strings.LastIndexByte(qualified, '.')
	if dot <= 0 {
		return "", false
	}
	module, name := qualified[:dot], qualified[dot+1:]
	aliases, cached := l.cache[module]
	if !cached {
		if l.aliases != nil {
			aliases, _ = l.aliases(module)
		} else if program, ok := l.resolve(module); ok && program != nil {
			aliases = ExportedFromProgram(program, module)
		}
		l.cache[module] = aliases
	}
	target, ok := aliases[name]
	return target, ok
}

// ScopedLookup resolves alias references written in program, using its imports to canonicalize prefixes.
func ScopedLookup(program *ast.Program, canonical string, targets Lookup) Lookup {
	scope := newProgramScope(program, canonical)
	return func(name string) (string, bool) {
		if dot := strings.LastIndexByte(name, '.'); dot > 0 {
			prefix := name[:dot]
			if target, ok := scope.importedModule(prefix); ok {
				prefix = target
			}
			return targets(prefix + "." + name[dot+1:])
		}
		if target, ok := scope.fromImports[name]; ok {
			return targets(target)
		}
		return "", false
	}
}

// Canonicalizer captures a module's declarations and import aliases, including forward types.
func Canonicalizer(program *ast.Program, module string) func(*ast.TypeRef) *ast.TypeRef {
	scope := newProgramScope(program, module)
	return func(ref *ast.TypeRef) *ast.TypeRef { return scope.canonicalize(ref, 0) }
}

// TypeDeclarations reports which bare names program declares as a top-level class, interface or enum.
func TypeDeclarations(program *ast.Program) func(name string) bool {
	scope := newProgramScope(program, "")
	return func(name string) bool { return scope.declared[name] }
}

// Qualified uses resolved nominal identity without changing the diagnostic spelling.
func Qualified(ref *ast.TypeRef) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if out.CanonicalName != "" {
		out.Name = out.CanonicalName
	} else if out.ResolvedModule != "" {
		out.Name = out.ResolvedModule + "." + leafTypeName(out.Name)
	}
	out.Left = Qualified(ref.Left)
	out.Right = Qualified(ref.Right)
	if ref.Signature {
		return out.WithSignatureMapped(Qualified)
	}
	if len(ref.Arguments) > 0 {
		out.Arguments = make([]*ast.TypeRef, len(ref.Arguments))
		for i, arg := range ref.Arguments {
			out.Arguments[i] = Qualified(arg)
		}
	}
	return &out
}

// NameExpression spells a plain named alias target as the expression naming it, or false for a composite type.
func NameExpression(target *ast.TypeRef, at token.Token) (ast.Expression, bool) {
	if target == nil || target.Operator != "" || target.Signature || target.Nullable || target.ListAlias || len(target.Arguments) > 0 || target.Name == "" {
		return nil, false
	}
	parts := strings.Split(target.Name, ".")
	var expr ast.Expression = &ast.Identifier{Token: at, Value: parts[0]}
	for _, part := range parts[1:] {
		expr = &ast.SelectorExpression{Token: at, Object: expr, Name: &ast.Identifier{Token: at, Value: part}}
	}
	return expr, true
}
