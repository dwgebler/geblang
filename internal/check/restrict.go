package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/token"
)

const restrictedRule = "restricted"

// restrictDiagnostics reports the imports and direct calls in program that policy denies at run time.
func restrictDiagnostics(file string, program *ast.Program, opts Options) []Diagnostic {
	policy := opts.Restriction
	if policy == nil {
		return nil
	}
	if strings.HasSuffix(file, "_test.gb") {
		policy = policy.ForTests()
	}
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	c := &restrictCollector{file: file, policy: policy, cache: cache, seen: map[string]error{}, modules: map[string]string{}, members: map[string][2]string{}}
	if opts.Resolver != nil {
		c.resolver = following(program, opts.Resolver, cache)
	}
	ast.Inspect(program, func(node any) {
		switch stmt := node.(type) {
		case *ast.ImportStatement:
			if canonical := joinPath(stmt.Path); c.allowed(canonical, stmt.Token) {
				c.bindModule(stmt.ModuleName(), canonical)
			}
		case *ast.FromImportStatement:
			if canonical := joinPath(stmt.Path); c.allowed(canonical, stmt.Token) {
				c.bindMembers(canonical, stmt.Names)
			}
		}
	})
	for name := range collectDeclaredNames(program) {
		delete(c.modules, name)
		delete(c.members, name)
	}
	ast.Inspect(program, func(node any) {
		if call, ok := node.(*ast.CallExpression); ok {
			c.call(call)
		}
	})
	return c.diags
}

type restrictCollector struct {
	file     string
	policy   *native.Restriction
	resolver *modules.Resolver
	cache    *ModuleCache
	seen     map[string]error
	// An empty module marks a name with two meanings.
	modules map[string]string
	members map[string][2]string
	diags   []Diagnostic
}

func (c *restrictCollector) report(tok token.Token, err error) {
	c.diags = append(c.diags, Diagnostic{File: c.file, Line: tok.Line, Column: tok.Column, Severity: SeverityError, Rule: restrictedRule, Message: err.Error()})
}

func (c *restrictCollector) allowed(canonical string, tok token.Token) bool {
	if err := c.importError(absPath(c.file), canonical); err != nil {
		c.report(tok, err)
		return false
	}
	return true
}

func (c *restrictCollector) bindModule(alias, canonical string) {
	if !c.isNative(absPath(c.file), canonical) {
		canonical = ""
	}
	if earlier, bound := c.modules[alias]; bound && earlier != canonical {
		canonical = ""
	}
	c.modules[alias] = canonical
}

func (c *restrictCollector) bindMembers(canonical string, names []ast.FromImportName) {
	if !c.isNative(absPath(c.file), canonical) {
		canonical = ""
	}
	for _, item := range names {
		if item.Name == nil {
			continue
		}
		member := [2]string{canonical, item.Name.Value}
		if earlier, bound := c.members[item.Local()]; bound && earlier != member {
			member = [2]string{}
		}
		c.members[item.Local()] = member
	}
}

func (c *restrictCollector) call(call *ast.CallExpression) {
	module, name := "", ""
	var tok token.Token
	switch callee := call.Callee.(type) {
	case *ast.SelectorExpression:
		object, ok := callee.Object.(*ast.Identifier)
		if !ok || callee.Name == nil {
			return
		}
		module, name, tok = c.modules[object.Value], callee.Name.Value, object.Token
	case *ast.Identifier:
		member := c.members[callee.Value]
		module, name, tok = member[0], member[1], callee.Token
	}
	if module == "" {
		return
	}
	if err := c.policy.CheckMember(module, name); err != nil {
		c.report(tok, err)
	}
}

// source is the file canonical loads when from imports it, or "" for a native module.
func (c *restrictCollector) source(from, canonical string) string {
	if c.resolver == nil {
		return ""
	}
	path, err := c.resolver.Chosen(canonical)
	if err != nil || absPath(path) == from {
		return ""
	}
	return absPath(path)
}

func (c *restrictCollector) isNative(from, canonical string) bool {
	return IsNativeImport(canonical) && c.source(from, canonical) == ""
}

// importError is why importing canonical fails: it is denied, or a module it imports at the top level is.
func (c *restrictCollector) importError(from, canonical string) error {
	path := c.source(from, canonical)
	if path == "" {
		if IsNativeImport(canonical) {
			return c.policy.CheckModule(canonical)
		}
		return nil
	}
	if err, done := c.seen[path]; done {
		return err
	}
	c.seen[path] = nil
	program, _, err := c.cache.load(path)
	if err != nil {
		return nil
	}
	for _, stmt := range program.Statements {
		names, _ := importPath(stmt)
		if len(names) == 0 {
			continue
		}
		if err := c.importError(path, joinPath(names)); err != nil {
			if !strings.Contains(err.Error(), " (imported by ") {
				err = fmt.Errorf("%w (imported by %s)", err, canonical)
			}
			c.seen[path] = err
			return err
		}
	}
	return nil
}
