package lsp

import (
	"reflect"
	"unicode/utf8"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/token"
)

// span is an inclusive source region in 0-based LSP coordinates.
type span struct {
	startLine, startCol int
	endLine, endCol     int
}

func (s span) contains(line, col int) bool {
	if line < s.startLine || (line == s.startLine && col < s.startCol) {
		return false
	}
	return line < s.endLine || (line == s.endLine && col <= s.endCol)
}

func (s span) startsAfter(o span) bool {
	return s.startLine > o.startLine || (s.startLine == o.startLine && s.startCol > o.startCol)
}

type localBinding struct {
	function      bool
	renameBlocked bool
	name          string
	typ           *ast.TypeRef
	line, col     int
	scope         span
	// hoisted bindings are visible before their own position (comprehension variables).
	hoisted bool
	member  bool
	nested  *ast.FunctionStatement
}

type bindingContext struct {
	initializing string
	scope        span
	inClass      bool
}

type bindingCollector struct {
	bindings  []localBinding
	ambiguous map[string]bool
}

var tokenType = reflect.TypeOf(token.Token{})

var fileSpan = span{endLine: int(^uint(0) >> 1)}

func localDefinition(source string, line, char int, word, qualifier string) (Range, bool) {
	best := resolveLocal(source, line, char, word, qualifier)
	if best == nil {
		return Range{}, false
	}
	text := splitLine(source, best.line)
	col := tokenColumn(text, best.col)
	return Range{
		Start: Position{Line: best.line, Character: col},
		End:   Position{Line: best.line, Character: col + utf16Offset(best.name, len(best.name))},
	}, true
}

func resolveLocal(source string, line, char int, word, qualifier string) *localBinding {
	if qualifier != "" && qualifier != "this" {
		return nil
	}
	prog := parser.New(lexer.New(source)).ParseProgram()
	c := &bindingCollector{}
	c.walk(reflect.ValueOf(prog), bindingContext{scope: fileSpan})
	return resolveLocalBinding(c.bindings, line, runeColumn(splitLine(source, line), char), word, qualifier)
}

// nestedFunctionHover shows the signature of the block-local function a name resolves to.
func nestedFunctionHover(source string, line, char int, word string) string {
	best := resolveLocal(source, line, char, word, "")
	if best == nil || best.nested == nil {
		return ""
	}
	return "```geblang\n" + buildFuncDetail(best.nested) + "\n```"
}

func resolveLocalBinding(bindings []localBinding, line, char int, word, qualifier string) *localBinding {
	var best *localBinding
	for i := range bindings {
		b := &bindings[i]
		if b.name == word && b.line == line && b.col == char {
			return b
		}
		if b.name != word || b.member != (qualifier == "this") || !b.scope.contains(line, char) {
			continue
		}
		before := b.line < line || (b.line == line && b.col <= char)
		if !b.hoisted && !b.member && !before {
			continue
		}
		if best == nil || b.scope.startsAfter(best.scope) || (!best.scope.startsAfter(b.scope) && before) {
			best = b
		}
	}
	return best
}

func (c *bindingCollector) bind(id *ast.Identifier, scope span, hoisted, member bool) {
	if id == nil || id.Value == "" || id.Value == "_" || id.Token.Line == 0 {
		return
	}
	c.bindings = append(c.bindings, localBinding{
		name:    id.Value,
		line:    id.Token.Line - 1,
		col:     id.Token.Column - 1,
		scope:   scope,
		hoisted: hoisted,
		member:  member,
	})
}

func (c *bindingCollector) bindTyped(id *ast.Identifier, typ *ast.TypeRef, scope span, member bool) {
	before := len(c.bindings)
	c.bind(id, scope, false, member)
	if len(c.bindings) > before {
		c.bindings[before].typ = typ
	}
}

func (c *bindingCollector) bindParameters(params []ast.Parameter, scope span) {
	for _, p := range params {
		before := len(c.bindings)
		c.bindTyped(p.Name, p.Type, scope, false)
		if len(c.bindings) > before {
			c.bindings[before].renameBlocked = true
		}
	}
}

func (c *bindingCollector) walk(v reflect.Value, ctx bindingContext) {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return
		}
		if v.Kind() == reflect.Pointer && v.Elem().Kind() == reflect.Struct && v.CanInterface() {
			ctx = c.enter(v.Interface(), ctx)
		}
		c.walk(v.Elem(), ctx)
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			c.walk(v.Index(i), ctx)
		}
	case reflect.Struct:
		if v.Type() == tokenType {
			return
		}
		if v.CanInterface() {
			ctx = c.enter(v.Interface(), ctx)
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				child := ctx
				if declaration, ok := v.Interface().(ast.DeclarationStatement); ok && declaration.Name != nil && v.Type().Field(i).Name == "Value" {
					child.initializing = declaration.Name.Value
				}
				c.walk(v.Field(i), child)
			}
		}
	}
}

