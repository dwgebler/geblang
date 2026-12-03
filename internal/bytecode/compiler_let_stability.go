package bytecode

import (
	"reflect"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/token"
)

// letStability decides whether an untyped let keeps its initializer's type: the evaluator does not check writes to it.
type letStability struct {
	owner   map[*ast.DeclarationStatement]ast.Node
	regions map[ast.Node]*letRegion
}

type letRegion struct {
	writes   map[string][]letWrite
	bindings map[string][]letBinding
	// exempt holds top-level declaration names, which are the globals a scan-time lookup resolves.
	exempt map[*ast.Identifier]bool
	typed  map[*ast.Identifier]*ast.TypeRef
}

// letBinding is a name introduced inside a region; ref is its annotated type, nil when untyped.
type letBinding struct {
	tok token.Token
	ref *ast.TypeRef
}

// letWrite is one assignment to a name; value is nil when its type cannot be read from source.
type letWrite struct {
	value  ast.Expression
	incDec bool
}

var identifierPtrType = reflect.TypeOf((*ast.Identifier)(nil))

func (c *Compiler) letAnalysis() *letStability {
	if c.letStable != nil {
		return c.letStable
	}
	s := &letStability{owner: map[*ast.DeclarationStatement]ast.Node{}, regions: map[ast.Node]*letRegion{}}
	c.letStable = s
	if c.program == nil {
		return s
	}
	var functions []*ast.BlockStatement
	ast.Inspect(c.program, func(node any) {
		switch n := node.(type) {
		case *ast.DeclarationStatement:
			s.owner[n] = c.program
		case *ast.FunctionStatement:
			if n.Body != nil {
				functions = append(functions, n.Body)
			}
		case *ast.FunctionLiteral:
			if n.Body != nil {
				functions = append(functions, n.Body)
			}
		}
	})
	// Pre-order: an inner function's claim overrides its enclosing function's.
	for _, body := range functions {
		ast.Inspect(body, func(node any) {
			if decl, ok := node.(*ast.DeclarationStatement); ok {
				s.owner[decl] = body
			}
		})
	}
	return s
}

func (s *letStability) region(root ast.Node, program *ast.Program) *letRegion {
	if r, ok := s.regions[root]; ok {
		return r
	}
	r := &letRegion{writes: map[string][]letWrite{}, bindings: map[string][]letBinding{}, exempt: map[*ast.Identifier]bool{}, typed: map[*ast.Identifier]*ast.TypeRef{}}
	s.regions[root] = r
	if root == ast.Node(program) {
		for _, stmt := range program.Statements {
			if export, ok := stmt.(*ast.ExportStatement); ok {
				stmt = export.Statement
			}
			if name := topLevelName(stmt); name != nil {
				r.exempt[name] = true
			}
		}
	}
	ast.Inspect(root, func(node any) {
		visitWrites(node, func(name string, value ast.Expression, incDec bool) {
			r.writes[name] = append(r.writes[name], letWrite{value: value, incDec: incDec})
		})
		switch n := node.(type) {
		case *ast.DeclarationStatement:
			if n.Type != nil && n.Name != nil {
				r.typed[n.Name] = n.Type
			}
		case *ast.Parameter:
			if n.Type != nil && n.Name != nil && !n.Variadic {
				r.typed[n.Name] = n.Type
			}
		case *ast.ForStatement:
			if n.VarType != nil && n.VarName != nil && len(n.VarNames) <= 1 {
				r.typed[n.VarName] = n.VarType
			}
		}
		v := reflect.ValueOf(node)
		if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
			return
		}
		v = v.Elem()
		for i := 0; i < v.NumField(); i++ {
			f := v.Field(i)
			switch {
			case f.Type() == identifierPtrType:
				r.addBinding(f.Interface().(*ast.Identifier))
			case f.Kind() == reflect.Slice && f.Type().Elem() == identifierPtrType:
				for j := 0; j < f.Len(); j++ {
					r.addBinding(f.Index(j).Interface().(*ast.Identifier))
				}
			}
		}
	})
	return r
}

func (r *letRegion) addBinding(ident *ast.Identifier) {
	if ident == nil || r.exempt[ident] {
		return
	}
	r.bindings[ident.Value] = append(r.bindings[ident.Value], letBinding{tok: ident.Token, ref: r.typed[ident]})
}

