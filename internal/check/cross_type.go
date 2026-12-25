package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/typealias"
)

// checkCrossModuleTypes flags a module-qualified type annotation
// `m.Nope` where `m` is a resolved import but `Nope` is not in its
// export set. It walks every type-bearing position and bails (stays
// silent) on any uncertainty: an unknown alias, an unresolvable module,
// Membership uses the export set, exported type aliases and declared types, so a
// function name in type position is tolerated rather than flagged.
func checkCrossModuleTypes(file string, program *ast.Program, opts Options) []Diagnostic {
	aliases := collectImportAliases(program)
	for name := range collectDeclaredNames(program) {
		delete(aliases, name)
	}
	if len(aliases) == 0 {
		return nil
	}
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	qualifiers := make(map[string]importAlias, len(aliases))
	for _, alias := range aliases {
		qualifiers[alias.types] = alias
	}
	c := &crossTypeCollector{aliases: qualifiers, opts: opts, cache: cache}
	(&astVisitor{typeRef: func(ref *ast.TypeRef) { collectTypeRef(ref, c.visit) }}).program(program)
	return diagsWithFile(c.diags, file)
}

type crossTypeCollector struct {
	aliases map[string]importAlias
	opts    Options
	cache   *ModuleCache
	diags   []Diagnostic
}

func (c *crossTypeCollector) visit(ref *ast.TypeRef) {
	if ref == nil || ref.Name == "" {
		return
	}
	dot := strings.LastIndex(ref.Name, ".")
	if dot <= 0 || dot == len(ref.Name)-1 {
		return
	}
	aliasName := ref.Name[:dot]
	member := ref.Name[dot+1:]
	alias, ok := c.aliases[aliasName]
	if !ok {
		return
	}
	exports, ok := resolveExportSet(alias.canonical, alias.native, c.opts, c.cache)
	if !ok {
		return
	}
	if _, exists := exports[member]; exists {
		return
	}
	if c.exportsTypeAlias(alias, member) || c.declaresType(alias, member) {
		return
	}
	c.diags = append(c.diags, Diagnostic{
		Line:   ref.Token.Line,
		Column: ref.Token.Column,
		// An unknown qualified type is uninhabitable at runtime: no value
		// matches it, so every call that exercises the annotation is
		// rejected on both backends. Same epistemic status as the
		// unknown-member (P1) and unknown-method (P2) checks, so error.
		Severity: SeverityError,
		Rule:     "type",
		Message:  fmt.Sprintf("%s has no exported type %s", alias.canonical, member),
	})
}

func (c *crossTypeCollector) exportsTypeAlias(alias importAlias, member string) bool {
	_, ok := c.typeAliasNames(alias)[member]
	return ok
}

// The runtimes accept unexported classes, interfaces and enums as qualified types.
func (c *crossTypeCollector) declaresType(alias importAlias, member string) bool {
	program := c.moduleProgram(alias)
	if program == nil {
		return false
	}
	for _, stmt := range program.Statements {
		var name *ast.Identifier
		switch s := stmt.(type) {
		case *ast.ClassStatement:
			name = s.Name
		case *ast.InterfaceStatement:
			name = s.Name
		case *ast.EnumStatement:
			name = s.Name
		}
		if name != nil && name.Value == member {
			return true
		}
	}
	return false
}

func (c *crossTypeCollector) typeAliasNames(alias importAlias) map[string]string {
	program := c.moduleProgram(alias)
	if program == nil {
		return nil
	}
	return typealias.ExportedFromProgram(program, alias.canonical)
}

func (c *crossTypeCollector) moduleProgram(alias importAlias) *ast.Program {
	if c.opts.Resolver == nil {
		return nil
	}
	path, err := c.opts.Resolver.Resolve(alias.canonical)
	if err != nil {
		return nil
	}
	program, _, err := c.cache.load(path)
	if err != nil {
		return nil
	}
	return program
}

// collectTypeRef recursively visits a TypeRef and its generic arguments,
// list-alias element, and union/intersection operands.
func collectTypeRef(ref *ast.TypeRef, fn func(*ast.TypeRef)) {
	if ref == nil {
		return
	}
	if ref.Operator != "" {
		collectTypeRef(ref.Left, fn)
		collectTypeRef(ref.Right, fn)
		return
	}
	fn(ref)
	for _, arg := range ref.NestedTypes() {
		collectTypeRef(arg, fn)
	}
}