// enter records the bindings a node introduces and returns the context for its children.
func (c *bindingCollector) enter(node any, ctx bindingContext) bindingContext {
	switch n := node.(type) {
	case *ast.Identifier:
		if ctx.initializing != "" && n.Value == ctx.initializing {
			if c.ambiguous == nil {
				c.ambiguous = map[string]bool{}
			}
			c.ambiguous[n.Value] = true
		}
	case *ast.BlockStatement:
		ctx.scope = nodeSpan(n)
	case *ast.ClassStatement:
		before := len(c.bindings)
		c.bind(n.Name, ctx.scope, true, false)
		if len(c.bindings) > before {
			c.bindings[before].renameBlocked = true
		}
		ctx.scope = nodeSpan(n)
		ctx.inClass = true
	case *ast.DeclarationStatement:
		c.bindTyped(n.Name, n.Type, ctx.scope, ctx.inClass)
	case *ast.DestructuringStatement:
		for _, name := range n.Names {
			c.bind(name, ctx.scope, false, false)
		}
	case *ast.FunctionStatement:
		before := len(c.bindings)
		c.bind(n.Name, ctx.scope, true, ctx.inClass)
		if len(c.bindings) > before {
			c.bindings[before].function = true
			if !ctx.inClass && ctx.scope != fileSpan {
				c.bindings[before].nested = n
			}
		}
		ctx = bindingContext{scope: nodeSpan(n), initializing: ctx.initializing}
		c.bindParameters(n.Parameters, ctx.scope)
	case *ast.FunctionLiteral:
		ctx = bindingContext{scope: nodeSpan(n), initializing: ctx.initializing}
		c.bindParameters(n.Parameters, ctx.scope)
	case *ast.ForStatement:
		ctx.scope = nodeSpan(n)
		c.bindTyped(n.VarName, n.VarType, ctx.scope, false)
		for _, name := range n.VarNames {
			c.bind(name, ctx.scope, false, false)
		}
	case *ast.WithStatement:
		ctx.scope = nodeSpan(n)
		c.bind(n.Name, ctx.scope, false, false)
	case ast.CatchClause:
		if n.Body != nil {
			scope := nodeSpan(n.Body)
			if n.Name != nil && n.Name.Token.Line > 0 {
				scope.startLine, scope.startCol = n.Name.Token.Line-1, n.Name.Token.Column-1
			}
			c.bindTyped(n.Name, n.Type, scope, false)
		}
	case ast.MatchCase:
		ctx.scope = nodeSpan(n)
		c.bindTyped(n.Name, n.Type, ctx.scope, false)
		if n.EnumVariant != nil {
			for _, p := range n.EnumVariant.Params {
				c.bind(p.Name, ctx.scope, false, false)
			}
		}
		if n.ListPattern != nil {
			for _, b := range n.ListPattern.Bindings {
				c.bind(b.Name, ctx.scope, false, false)
			}
		}
	case *ast.ListComprehension:
		ctx.scope = nodeSpan(n)
	case *ast.SetComprehension:
		ctx.scope = nodeSpan(n)
	case *ast.DictComprehension:
		ctx.scope = nodeSpan(n)
	case *ast.GeneratorComprehension:
		ctx.scope = nodeSpan(n)
	case *ast.ComprehensionFor:
		c.bind(n.VarName, ctx.scope, true, false)
		for _, name := range n.VarNames {
			c.bind(name, ctx.scope, true, false)
		}
	}
	return ctx
}

// nodeSpan covers every token reachable from node.
func nodeSpan(node any) span {
	s := span{startLine: -1}
	growSpan(reflect.ValueOf(node), &s)
	if s.startLine < 0 {
		return span{}
	}
	return s
}

func growSpan(v reflect.Value, s *span) {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !v.IsNil() {
			growSpan(v.Elem(), s)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			growSpan(v.Index(i), s)
		}
	case reflect.Struct:
		if v.Type() == tokenType {
			tok := v.Interface().(token.Token)
			if tok.Line == 0 {
				return
			}
			line, col := tok.Line-1, tok.Column-1
			end := col + utf8.RuneCountInString(tok.Literal)
			if s.startLine < 0 || line < s.startLine || (line == s.startLine && col < s.startCol) {
				s.startLine, s.startCol = line, col
			}
			if line > s.endLine || (line == s.endLine && end > s.endCol) {
				s.endLine, s.endCol = line, end
			}
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				growSpan(v.Field(i), s)
			}
		}
	}
}
