package bytecode

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/token"
)

// letStability decides whether an untyped let keeps its initializer's type: the evaluator does not check writes to it.
type letStability struct {
	owner     map[*ast.DeclarationStatement]ast.Node
	regions   map[ast.Node]*letRegion
	written   map[string]bool
	functions []*ast.BlockStatement
}

type letRegion struct {
	writes   map[string][]letWrite
	bindings map[string][]letBinding
	// exempt holds top-level declaration names, which are the globals a scan-time lookup resolves.
	exempt map[*ast.Identifier]bool
	typed  map[*ast.Identifier]*ast.TypeRef
	decls  map[string]int
	dels   map[string]bool
	// typeParams holds the lowered type parameters declared inside the region, whose names mean nothing at the let itself.
	typeParams map[string]bool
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

func (c *Compiler) letAnalysis() *letStability {
	if c.letStable != nil {
		return c.letStable
	}
	s := &letStability{owner: map[*ast.DeclarationStatement]ast.Node{}, regions: map[ast.Node]*letRegion{}, written: map[string]bool{}}
	c.letStable = s
	if c.program == nil {
		return s
	}
	ast.Inspect(c.program, func(node any) {
		visitWrites(node, func(name string, _ ast.Expression, _ bool) {
			s.written[name] = true
		})
		switch n := node.(type) {
		case *ast.DeclarationStatement:
			s.owner[n] = c.program
		case *ast.FunctionStatement:
			if n.Body != nil {
				s.functions = append(s.functions, n.Body)
			}
		case *ast.FunctionLiteral:
			if n.Body != nil {
				s.functions = append(s.functions, n.Body)
			}
		}
	})
	return s
}

// root returns the region owning stmt; function claims are deferred because most lets are never written.
func (s *letStability) root(stmt *ast.DeclarationStatement) ast.Node {
	// Pre-order: an inner function's claim overrides its enclosing function's.
	for _, body := range s.functions {
		ast.Inspect(body, func(node any) {
			if decl, ok := node.(*ast.DeclarationStatement); ok {
				s.owner[decl] = body
			}
		})
	}
	s.functions = nil
	return s.owner[stmt]
}

func (s *letStability) region(root ast.Node, program *ast.Program) *letRegion {
	if r, ok := s.regions[root]; ok {
		return r
	}
	r := &letRegion{writes: map[string][]letWrite{}, bindings: map[string][]letBinding{}, exempt: map[*ast.Identifier]bool{}, typed: map[*ast.Identifier]*ast.TypeRef{}, decls: map[string]int{}, dels: map[string]bool{}, typeParams: map[string]bool{}}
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
			if n.Name != nil {
				r.decls[n.Name.Value]++
			}
			if n.Type != nil && n.Name != nil {
				r.typed[n.Name] = n.Type
			}
		case *ast.TypeParam:
			if n.Name != nil {
				r.typeParams[strings.ToLower(n.Name.Value)] = true
			}
		case *ast.DelStatement:
			if n.Target != nil {
				r.dels[n.Target.Value] = true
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
		identifierFields(node, r.addBinding)
	})
	return r
}

// identifierFields reports every *ast.Identifier field of node in declaration order; a guard test keeps it complete.
func identifierFields(node any, add func(*ast.Identifier)) {
	switch n := node.(type) {
	case *ast.Parameter:
		add(n.Name)
	case *ast.ImportStatement:
		add(n.Alias)
	case *ast.FromImportName:
		add(n.Name)
		add(n.Alias)
	case *ast.TypeAliasStatement:
		add(n.Name)
	case *ast.DeclarationStatement:
		add(n.Name)
	case *ast.DestructuringStatement:
		for _, name := range n.Names {
			add(name)
		}
	case *ast.DelStatement:
		add(n.Target)
	case *ast.WithStatement:
		add(n.Name)
	case *ast.ForStatement:
		add(n.VarName)
		for _, name := range n.VarNames {
			add(name)
		}
	case *ast.TypeParam:
		add(n.Name)
	case *ast.FunctionStatement:
		add(n.Name)
	case *ast.ClassStatement:
		add(n.Name)
	case *ast.Decorator:
		add(n.Name)
	case *ast.InterfaceStatement:
		add(n.Name)
	case *ast.FunctionSignature:
		add(n.Name)
	case *ast.CatchClause:
		add(n.Name)
	case *ast.EnumVariantDef:
		add(n.Name)
	case *ast.EnumStatement:
		add(n.Name)
	case *ast.EnumPayloadParam:
		add(n.Name)
	case *ast.EnumVariantPattern:
		add(n.Enum)
		add(n.Variant)
	case *ast.MatchCase:
		add(n.Name)
	case *ast.ListPatternBinding:
		add(n.Name)
	case *ast.SelectorExpression:
		add(n.Name)
	case *ast.CallArgument:
		add(n.Name)
	case *ast.ComprehensionFor:
		add(n.VarName)
		for _, name := range n.VarNames {
			add(name)
		}
	}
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
	if _, ok := s.owner[stmt]; !ok {
		return false
	}
	name := stmt.Name.Value
	if !s.written[name] {
		return true
	}
	global := c.inGlobalScope()
	r := s.region(s.root(stmt), c.program)
	writes := r.writes[name]
	if len(writes) == 0 {
		return true
	}
	refs := map[string]bool{}
	for _, w := range writes {
		if w.value != nil {
			ast.Inspect(w.value, func(node any) {
				if ident, ok := node.(*ast.Identifier); ok {
					refs[ident.Value] = true
				}
			})
		}
	}
	// later maps each referenced name bound after the declaration to its annotated type, or "" when any such binding is untyped.
	later := map[string]string{}
	for ident := range refs {
		if ident == name {
			continue
		}
		for _, b := range r.bindings[ident] {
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
	for _, w := range writes {
		if w.incDec {
			if !isNumericStatic(typ) {
				return false
			}
			continue
		}
		if w.value == nil || !c.letWriteKeepsType(w.value, typ, name, later, r.typeParams) {
			return false
		}
	}
	return true
}

// letWriteKeepsType types value as at its write site: a name bound after the declaration takes its annotated type.
func (c *Compiler) letWriteKeepsType(value ast.Expression, typ, name string, later map[string]string, nested map[string]bool) bool {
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
	if actual == "" || actual == "null" || strings.HasPrefix(actual, "?") || strings.EqualFold(actual, "any") || mentionsTypeName(actual, nested) {
		return false
	}
	return c.staticTypeProven(typ, actual)
}

// letExactClass names the local class a declaration is constructed from when the binding is never rebound, so its runtime class is exactly that class.
func (c *Compiler) letExactClass(stmt *ast.DeclarationStatement) string {
	call, ok := stmt.Value.(*ast.CallExpression)
	if !ok || stmt.Name == nil || len(call.TypeArguments) > 0 {
		return ""
	}
	// any- and interface-typed receivers stay dynamically dispatched.
	if stmt.Type != nil {
		if _, isClass := c.strictLocalClass(stmt.Type.Name); !isClass || stmt.Type.Operator != "" || stmt.Type.Nullable {
			return ""
		}
	}
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok || c.expressionStaticType(call) != ident.Value {
		return ""
	}
	if _, ok := c.classes[strings.ToLower(ident.Value)]; !ok {
		return ""
	}
	s := c.letAnalysis()
	if _, ok := s.owner[stmt]; !ok {
		return ""
	}
	r := s.region(s.root(stmt), c.program)
	name := stmt.Name.Value
	if len(r.writes[name]) > 0 || r.decls[name] != 1 || r.dels[name] {
		return ""
	}
	return ident.Value
}