func topLevelName(stmt ast.Statement) *ast.Identifier {
	switch s := stmt.(type) {
	case *ast.DeclarationStatement:
		return s.Name
	case *ast.FunctionStatement:
		return s.Name
	case *ast.ClassStatement:
		return s.Name
	case *ast.InterfaceStatement:
		return s.Name
	case *ast.EnumStatement:
		return s.Name
	case *ast.TypeAliasStatement:
		return s.Name
	}
	return nil
}

// visitWrites reports each plain-name write in node, the form clearUnprovenCallMasks also relies on.
func visitWrites(node any, write func(name string, value ast.Expression, incDec bool)) {
	switch n := node.(type) {
	case *ast.AssignmentExpression:
		if ident, ok := n.Left.(*ast.Identifier); ok {
			write(ident.Value, n.Value, false)
			return
		}
		markListTargets(n.Left, write)
	case *ast.DestructuringStatement:
		if !n.Define {
			for _, name := range n.Names {
				write(name.Value, nil, false)
			}
		}
	case *ast.PostfixExpression:
		if ident, ok := n.Left.(*ast.Identifier); ok && ast.IsIncrementOperator(n.Operator) {
			write(ident.Value, nil, true)
		}
	case *ast.PrefixExpression:
		if ident, ok := n.Right.(*ast.Identifier); ok && ast.IsIncrementOperator(n.Operator) {
			write(ident.Value, nil, true)
		}
	}
}

func markListTargets(target ast.Expression, write func(name string, value ast.Expression, incDec bool)) {
	switch t := target.(type) {
	case *ast.Identifier:
		write(t.Value, nil, false)
	case *ast.ListLiteral:
		for _, element := range t.Elements {
			markListTargets(element, write)
		}
	}
}

// letTypeStable reports whether every write to an untyped let keeps the type its declaration inferred.
func (c *Compiler) letTypeStable(stmt *ast.DeclarationStatement, typ string) bool {
	s := c.letAnalysis()
	root, ok := s.owner[stmt]
	if !ok {
		return false
	}
	global := c.inGlobalScope()
	r := s.region(root, c.program)
	name := stmt.Name.Value
	// later maps each name bound after the declaration to its annotated type, or "" when any such binding is untyped.
	later := map[string]string{}
	for ident, sites := range r.bindings {
		if ident == name {
			continue
		}
		for _, b := range sites {
			if !global && (b.tok.Line < stmt.Token.Line || (b.tok.Line == stmt.Token.Line && b.tok.Column <= stmt.Token.Column)) {
				continue
			}
			typ := ""
			if b.ref != nil {
				typ = c.bytecodeTypeName(b.ref)
			}
			if prev, seen := later[ident]; seen && prev != typ {
				typ = ""
			}
			later[ident] = typ
		}
	}
	for _, w := range r.writes[name] {
		if w.incDec {
			if !isNumericStatic(typ) {
				return false
			}
			continue
		}
		if w.value == nil || !c.letWriteKeepsType(w.value, typ, name, later) {
			return false
		}
	}
	return true
}

// letWriteKeepsType types value as at its write site: a name bound after the declaration takes its annotated type.
func (c *Compiler) letWriteKeepsType(value ast.Expression, typ, name string, later map[string]string) bool {
	overlay := map[string]binding{}
	ok := true
	ast.Inspect(value, func(node any) {
		ident, isIdent := node.(*ast.Identifier)
		if !isIdent || ident.Value == name {
			return
		}
		laterType, rebound := later[ident.Value]
		if !rebound {
			return
		}
		if laterType == "" {
			ok = false
			return
		}
		if outer, found := c.resolveName(ident.Value); found && outer.typ != laterType {
			ok = false
			return
		}
		overlay[ident.Value] = binding{kind: "local", typ: laterType}
	})
	if !ok {
		return false
	}
	if len(overlay) > 0 {
		c.scopes = append(c.scopes, overlay)
		defer c.popScope()
	}
	actual := c.provenStaticType(value)
	if actual == "" || actual == "null" || strings.HasPrefix(actual, "?") || strings.EqualFold(actual, "any") {
		return false
	}
	return c.staticTypeAssignable(typ, actual)
}
