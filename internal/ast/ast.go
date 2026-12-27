package ast

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"

	"geblang/internal/token"
)

type Node interface {
	TokenLiteral() string
	String() string
}

type Statement interface {
	Node
	statementNode()
}

type Expression interface {
	Node
	expressionNode()
}

type Program struct {
	Statements []Statement
	// CaseVariantTypes marks a parsed program that writes a built-in type name in another letter case.
	CaseVariantTypes bool
	// GenericNames holds the lower-case names of a parsed program's type parameters, NestedImports its imports inside bodies; Parsed marks both complete.
	GenericNames  map[string]bool
	NestedImports []Statement
	Parsed        bool
	// MergedModule names the module a same-module test program was merged with after its `module` declarations were stripped.
	MergedModule string
	// HiddenAliases holds the import aliases that never qualify a type name, because each is also another module's path or names two modules.
	HiddenAliases map[string]bool
	// AliasesDecided is set once HiddenAliases is final; HiddenSpelled once types written through one spell their module path.
	AliasesDecided, HiddenSpelled bool
	// RenamedAliases maps each type alias renamed for a type parameter that hides it to the name the source gives it.
	RenamedAliases map[string]string
	// ParamsApart gives each type parameter that shares its name with a type of the file a name of its own; nil until decided.
	ParamsApart map[string]string
}

// TypeParameterNames returns the lower-case names of every type parameter declared in the program.
func (p *Program) TypeParameterNames() map[string]bool {
	if p.Parsed {
		return p.GenericNames
	}
	names := map[string]bool{}
	Inspect(p, func(node any) {
		if param, ok := node.(*TypeParam); ok && param.Name != nil {
			names[strings.ToLower(param.Name.Value)] = true
		}
	})
	return names
}

// Imports returns the program's import statements at top level, then those inside bodies.
func (p *Program) Imports() (top, nested []Statement) {
	for _, stmt := range p.Statements {
		if isImport(stmt) {
			top = append(top, stmt)
		}
	}
	if p.Parsed {
		return top, p.NestedImports
	}
	Inspect(p, func(node any) {
		if stmt, ok := node.(Statement); ok && isImport(stmt) && !slices.Contains(top, stmt) {
			nested = append(nested, stmt)
		}
	})
	return top, nested
}

func isImport(stmt Statement) bool {
	switch stmt.(type) {
	case *ImportStatement, *FromImportStatement:
		return true
	}
	return false
}

// WrittenNames spells the renamed type aliases in message as the source does.
func (p *Program) WrittenNames(message string) string {
	if p != nil {
		for name, written := range p.RenamedAliases {
			message = strings.ReplaceAll(message, name, written)
		}
	}
	return message
}

// DeclaredModule returns the program's `module X;` name, or "" for a script.
func (p *Program) DeclaredModule() string {
	for _, stmt := range p.Statements {
		if decl, ok := stmt.(*ModuleStatement); ok {
			return strings.Join(decl.Path, ".")
		}
	}
	return ""
}

// SourceModule is the module the program's declarations belong to: its declared or merged module, or "" for a script.
func (p *Program) SourceModule() string {
	if name := p.DeclaredModule(); name != "" {
		return name
	}
	return p.MergedModule
}

func (p *Program) TokenLiteral() string {
	if len(p.Statements) == 0 {
		return ""
	}
	return p.Statements[0].TokenLiteral()
}

func (p *Program) String() string {
	var out strings.Builder
	for _, stmt := range p.Statements {
		out.WriteString(stmt.String())
	}
	return out.String()
}

type TypeRef struct {
	Token     token.Token
	Name      string
	Nullable  bool
	Arguments []*TypeRef
	ListAlias bool
	// ArrayForm marks a list<T> written as a further `[]` on T, so it renders as written.
	ArrayForm bool
	Left      *TypeRef
	Operator  string
	Right     *TypeRef
	// ResolvedModule is the canonical module a qualified name's prefix imports.
	ResolvedModule string
	// CanonicalName keeps nominal identity separate from the source spelling used in diagnostics.
	CanonicalName string
	// Supertypes records resolved nominal ancestry for collection type comparisons.
	Supertypes []*TypeRef
	// LooseArguments marks an interface supertype whose Inferred (unbound) arguments match any argument.
	LooseArguments bool
	// Inferred marks an arrow parameter written without a type; it reads as any until inference fills it in.
	Inferred bool
	// Signature marks a callable type written with a parameter list, such as func(int): bool.
	Signature bool
	Params    []*TypeRef
	// ParamNames keeps the optional names as written, for the formatter; they carry no type meaning.
	ParamNames []string
	Return     *TypeRef
	// Written is the source spelling of a Name that desugaring changed.
	Written string
}

// GeneratorElementType is T in a generator<T> or iterable<T> annotation, or nil when yields are unchecked.
func GeneratorElementType(t *TypeRef) *TypeRef {
	if t == nil || t.Operator != "" || len(t.Arguments) != 1 {
		return nil
	}
	if !strings.EqualFold(t.Name, "generator") && !strings.EqualFold(t.Name, "iterable") {
		return nil
	}
	elem := t.Arguments[0]
	if elem == nil || (elem.Operator == "" && strings.EqualFold(elem.Name, "any")) {
		return nil
	}
	return elem
}

// ListForm returns `T[]` as `list<T>`, keeping T's own type arguments; other refs are returned unchanged.
func (t *TypeRef) ListForm() *TypeRef {
	if t == nil || !t.ListAlias || t.Operator != "" {
		return t
	}
	elem := *t
	elem.ListAlias, elem.Nullable = false, false
	return &TypeRef{Token: t.Token, Name: "list", Nullable: t.Nullable, Arguments: []*TypeRef{&elem}}
}

// ModuleTyped is a case name as a type: spelled with the module its prefix imports.
func (t *TypeRef) ModuleTyped() *TypeRef {
	dot := strings.LastIndexByte(t.Name, '.')
	if t.ResolvedModule == "" || dot < 0 {
		return t
	}
	out := *t
	out.Name = t.ResolvedModule + t.Name[dot:]
	return &out
}

func (t *TypeRef) SignatureTypes() []*TypeRef {
	if t == nil || !t.Signature {
		return nil
	}
	if t.Return == nil {
		return t.Params
	}
	return append(append([]*TypeRef(nil), t.Params...), t.Return)
}

// Clone returns a deep copy of t.
func (t *TypeRef) Clone() *TypeRef {
	if t == nil {
		return nil
	}
	out := *t
	if len(t.Arguments) > 0 {
		out.Arguments = make([]*TypeRef, len(t.Arguments))
		for i, arg := range t.Arguments {
			out.Arguments[i] = arg.Clone()
		}
	}
	out.Left, out.Right = t.Left.Clone(), t.Right.Clone()
	if t.Signature {
		out.Params = make([]*TypeRef, len(t.Params))
		for i, p := range t.Params {
			out.Params[i] = p.Clone()
		}
		out.ParamNames = append([]string(nil), t.ParamNames...)
		out.Return = t.Return.Clone()
	}
	return &out
}

// NestedTypes returns t's type arguments followed by its signature parameter and return types.
func (t *TypeRef) NestedTypes() []*TypeRef {
	if t == nil {
		return nil
	}
	if !t.Signature {
		return t.Arguments
	}
	return append(append([]*TypeRef(nil), t.Arguments...), t.SignatureTypes()...)
}

// WithSignatureMapped returns t with fn applied to its signature parameter and return types; t itself when nothing changes.
func (t *TypeRef) WithSignatureMapped(fn func(*TypeRef) *TypeRef) *TypeRef {
	if t == nil || !t.Signature {
		return t
	}
	changed := false
	params := make([]*TypeRef, len(t.Params))
	for i, p := range t.Params {
		params[i] = fn(p)
		changed = changed || params[i] != p
	}
	ret := t.Return
	if ret != nil {
		ret = fn(ret)
		changed = changed || ret != t.Return
	}
	if !changed {
		return t
	}
	out := *t
	out.Params, out.Return = params, ret
	return &out
}

func (t *TypeRef) NullableFormIf(nullable bool) *TypeRef {
	if !nullable {
		return t
	}
	return t.NullableForm()
}

// NullableForm returns a copy of t that also accepts null; a union or intersection carries the `?` on each member.
func (t *TypeRef) NullableForm() *TypeRef {
	if t == nil {
		return nil
	}
	out := *t
	if t.Operator == "" {
		out.Nullable = out.Nullable || out.Name != "null"
		return &out
	}
	out.Nullable = false
	out.Left, out.Right = t.Left.NullableForm(), t.Right.NullableForm()
	return &out
}

// String renders the canonical form: a signature type is spelled func and drops parameter names.
func (t *TypeRef) String() string {
	return t.render(false)
}

// WrittenString is String with every renamed type alias spelled as the source does.
func (t *TypeRef) WrittenString() string {
	text := t.String()
	Inspect(t, func(node any) {
		if ref, ok := node.(*TypeRef); ok && ref.Written != "" {
			text = strings.ReplaceAll(text, ref.Name, ref.Written)
		}
	})
	return text
}

// Source renders the type as written, keeping a signature's alias spelling and parameter names.
func (t *TypeRef) Source() string {
	return t.render(true)
}

func (t *TypeRef) render(source bool) string {
	if t == nil {
		return ""
	}
	if t.Operator != "" {
		if t.Nullable {
			return t.NullableForm().render(source)
		}
		operands := t.FlattenOperands()
		parts := make([]string, len(operands))
		for i, operand := range operands {
			if operand.GroupedIn(t.Operator, i == len(operands)-1) {
				parts[i] = "(" + operand.render(source) + ")"
			} else {
				parts[i] = operand.render(source)
			}
		}
		return strings.Join(parts, " "+t.Operator+" ")
	}
	if t.ArrayForm && len(t.Arguments) == 1 {
		if t.Nullable {
			return "?" + t.Arguments[0].renderGrouped(source) + "[]"
		}
		return t.Arguments[0].renderGrouped(source) + "[]"
	}
	if t.Signature && t.Return != nil && t.ListAlias {
		return t.ListForm().render(source)
	}
	var out strings.Builder
	if t.Nullable {
		out.WriteByte('?')
	}
	if t.Signature {
		t.renderSignature(&out, source)
		if t.ListAlias {
			out.WriteString("[]")
		}
		return out.String()
	}
	out.WriteString(t.Name)
	if len(t.Arguments) > 0 {
		args := make([]string, 0, len(t.Arguments))
		for _, arg := range t.Arguments {
			args = append(args, arg.render(source))
		}
		out.WriteString("<")
		out.WriteString(strings.Join(args, ", "))
		out.WriteString(">")
	}
	if t.ListAlias {
		out.WriteString("[]")
	}
	return out.String()
}

// NeedsGroup reports whether t must be parenthesized before more type text: a union, or a signature whose return type would absorb it.
func (t *TypeRef) NeedsGroup() bool {
	return t != nil && (t.Operator != "" || t.absorbsFollowing())
}

// GroupedIn reports whether t, as an operand of an op chain, must be parenthesized; `&` binds tighter than `|`.
func (t *TypeRef) GroupedIn(op string, final bool) bool {
	return t != nil && ((t.Operator == "|" && op == "&") || (!final && t.absorbsFollowing()))
}

func (t *TypeRef) absorbsFollowing() bool {
	if t.Operator != "" {
		operands := t.FlattenOperands()
		return operands[len(operands)-1].absorbsFollowing()
	}
	return t.Signature && t.Return != nil && !t.ListAlias
}

// FlattenOperands lists the operands of t's operator chain, looking through nested uses of the same operator.
func (t *TypeRef) FlattenOperands() []*TypeRef {
	var out []*TypeRef
	var walk func(*TypeRef)
	walk = func(node *TypeRef) {
		if node.Operator == t.Operator {
			if node.Nullable {
				node = node.NullableForm()
			}
			walk(node.Left)
			walk(node.Right)
			return
		}
		out = append(out, node)
	}
	walk(t)
	return out
}

func (t *TypeRef) renderGrouped(source bool) string {
	if t.NeedsGroup() {
		return "(" + t.render(source) + ")"
	}
	return t.render(source)
}

func (t *TypeRef) renderSignature(out *strings.Builder, source bool) {
	if source {
		out.WriteString(t.Name)
	} else {
		out.WriteString("func")
	}
	out.WriteByte('(')
	for i, param := range t.Params {
		if i > 0 {
			out.WriteString(", ")
		}
		out.WriteString(param.render(source))
		if source && i < len(t.ParamNames) && t.ParamNames[i] != "" {
			out.WriteByte(' ')
			out.WriteString(t.ParamNames[i])
		}
	}
	out.WriteByte(')')
	if t.Return != nil {
		out.WriteString(": ")
		out.WriteString(t.Return.render(source))
	}
}

type Parameter struct {
	Name       *Identifier
	Type       *TypeRef
	Default    Expression
	Variadic   bool
	Const      bool
	Decorators []Decorator
}

func (p Parameter) String() string {
	parts := []string{}
	if p.Const {
		parts = append(parts, "const")
	}
	if p.Type != nil {
		parts = append(parts, p.Type.String())
	}
	if p.Variadic {
		parts = append(parts, "...")
	}
	if p.Name != nil {
		parts = append(parts, p.Name.String())
	}
	out := strings.Join(parts, " ")
	if p.Default != nil {
		out += " = " + p.Default.String()
	}
	return out
}

type SpreadExpression struct {
	Token token.Token
	Value Expression
}

func (*SpreadExpression) expressionNode()        {}
func (s *SpreadExpression) TokenLiteral() string { return s.Token.Literal }
func (s *SpreadExpression) String() string       { return "..." + s.Value.String() }

type BlockStatement struct {
	Token      token.Token
	End        token.Token // the closing brace, so the formatter can measure a block's true end line
	Statements []Statement

	scopeOnce  sync.Once
	needsScope bool

	functionsOnce sync.Once
	functions     []string

	parentOnce  sync.Once
	callsParent bool
}

// CallsParent reports whether the block calls parent() itself, outside nested functions and classes.
func (s *BlockStatement) CallsParent() bool {
	if s == nil {
		return false
	}
	s.parentOnce.Do(func() {
		Walk(s, func(node any) bool {
			switch node := node.(type) {
			case *FunctionLiteral, *FunctionStatement, *ClassStatement:
				return false
			case *CallExpression:
				s.callsParent = s.callsParent || node.IsParentCall()
			}
			return !s.callsParent
		})
	})
	return s.callsParent
}

// FunctionNames lists the distinct names of the functions declared directly in the block, in source order.
func (s *BlockStatement) FunctionNames() []string {
	s.functionsOnce.Do(func() {
		for _, stmt := range s.Statements {
			fn, ok := stmt.(*FunctionStatement)
			if ok && !fn.Static && fn.Name != nil && !slices.Contains(s.functions, fn.Name.Value) {
				s.functions = append(s.functions, fn.Name.Value)
			}
		}
	})
	return s.functions
}

// DeclaresBindings reports whether any statement in the block can
// introduce a binding directly into the block's own scope. Blocks that
// cannot declare anything run in the enclosing scope, skipping an
// environment allocation; lookups and assignments behave identically
// because an empty scope contributes nothing to the chain. The
// statement set errs conservative: anything that might Define is
// included.
func (s *BlockStatement) DeclaresBindings() bool {
	s.scopeOnce.Do(func() {
		for _, stmt := range s.Statements {
			if statementDeclaresBindings(stmt) {
				s.needsScope = true
				return
			}
		}
	})
	return s.needsScope
}

func statementDeclaresBindings(stmt Statement) bool {
	switch t := stmt.(type) {
	case *DeclarationStatement, *DestructuringStatement, *FunctionStatement,
		*ClassStatement, *InterfaceStatement, *EnumStatement,
		*ImportStatement, *FromImportStatement, *WithStatement,
		*MatchStatement, *SelectStatement:
		return true
	case *ExportStatement:
		return statementDeclaresBindings(t.Statement)
	default:
		return false
	}
}

func (*BlockStatement) statementNode()         {}
func (s *BlockStatement) TokenLiteral() string { return s.Token.Literal }
func (s *BlockStatement) String() string {
	var out strings.Builder
	out.WriteString("{")
	for _, stmt := range s.Statements {
		out.WriteString(stmt.String())
	}
	out.WriteString("}")
	return out.String()
}

type ModuleStatement struct {
	Token token.Token
	Path  []string
}

func (*ModuleStatement) statementNode()         {}
func (s *ModuleStatement) TokenLiteral() string { return s.Token.Literal }
func (s *ModuleStatement) String() string       { return "module " + strings.Join(s.Path, ".") + ";" }

// ReservedModuleNamespace is the top-level namespace reserved for built-in
// modules. `import geblang.X` resolves canonically to the built-in X; a user
// module may not live under this namespace.
const ReservedModuleNamespace = "geblang"

// NormalizeReservedImportPath strips a leading `geblang.` prefix, returning the
// bare path and whether the prefix was present (forceBuiltin). `import
// geblang.io` becomes path ["io"] with forceBuiltin true, so downstream
// resolution treats it as the built-in.
func NormalizeReservedImportPath(path []string) ([]string, bool) {
	if len(path) >= 2 && path[0] == ReservedModuleNamespace {
		return append([]string(nil), path[1:]...), true
	}
	return path, false
}

type ImportStatement struct {
	Token        token.Token
	Path         []string
	Alias        *Identifier
	ForceBuiltin bool
	// TypesSpelled marks an import whose alias no longer qualifies type names; see Program.HiddenAliases.
	TypesSpelled bool
}

func (*ImportStatement) statementNode()         {}
func (s *ImportStatement) TokenLiteral() string { return s.Token.Literal }
func (s *ImportStatement) ModuleName() string {
	if s.Alias != nil {
		return s.Alias.Value
	}
	if len(s.Path) == 0 {
		return ""
	}
	return s.Path[len(s.Path)-1]
}

// TypeQualifier is the prefix that names this import's module in a type: the alias, or the module path once types are spelled out.
func (s *ImportStatement) TypeQualifier() string {
	if s.TypesSpelled {
		return strings.Join(s.Path, ".")
	}
	return s.ModuleName()
}

func (s *ImportStatement) String() string {
	out := "import " + strings.Join(s.Path, ".")
	if s.Alias != nil {
		out += " as " + s.Alias.String()
	}
	return out + ";"
}

type FromImportName struct {
	Name  *Identifier
	Alias *Identifier
}

func (n FromImportName) Local() string {
	if n.Alias != nil {
		return n.Alias.Value
	}
	if n.Name != nil {
		return n.Name.Value
	}
	return ""
}

type FromImportStatement struct {
	Token        token.Token
	Path         []string
	Names        []FromImportName
	ForceBuiltin bool
}

func (*FromImportStatement) statementNode()         {}
func (s *FromImportStatement) TokenLiteral() string { return s.Token.Literal }
func (s *FromImportStatement) String() string {
	out := "from " + strings.Join(s.Path, ".") + " import "
	parts := make([]string, 0, len(s.Names))
	for _, n := range s.Names {
		piece := ""
		if n.Name != nil {
			piece = n.Name.String()
		}
		if n.Alias != nil {
			piece += " as " + n.Alias.String()
		}
		parts = append(parts, piece)
	}
	return out + strings.Join(parts, ", ") + ";"
}

type ExportStatement struct {
	Token     token.Token
	Statement Statement
}

func (*ExportStatement) statementNode()         {}
func (s *ExportStatement) TokenLiteral() string { return s.Token.Literal }
func (s *ExportStatement) String() string       { return "export " + s.Statement.String() }

type InitStatement struct {
	Token token.Token
	Body  *BlockStatement
	// AutoMain marks the synthetic init that runs an entry module's exported main after all other top-level code.
	AutoMain bool
}

func (*InitStatement) statementNode()         {}
func (s *InitStatement) TokenLiteral() string { return s.Token.Literal }
func (s *InitStatement) String() string       { return "init " + s.Body.String() }

type TypeAliasStatement struct {
	Token token.Token
	Name  *Identifier
	Type  *TypeRef
	// ExportOnly marks an exported alias whose name means a type parameter somewhere in the file; the file itself uses a renamed copy.
	ExportOnly bool
}

func (*TypeAliasStatement) statementNode()         {}
func (s *TypeAliasStatement) TokenLiteral() string { return s.Token.Literal }
func (s *TypeAliasStatement) String() string {
	return "type " + s.Name.String() + " = " + s.Type.String() + ";"
}

type DeclarationStatement struct {
	Token  token.Token
	Kind   string
	Type   *TypeRef
	Name   *Identifier
	Assign token.Token // the `=`, when there is a value
	// ImplicitLet marks `static int x` written without `let`.
	ImplicitLet bool
	Value       Expression
	Doc         string
	// Decorators applies only to declarations that live inside a
	// class body (`@Assert.email string x;`). It is metadata only -
	// pure annotations consulted by reflection, never executed
	// automatically on field access or assignment. Empty for
	// declarations outside a class.
	Decorators []Decorator
}

func (*DeclarationStatement) statementNode()         {}
func (s *DeclarationStatement) TokenLiteral() string { return s.Token.Literal }
func (s *DeclarationStatement) String() string {
	parts := []string{}
	if s.Kind != "" {
		parts = append(parts, s.Kind)
	}
	if s.Type != nil {
		parts = append(parts, s.Type.String())
	}
	if s.Name != nil {
		parts = append(parts, s.Name.String())
	}
	out := strings.Join(parts, " ")
	if s.Value != nil {
		out += " = " + s.Value.String()
	}
	return out + ";"
}

type DestructuringStatement struct {
	Token  token.Token
	Names  []*Identifier
	Keys   []string // for dict pattern: keys to extract (parallel to Names)
	IsList bool     // true = list pattern [a,b], false = dict pattern {a,b}
	Define bool     // true for let destructuring, false for assignment
	Const  bool     // true for const destructuring
	Bare   bool     // true when written without brackets (`let a, b = ...`)
	Value  Expression
}

func (*DestructuringStatement) statementNode()         {}
func (s *DestructuringStatement) TokenLiteral() string { return s.Token.Literal }
func (s *DestructuringStatement) String() string {
	names := make([]string, len(s.Names))
	for i, n := range s.Names {
		names[i] = n.Value
	}
	joined := strings.Join(names, ", ")
	prefix := ""
	if s.Const {
		prefix = "const "
	} else if s.Define {
		prefix = "let "
	}
	if s.IsList {
		return prefix + "[" + joined + "] = " + s.Value.String() + ";"
	}
	return prefix + "{" + joined + "} = " + s.Value.String() + ";"
}

type ExpressionStatement struct {
	Token      token.Token
	Expression Expression
}

func (*ExpressionStatement) statementNode()         {}
func (s *ExpressionStatement) TokenLiteral() string { return s.Token.Literal }
func (s *ExpressionStatement) String() string {
	if s.Expression == nil {
		return ";"
	}
	return s.Expression.String() + ";"
}

type ReturnStatement struct {
	Token token.Token
	Value Expression
}

func (*ReturnStatement) statementNode()         {}
func (s *ReturnStatement) TokenLiteral() string { return s.Token.Literal }
func (s *ReturnStatement) String() string {
	if s.Value == nil {
		return "return;"
	}
	return "return " + s.Value.String() + ";"
}

type YieldStatement struct {
	Token token.Token
	Value Expression
}

func (*YieldStatement) statementNode()         {}
func (s *YieldStatement) TokenLiteral() string { return s.Token.Literal }
func (s *YieldStatement) String() string {
	if s.Value == nil {
		return "yield;"
	}
	return "yield " + s.Value.String() + ";"
}

type SimpleStatement struct {
	Token token.Token
	Kind  string
	Value Expression
}

func (*SimpleStatement) statementNode()         {}
func (s *SimpleStatement) TokenLiteral() string { return s.Token.Literal }
func (s *SimpleStatement) String() string {
	if s.Value == nil {
		return s.Kind + ";"
	}
	return s.Kind + " " + s.Value.String() + ";"
}

type IfStatement struct {
	Token       token.Token
	Condition   Expression
	Consequence *BlockStatement
	ElseIfs     []ElseIfClause
	Alternative *BlockStatement
}

type ElseIfClause struct {
	Condition Expression
	Body      *BlockStatement
}

func (*IfStatement) statementNode()         {}
func (s *IfStatement) TokenLiteral() string { return s.Token.Literal }
func (s *IfStatement) String() string {
	return "if (" + s.Condition.String() + ") " + s.Consequence.String()
}

type WhileStatement struct {
	Token     token.Token
	Condition Expression
	Body      *BlockStatement
}

func (*WhileStatement) statementNode()         {}
func (s *WhileStatement) TokenLiteral() string { return s.Token.Literal }
func (s *WhileStatement) String() string {
	return "while (" + s.Condition.String() + ") " + s.Body.String()
}

// DelStatement represents `del x;` - a binding terminator that
// invokes the destructor of the value bound to `x` (if its class
// declares one) and removes the binding from the current scope.
// Subsequent references to `x` in the same control-flow path are
// rejected by the semantic analyzer. Only identifiers are
// supported in 1.0; `del a.b` / `del a[i]` are parse errors.
type DelStatement struct {
	Token  token.Token
	Target *Identifier
}

func (*DelStatement) statementNode()         {}
func (s *DelStatement) TokenLiteral() string { return s.Token.Literal }
func (s *DelStatement) String() string {
	if s.Target == nil {
		return "del"
	}
	return "del " + s.Target.String()
}

// WithStatement represents `with (expr) { ... }` or
// `with (name = expr) { ... }`. At block exit (normal completion,
// exception, return, break, or continue) the runtime invokes the
// bound value's `__exit__()` magic method when present, otherwise
// the destructor (`~ClassName()`) of the value's class. The
// optional `__enter__()` magic method's return value is what gets
// bound to Name when present.
type WithStatement struct {
	Token token.Token
	Name  *Identifier
	Value Expression
	Body  *BlockStatement
}

func (*WithStatement) statementNode()         {}
func (s *WithStatement) TokenLiteral() string { return s.Token.Literal }
func (s *WithStatement) String() string {
	bind := ""
	if s.Name != nil {
		bind = s.Name.String() + " = "
	}
	return "with (" + bind + s.Value.String() + ") " + s.Body.String()
}

type ForStatement struct {
	Token     token.Token
	Init      Statement
	Condition Expression
	Update    Statement
	VarType   *TypeRef
	VarName   *Identifier
	VarNames  []*Identifier
	Iterable  Expression
	Step      Expression
	Body      *BlockStatement
	// Comprehension marks a loop lowered from a comprehension clause.
	Comprehension bool
}

func (*ForStatement) statementNode()         {}
func (s *ForStatement) TokenLiteral() string { return s.Token.Literal }
func (s *ForStatement) String() string       { return "for (...) " + s.Body.String() }

type TypeParam struct {
	Name       *Identifier
	Constraint *TypeRef
}

type FunctionStatement struct {
	Token      token.Token
	Async      bool
	Static     bool
	Doc        string
	Decorators []Decorator
	Name       *Identifier
	Generics   []*TypeParam
	Parameters []Parameter
	ReturnType *TypeRef
	Body       *BlockStatement
}

func (*FunctionStatement) statementNode()         {}
func (s *FunctionStatement) TokenLiteral() string { return s.Token.Literal }
func (s *FunctionStatement) String() string {
	prefix := "func "
	if s.Async {
		prefix = "async " + prefix
	}
	if s.Static {
		prefix = "static " + prefix
	}
	return prefix + s.Name.String() + "(...) " + s.Body.String()
}

type ClassStatement struct {
	Token      token.Token
	Doc        string
	Decorators []Decorator
	Name       *Identifier
	Generics   []*TypeParam
	Extends    *TypeRef
	Implements []*TypeRef
	Members    []Statement
	End        token.Token // closing brace
	// Destructor is the optional `func ~ClassName()` declaration.
	// Stored alongside Members so the executor can invoke it
	// specifically at instance cleanup (with-block exit, for now).
	Destructor *FunctionStatement
	// FieldDecorators[i] is the slice of decorators that prefixed
	// the i-th *DeclarationStatement* in Members. Stored on the
	// parent so reflection over fields can surface the per-field
	// metadata without touching the DeclarationStatement node
	// type (which is reused for top-level variable declarations
	// too).
	FieldDecorators map[string][]Decorator
	// DataclassDesugared guards the @dataclass member synthesis so it runs once
	// even when the same AST is both compiled and evaluated (parity tests).
	DataclassDesugared bool
}

func (*ClassStatement) statementNode()         {}
func (s *ClassStatement) TokenLiteral() string { return s.Token.Literal }
func (s *ClassStatement) String() string       { return "class " + s.Name.String() + " {...}" }

// DestructorNext returns the first member declared after the destructor, or nil when the destructor is absent or last.
func (s *ClassStatement) DestructorNext() Statement {
	if s.Destructor == nil {
		return nil
	}
	at := s.Destructor.Token
	for _, member := range s.Members {
		var tok token.Token
		switch m := member.(type) {
		case *FunctionStatement:
			tok = m.Token
		case *DeclarationStatement:
			tok = m.Token
		default:
			continue
		}
		if tok.Line > at.Line || (tok.Line == at.Line && tok.Column > at.Column) {
			return member
		}
	}
	return nil
}

type Decorator struct {
	Token     token.Token
	Name      *Identifier
	Arguments []CallArgument
}

type InterfaceStatement struct {
	Token    token.Token
	Doc      string
	Name     *Identifier
	Generics []*TypeParam
	Parents  []*TypeRef
	Methods  []*FunctionSignature
	Defaults []*FunctionStatement
	Fields   []*DeclarationStatement
	End      token.Token // closing brace
}

func (*InterfaceStatement) statementNode()         {}
func (s *InterfaceStatement) TokenLiteral() string { return s.Token.Literal }
func (s *InterfaceStatement) String() string       { return "interface " + s.Name.String() + " {...}" }

type FunctionSignature struct {
	Token      token.Token
	Doc        string
	Name       *Identifier
	Generics   []*TypeParam
	Parameters []Parameter
	ReturnType *TypeRef
}

type TryStatement struct {
	Token   token.Token
	Body    *BlockStatement
	Catches []CatchClause
	Finally *BlockStatement
}

type CatchClause struct {
	Type *TypeRef
	Name *Identifier
	Body *BlockStatement
}

func (*TryStatement) statementNode()         {}
func (s *TryStatement) TokenLiteral() string { return s.Token.Literal }
func (s *TryStatement) String() string       { return "try " + s.Body.String() }

type EnumVariantDef struct {
	Name         *Identifier
	FieldTypes   []*TypeRef
	Assign       token.Token // the `=` before a backing value
	BackingValue Expression
}

type EnumStatement struct {
	Token       token.Token
	Doc         string
	Name        *Identifier
	BackingType *TypeRef
	Variants    []EnumVariantDef
	Implements  []*TypeRef
	Methods     []*FunctionStatement
	End         token.Token // closing brace
}

func (*EnumStatement) statementNode()         {}
func (s *EnumStatement) TokenLiteral() string { return s.Token.Literal }
func (s *EnumStatement) String() string       { return "enum " + s.Name.String() + " {...}" }

type EnumPayloadParam struct {
	Type *TypeRef
	Name *Identifier
}

type EnumVariantPattern struct {
	Token   token.Token
	Enum    *Identifier
	Variant *Identifier
	Params  []EnumPayloadParam
}

type MatchCase struct {
	Token       token.Token
	Pattern     Expression
	Type        *TypeRef
	Name        *Identifier
	Guard       Expression
	Body        *BlockStatement
	Value       Expression
	Default     bool
	EnumVariant *EnumVariantPattern
	ListPattern *ListPatternMatch
	// Alternates carries additional or-pattern alternates. The case
	// matches if Pattern OR any Alternate matches; Guard then applies
	// to the whole disjunction. Restricted to bindless patterns:
	// literals, enum variants without payload, and bare types. Empty
	// when the case has no `|` alternation.
	Alternates []Expression
	Arrow      token.Token // the `=>` of an arrow-form case
}

// ListPatternMatch describes a list-shape match pattern such as
// `case [int x, int y] => ...`. Bindings are positional; each may
// declare an optional type guard and a name to bind into the case
// scope. The name "_" suppresses binding (wildcard slot).
type ListPatternMatch struct {
	Token    token.Token
	Bindings []ListPatternBinding
}

type ListPatternBinding struct {
	Type    *TypeRef    // optional element type guard
	Name    *Identifier // binder name; "_" means "don't bind"
	Literal Expression  // literal element matched by equality; nil for binders
}

type MatchStatement struct {
	Token token.Token
	Expr  Expression
	Cases []MatchCase
	End   token.Token // closing brace
}

func (*MatchStatement) statementNode()         {}
func (s *MatchStatement) TokenLiteral() string { return "match" }
func (s *MatchStatement) String() string       { return "match (" + s.Expr.String() + ") {...}" }

// SelectStatement waits on multiple channel operations and runs the
// case whose op fires first. Cases are recv-with-binding,
// recv-discard, or send. A Default body fires when no case is ready.
type SelectStatement struct {
	Token   token.Token
	Cases   []SelectCase
	Default *BlockStatement
}

type SelectCase struct {
	Kind    string // "recv" or "send"
	Channel Expression
	Binding string
	Value   Expression
	Body    *BlockStatement
	Token   token.Token
}

func (*SelectStatement) statementNode()         {}
func (s *SelectStatement) TokenLiteral() string { return "select" }
func (s *SelectStatement) String() string       { return "select {...}" }

type Identifier struct {
	Token token.Token
	Value string
	// TypeParam is the source name of a value that reads a type parameter hiding a type of the same name; Value then names nothing.
	TypeParam string
}

func (*Identifier) expressionNode()        {}
func (e *Identifier) TokenLiteral() string { return e.Token.Literal }
func (e *Identifier) String() string       { return e.ParamName() }

// ParamName is the name to look a type parameter up by.
func (e *Identifier) ParamName() string {
	if e.TypeParam != "" {
		return e.TypeParam
	}
	return e.Value
}

type Literal struct {
	Token token.Token
	Value any
}

func (*Literal) expressionNode()        {}
func (e *Literal) TokenLiteral() string { return e.Token.Literal }
func (e *Literal) String() string       { return e.Token.Literal }

// PrecomputedValue wraps an already-evaluated runtime value (held as any to avoid an ast->runtime import) so a frozen deferred call re-evaluates to what it captured at registration time.
type PrecomputedValue struct {
	Token token.Token
	Value any
	// Source is the expression text the value replaced, for diagnostics.
	Source string
	// IntegerLiteral marks a value written as an integer literal, which may still widen.
	IntegerLiteral bool
}

func (*PrecomputedValue) expressionNode()        {}
func (e *PrecomputedValue) TokenLiteral() string { return e.Token.Literal }
func (e *PrecomputedValue) String() string {
	if e.Source != "" {
		return e.Source
	}
	return "<precomputed>"
}

type StringLiteral struct {
	Token  token.Token
	Value  string
	Raw    string
	Quote  byte
	Triple bool
	// Segment marks literal text between interpolations, as opposed to a string literal written inside ${...}.
	Segment bool
}

func (*StringLiteral) expressionNode()        {}
func (e *StringLiteral) TokenLiteral() string { return e.Token.Literal }
func (e *StringLiteral) String() string {
	quote := e.Quote
	if quote == 0 {
		quote = '"'
	}
	if e.Triple {
		return strings.Repeat(string(quote), 3) + e.Raw + strings.Repeat(string(quote), 3)
	}
	return string(quote) + e.Raw + string(quote)
}

// EmbeddedLiteral is an embed(...) call folded to a constant by internal/embedfold; never parser-produced.
type EmbeddedLiteral struct {
	Token   token.Token
	Path    string
	Binary  bool
	Content []byte
}

func (*EmbeddedLiteral) expressionNode()        {}
func (e *EmbeddedLiteral) TokenLiteral() string { return e.Token.Literal }
func (e *EmbeddedLiteral) String() string {
	if e.Binary {
		return "embed(" + strconv.Quote(e.Path) + ", {binary: true})"
	}
	return "embed(" + strconv.Quote(e.Path) + ")"
}

type InterpolatedString struct {
	Token token.Token
	Parts []Expression // mix of *StringLiteral (literal segments) and arbitrary expressions
}

// FormattedInterpolation wraps an interpolation expression that carries
// a Python-style format spec, e.g. `${x:.2f}` or `${n:>5}`. The Spec
// string is the raw text between `:` and `}` inside `${...}`.
type FormattedInterpolation struct {
	Token token.Token
	Value Expression
	Spec  string
}

func (*FormattedInterpolation) expressionNode()        {}
func (e *FormattedInterpolation) TokenLiteral() string { return e.Token.Literal }
func (e *FormattedInterpolation) String() string       { return "${" + e.Value.String() + ":" + e.Spec + "}" }

func (*InterpolatedString) expressionNode()        {}
func (e *InterpolatedString) TokenLiteral() string { return e.Token.Literal }
func (e *InterpolatedString) String() string {
	var sb strings.Builder
	sb.WriteRune('"')
	for _, p := range e.Parts {
		if sl, ok := p.(*StringLiteral); ok {
			sb.WriteString(sl.Raw)
		} else {
			sb.WriteString("${")
			sb.WriteString(p.String())
			sb.WriteString("}")
		}
	}
	sb.WriteRune('"')
	return sb.String()
}

type IntegerLiteral struct {
	Token token.Token
	Value string

	parseOnce sync.Once
	parsed    *big.Int
	parseErr  error
}

func (*IntegerLiteral) expressionNode()        {}
func (e *IntegerLiteral) TokenLiteral() string { return e.Token.Literal }
func (e *IntegerLiteral) String() string       { return e.Token.Literal }

// ParsedValue parses Value once and caches the result; the returned
// big.Int is shared across evaluations and must not be mutated.
func (e *IntegerLiteral) ParsedValue() (*big.Int, error) {
	e.parseOnce.Do(func() {
		e.parsed, e.parseErr = ParseIntLiteral(e.Value)
	})
	return e.parsed, e.parseErr
}

// ParseIntLiteral parses an integer literal body (underscore separators,
// 0b/0o/0x prefixes) into a big.Int.
func ParseIntLiteral(lit string) (*big.Int, error) {
	digits := lit
	if strings.ContainsRune(digits, '_') {
		digits = strings.ReplaceAll(digits, "_", "")
	}
	base := 10
	if len(digits) > 2 && digits[0] == '0' {
		switch digits[1] {
		case 'b', 'B':
			base = 2
			digits = digits[2:]
		case 'o', 'O':
			base = 8
			digits = digits[2:]
		case 'x', 'X':
			base = 16
			digits = digits[2:]
		}
	}
	if digits == "" {
		return nil, fmt.Errorf("invalid integer literal %q", lit)
	}
	value, ok := new(big.Int).SetString(digits, base)
	if !ok {
		return nil, fmt.Errorf("invalid integer literal %q", lit)
	}
	return value, nil
}

type DecimalLiteral struct {
	Token token.Token
	Value string

	parseOnce sync.Once
	parsed    *big.Rat
	parseErr  error
}

func (*DecimalLiteral) expressionNode()        {}
func (e *DecimalLiteral) TokenLiteral() string { return e.Token.Literal }
func (e *DecimalLiteral) String() string       { return e.Token.Literal }

// ParsedValue parses Value once and caches the result; the returned
// big.Rat is shared across evaluations and must not be mutated.
func (e *DecimalLiteral) ParsedValue() (*big.Rat, error) {
	e.parseOnce.Do(func() {
		e.parsed, e.parseErr = ParseDecimalLiteral(e.Value)
	})
	return e.parsed, e.parseErr
}

// MaxDecimalExponent bounds the exponent so text cannot force a 10^N bignum.
const MaxDecimalExponent = 10000

// ParseDecimalLiteral parses a decimal literal body (underscore
// separators) into a big.Rat.
func ParseDecimalLiteral(lit string) (*big.Rat, error) {
	digits := lit
	if strings.ContainsRune(digits, '_') {
		digits = strings.ReplaceAll(digits, "_", "")
	}
	if !plainDecimal(digits) {
		return nil, fmt.Errorf("invalid decimal literal %q", lit)
	}
	if strings.ContainsAny(digits, "eE") {
		mantissa, exponentText, _ := strings.Cut(strings.ReplaceAll(digits, "E", "e"), "e")
		value, ok := new(big.Rat).SetString(mantissa)
		if !ok {
			return nil, fmt.Errorf("invalid decimal literal %q", lit)
		}
		exponent, err := strconv.Atoi(exponentText)
		if err != nil {
			return nil, fmt.Errorf("invalid decimal literal %q", lit)
		}
		if absInt(exponent) > MaxDecimalExponent {
			return nil, fmt.Errorf("decimal exponent %d out of range (limit %d)", exponent, MaxDecimalExponent)
		}
		scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(absInt(exponent))), nil)
		if exponent >= 0 {
			return value.Mul(value, new(big.Rat).SetInt(scale)), nil
		}
		return value.Quo(value, new(big.Rat).SetInt(scale)), nil
	}
	value, ok := new(big.Rat).SetString(digits)
	if !ok {
		return nil, fmt.Errorf("invalid decimal literal %q", lit)
	}
	return value, nil
}

// plainDecimal accepts [+-]digits[.digits][e[+-]digits], with either side of the point optional but not both.
func plainDecimal(text string) bool {
	i := 0
	if i < len(text) && (text[i] == '+' || text[i] == '-') {
		i++
	}
	whole := countDigits(text[i:])
	i += whole
	fraction := 0
	if i < len(text) && text[i] == '.' {
		i++
		fraction = countDigits(text[i:])
		i += fraction
	}
	if whole == 0 && fraction == 0 {
		return false
	}
	if i < len(text) && (text[i] == 'e' || text[i] == 'E') {
		i++
		if i < len(text) && (text[i] == '+' || text[i] == '-') {
			i++
		}
		exponent := countDigits(text[i:])
		if exponent == 0 {
			return false
		}
		i += exponent
	}
	return i == len(text)
}

func countDigits(text string) int {
	n := 0
	for n < len(text) && text[n] >= '0' && text[n] <= '9' {
		n++
	}
	return n
}

// DecimalExponent returns the e-exponent of plain decimal text, or 0 when it has none or it does not fit an int.
func DecimalExponent(text string) int {
	cut := strings.IndexAny(text, "eE")
	if cut < 0 {
		return 0
	}
	exponent, err := strconv.Atoi(strings.ReplaceAll(text[cut+1:], "_", ""))
	if err != nil {
		return 0
	}
	return exponent
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

type FloatLiteral struct {
	Token token.Token
	Value string

	parseOnce sync.Once
	parsed    float64
	parseErr  error
}

func (*FloatLiteral) expressionNode()        {}
func (e *FloatLiteral) TokenLiteral() string { return e.Token.Literal }
func (e *FloatLiteral) String() string       { return e.Token.Literal }

// ParsedValue parses the literal (trailing 'f' marker, underscore
// separators) once and caches the float64.
func (e *FloatLiteral) ParsedValue() (float64, error) {
	e.parseOnce.Do(func() {
		stripped := strings.ReplaceAll(e.Value[:len(e.Value)-1], "_", "")
		v, err := strconv.ParseFloat(stripped, 64)
		if err != nil {
			e.parseErr = fmt.Errorf("invalid float literal %q", e.Value)
			return
		}
		e.parsed = v
	})
	return e.parsed, e.parseErr
}

type PrefixExpression struct {
	Token         token.Token
	Operator      string
	Right         Expression
	Parenthesized bool
}

func (*PrefixExpression) expressionNode()        {}
func (e *PrefixExpression) TokenLiteral() string { return e.Token.Literal }
func (e *PrefixExpression) String() string       { return "(" + e.Operator + e.Right.String() + ")" }

type PostfixExpression struct {
	Token    token.Token
	Left     Expression
	Operator string
}

func (*PostfixExpression) expressionNode()        {}
func (e *PostfixExpression) TokenLiteral() string { return e.Token.Literal }
func (e *PostfixExpression) String() string       { return "(" + e.Left.String() + e.Operator + ")" }

type InfixExpression struct {
	Token    token.Token
	Left     Expression
	Operator string
	Right    Expression
	// RightType carries the parsed TypeRef for `instanceof` (Right holds
	// its stringified form) so annotation validators can see it.
	RightType     *TypeRef
	Parenthesized bool
}

func (*InfixExpression) expressionNode()        {}
func (e *InfixExpression) TokenLiteral() string { return e.Token.Literal }
func (e *InfixExpression) String() string {
	return "(" + e.Left.String() + " " + e.Operator + " " + e.Right.String() + ")"
}

type AssignmentExpression struct {
	Token token.Token
	Left  Expression
	Value Expression
}

func (*AssignmentExpression) expressionNode()        {}
func (e *AssignmentExpression) TokenLiteral() string { return e.Token.Literal }
func (e *AssignmentExpression) String() string {
	return e.Left.String() + " = " + e.Value.String()
}

type SelectorExpression struct {
	Token    token.Token
	Object   Expression
	Name     *Identifier
	Optional bool
	// Parenthesized is set when the parser sees a literal `(obj.x)`
	// group enclosing this selector. At call time `(obj.x)(args)`
	// invokes the value of obj.x rather than dispatching as a
	// method call on obj. Without parens `obj.x(args)` keeps its
	// usual method-call interpretation.
	Parenthesized bool
}

func (*SelectorExpression) expressionNode()        {}
func (e *SelectorExpression) TokenLiteral() string { return e.Token.Literal }
func (e *SelectorExpression) String() string {
	if e.Optional {
		return e.Object.String() + "?." + e.Name.String()
	}
	return e.Object.String() + "." + e.Name.String()
}

type CallArgument struct {
	Name   *Identifier
	Value  Expression
	Spread bool
	Hole   bool // true when Value is a bare _ partial-application placeholder
}

type CallExpression struct {
	Token token.Token
	// TypeArguments are the explicit generic type arguments written between
	// the callee and the argument list, e.g. `Box<int>(...)` or
	// `assertIs<string>("hi")`. nil when no explicit `<...>` clause is
	// present (the call may still be a call to a generic function/class -
	// inference fills in the bindings).
	TypeArguments []*TypeRef
	Callee        Expression
	Arguments     []CallArgument
	End           token.Token // closing paren, so the formatter can measure a multi-line call's end line
	// InDestructor marks a parent() call written in a destructor, which runs the parent's destructor.
	InDestructor bool
	// NativeScope is set only on synthetic calls a VM worker makes for a request; it owns the handles the native opens.
	NativeScope any
	// NativeHost is the VM making a synthetic native call, so callbacks the native runs re-enter on it.
	NativeHost any
}

// IsParentCall reports a call of the form parent(...).
func (s *CallExpression) IsParentCall() bool {
	ident, ok := s.Callee.(*Identifier)
	return ok && ident.Value == "parent"
}

func (*CallExpression) expressionNode()        {}
func (e *CallExpression) TokenLiteral() string { return e.Token.Literal }
func (e *CallExpression) String() string {
	args := make([]string, 0, len(e.Arguments))
	for _, arg := range e.Arguments {
		if arg.Name != nil {
			args = append(args, arg.Name.String()+": "+arg.Value.String())
		} else {
			args = append(args, arg.Value.String())
		}
	}
	typeArgs := ""
	if len(e.TypeArguments) > 0 {
		parts := make([]string, 0, len(e.TypeArguments))
		for _, t := range e.TypeArguments {
			parts = append(parts, t.String())
		}
		typeArgs = "<" + strings.Join(parts, ", ") + ">"
	}
	return e.Callee.String() + typeArgs + "(" + strings.Join(args, ", ") + ")"
}

type IndexExpression struct {
	Token token.Token
	Left  Expression
	Index Expression
}

func (*IndexExpression) expressionNode()        {}
func (e *IndexExpression) TokenLiteral() string { return e.Token.Literal }
func (e *IndexExpression) String() string       { return e.Left.String() + "[" + e.Index.String() + "]" }

type ListLiteral struct {
	Token    token.Token
	Elements []Expression
	// Bare marks the bracket-less multi-value form (`return a, b`) so the
	// formatter preserves it; semantics match `[a, b]`.
	Bare bool
	End  token.Token // closing bracket, for the formatter's end-line measurement
}

func (*ListLiteral) expressionNode()        {}
func (e *ListLiteral) TokenLiteral() string { return e.Token.Literal }
func (e *ListLiteral) String() string {
	parts := make([]string, 0, len(e.Elements))
	for _, el := range e.Elements {
		parts = append(parts, el.String())
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

type DictEntry struct {
	Key    Expression
	Value  Expression
	Spread bool
}

// SpreadLine is the line a spread entry's faults report, or fallback when the source has no position.
func (d DictEntry) SpreadLine(fallback int) int {
	if line := LeadingToken(d.Value).Line; line > 0 {
		return line
	}
	return fallback
}

type DictLiteral struct {
	Token   token.Token
	Entries []DictEntry
	End     token.Token // closing brace, for the formatter's end-line measurement
}

func (*DictLiteral) expressionNode()        {}
func (e *DictLiteral) TokenLiteral() string { return e.Token.Literal }
func (e *DictLiteral) String() string       { return "{...}" }

type SetLiteral struct {
	Token    token.Token
	Elements []Expression
	End      token.Token // closing brace, for the formatter's end-line measurement
}

func (*SetLiteral) expressionNode()        {}
func (e *SetLiteral) TokenLiteral() string { return e.Token.Literal }
func (e *SetLiteral) String() string {
	parts := make([]string, 0, len(e.Elements))
	for _, el := range e.Elements {
		parts = append(parts, el.String())
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// ComprehensionClause is implemented by ComprehensionFor and
// ComprehensionIf so the list of clauses can mix the two forms.
type ComprehensionClause interface {
	comprehensionClause()
}

// ComprehensionFor is a `for [type] name [, name] in iterable` clause
// in a comprehension. Mirrors the for-in form of ForStatement.
type ComprehensionFor struct {
	Token    token.Token
	VarType  *TypeRef
	VarName  *Identifier
	VarNames []*Identifier
	Iterable Expression
}

func (*ComprehensionFor) comprehensionClause() {}

// ComprehensionIf is an `if cond` filter inside a comprehension.
// Multiple `if` clauses chain as logical AND.
type ComprehensionIf struct {
	Token  token.Token
	Filter Expression
}

func (*ComprehensionIf) comprehensionClause() {}

type ListComprehension struct {
	Token   token.Token
	Body    Expression
	Clauses []ComprehensionClause
}

func (*ListComprehension) expressionNode()        {}
func (e *ListComprehension) TokenLiteral() string { return e.Token.Literal }
func (e *ListComprehension) String() string       { return "[" + e.Body.String() + " for ...]" }

type SetComprehension struct {
	Token   token.Token
	Body    Expression
	Clauses []ComprehensionClause
}

func (*SetComprehension) expressionNode()        {}
func (e *SetComprehension) TokenLiteral() string { return e.Token.Literal }
func (e *SetComprehension) String() string       { return "{" + e.Body.String() + " for ...}" }

type DictComprehension struct {
	Token     token.Token
	KeyBody   Expression
	ValueBody Expression
	Clauses   []ComprehensionClause
}

func (*DictComprehension) expressionNode()        {}
func (e *DictComprehension) TokenLiteral() string { return e.Token.Literal }
func (e *DictComprehension) String() string {
	return "{" + e.KeyBody.String() + ": " + e.ValueBody.String() + " for ...}"
}

// PipeExpression represents `Left |> Right` where Right is either a
// CallExpression (in which case Left is prepended to its arguments) or
// a bare callable (Identifier / SelectorExpression, treated as a
// zero-arg call so Left becomes the single argument).
type PipeExpression struct {
	Token token.Token
	Left  Expression
	Right Expression
}

func (*PipeExpression) expressionNode()        {}
func (e *PipeExpression) TokenLiteral() string { return e.Token.Literal }
func (e *PipeExpression) String() string       { return e.Left.String() + " |> " + e.Right.String() }

// LowerPipe rewrites `Left |> Right` to an equivalent CallExpression.
// When Right is a CallExpression, Left becomes the first positional
// argument; otherwise Right is treated as the callable and Left is the
// single argument. Returns (call, true) on success or (nil, false) when
// Right is not a valid pipe target.
func LowerPipe(pipe *PipeExpression) (*CallExpression, bool) {
	leftArg := CallArgument{Value: pipe.Left}
	switch r := pipe.Right.(type) {
	case *CallExpression:
		args := make([]CallArgument, 0, len(r.Arguments)+1)
		args = append(args, leftArg)
		args = append(args, r.Arguments...)
		return &CallExpression{
			Token:         r.Token,
			Callee:        r.Callee,
			TypeArguments: r.TypeArguments,
			Arguments:     args,
		}, true
	case *Identifier, *SelectorExpression:
		return &CallExpression{
			Token:     pipe.Token,
			Callee:    pipe.Right,
			Arguments: []CallArgument{leftArg},
		}, true
	}
	return nil, false
}

type PartialExpression struct {
	Token         token.Token
	TypeArguments []*TypeRef
	Callee        Expression
	Arguments     []CallArgument
	End           token.Token
}

func (*PartialExpression) expressionNode()        {}
func (e *PartialExpression) TokenLiteral() string { return e.Token.Literal }
func (e *PartialExpression) String() string {
	args := make([]string, 0, len(e.Arguments))
	for _, arg := range e.Arguments {
		switch {
		case arg.Hole && arg.Name != nil:
			args = append(args, arg.Name.String()+": _")
		case arg.Hole:
			args = append(args, "_")
		case arg.Spread:
			args = append(args, "..."+arg.Value.String())
		case arg.Name != nil:
			args = append(args, arg.Name.String()+": "+arg.Value.String())
		default:
			args = append(args, arg.Value.String())
		}
	}
	typeArgs := ""
	if len(e.TypeArguments) > 0 {
		parts := make([]string, 0, len(e.TypeArguments))
		for _, t := range e.TypeArguments {
			parts = append(parts, t.String())
		}
		typeArgs = "<" + strings.Join(parts, ", ") + ">"
	}
	return e.Callee.String() + typeArgs + "(" + strings.Join(args, ", ") + ")"
}

// LowerPartial rewrites partial application into an immediately-invoked closure.
func LowerPartial(p *PartialExpression) Expression {
	tok := p.Token
	anyType := &TypeRef{Name: "any"}
	var boundParams, holeParams []Parameter
	var boundArgs, innerArgs []CallArgument
	for _, arg := range p.Arguments {
		if arg.Hole {
			name := fmt.Sprintf("__ph%d", len(holeParams))
			holeParams = append(holeParams, Parameter{Name: &Identifier{Token: tok, Value: name}, Type: anyType})
			innerArgs = append(innerArgs, CallArgument{Name: arg.Name, Value: &Identifier{Token: tok, Value: name}})
		} else {
			name := fmt.Sprintf("__pb%d", len(boundParams))
			boundParams = append(boundParams, Parameter{Name: &Identifier{Token: tok, Value: name}, Type: anyType})
			boundArgs = append(boundArgs, CallArgument{Value: arg.Value})
			innerArgs = append(innerArgs, CallArgument{Name: arg.Name, Value: &Identifier{Token: tok, Value: name}})
		}
	}
	innerFn := &FunctionLiteral{
		Token:      tok,
		Parameters: holeParams,
		Body:       partialReturnBlock(tok, &CallExpression{Token: tok, Callee: p.Callee, TypeArguments: p.TypeArguments, Arguments: innerArgs}),
	}
	if len(boundParams) == 0 {
		return innerFn
	}
	outerFn := &FunctionLiteral{Token: tok, Parameters: boundParams, Body: partialReturnBlock(tok, innerFn)}
	return &CallExpression{Token: tok, Callee: outerFn, Arguments: boundArgs}
}

func partialReturnBlock(tok token.Token, value Expression) *BlockStatement {
	return &BlockStatement{Token: tok, Statements: []Statement{&ReturnStatement{Token: tok, Value: value}}}
}

type RangeExpression struct {
	Token     token.Token
	Start     Expression
	End       Expression
	Exclusive bool
	Step      Expression
}

func (*RangeExpression) expressionNode()        {}
func (e *RangeExpression) TokenLiteral() string { return e.Token.Literal }
func (e *RangeExpression) String() string       { return "range" }

type FunctionLiteral struct {
	Token      token.Token
	Async      bool
	Parameters []Parameter
	ReturnType *TypeRef
	Body       *BlockStatement
	Arrow      bool // written `(params) => ...`
	ExprBody   bool // arrow body is a single expression, held as a return statement
	Inline     bool // compiler-generated wrapper whose frame stack traces omit
}

func (*FunctionLiteral) expressionNode()        {}
func (e *FunctionLiteral) TokenLiteral() string { return e.Token.Literal }
func (e *FunctionLiteral) String() string       { return "func(...) " + e.Body.String() }

type MatchExpression struct {
	Token token.Token
	Expr  Expression
	Cases []MatchCase
	End   token.Token // closing brace
}

func (*MatchExpression) expressionNode()        {}
func (e *MatchExpression) TokenLiteral() string { return e.Token.Literal }
func (e *MatchExpression) String() string       { return "match (" + e.Expr.String() + ") {...}" }

type AwaitExpression struct {
	Token token.Token
	Value Expression
}

func (*AwaitExpression) expressionNode()        {}
func (e *AwaitExpression) TokenLiteral() string { return e.Token.Literal }
func (e *AwaitExpression) String() string       { return "await " + e.Value.String() }

type CastExpression struct {
	Token         token.Token
	Value         Expression
	Type          *TypeRef
	Parenthesized bool
}

func (*CastExpression) expressionNode()        {}
func (e *CastExpression) TokenLiteral() string { return e.Token.Literal }
func (e *CastExpression) String() string       { return e.Value.String() + " as " + e.Type.String() }

type TernaryExpression struct {
	Token         token.Token
	Condition     Expression
	ThenExpr      Expression
	ElseExpr      Expression
	Parenthesized bool
}

func (*TernaryExpression) expressionNode()        {}
func (e *TernaryExpression) TokenLiteral() string { return e.Token.Literal }
func (e *TernaryExpression) String() string {
	return "(" + e.Condition.String() + " ? " + e.ThenExpr.String() + " : " + e.ElseExpr.String() + ")"
}

// HasIntegerLiteralBranch reports whether expr is, or may evaluate to, an integer literal through a conditional or `??` branch.
func HasIntegerLiteralBranch(expr Expression) bool {
	switch e := expr.(type) {
	case *TernaryExpression:
		return HasIntegerLiteralBranch(e.ThenExpr) || HasIntegerLiteralBranch(e.ElseExpr)
	case *InfixExpression:
		return e.Operator == "??" && (HasIntegerLiteralBranch(e.Left) || HasIntegerLiteralBranch(e.Right))
	}
	return IsIntegerLiteral(expr)
}

// HasIntegerLiteralResult is HasIntegerLiteralBranch plus match-arm values, which the native transpiler does not lower.
func HasIntegerLiteralResult(expr Expression) bool {
	switch e := expr.(type) {
	case *TernaryExpression:
		return HasIntegerLiteralResult(e.ThenExpr) || HasIntegerLiteralResult(e.ElseExpr)
	case *InfixExpression:
		return e.Operator == "??" && (HasIntegerLiteralResult(e.Left) || HasIntegerLiteralResult(e.Right))
	case *MatchExpression:
		for _, c := range e.Cases {
			if c.Value != nil && HasIntegerLiteralResult(c.Value) {
				return true
			}
		}
		return false
	}
	return IsIntegerLiteral(expr)
}

// IsBranchIntegerLiteral reports an expression whose integer-literal-ness depends on the branch taken at run time.
func IsBranchIntegerLiteral(expr Expression) bool {
	return !IsIntegerLiteral(expr) && HasIntegerLiteralResult(expr)
}

// SpreadIntegerLiterals marks the integer literals of a call after its spreads expand, dict keys in sorted order; nil when a spread is not written out as a list or dict, or no argument is one.
func SpreadIntegerLiterals(args []CallArgument) []bool {
	var marks []bool
	for _, arg := range args {
		if !arg.Spread {
			marks = append(marks, IsIntegerLiteral(arg.Value))
			continue
		}
		switch value := arg.Value.(type) {
		case *ListLiteral:
			for _, element := range value.Elements {
				if _, nested := element.(*SpreadExpression); nested {
					return nil
				}
				marks = append(marks, IsIntegerLiteral(element))
			}
		case *DictLiteral:
			keys := map[string]bool{}
			for _, entry := range value.Entries {
				key, ok := entry.Key.(*StringLiteral)
				if !ok || entry.Spread {
					return nil
				}
				keys[key.Value] = IsIntegerLiteral(entry.Value)
			}
			for _, key := range slices.Sorted(maps.Keys(keys)) {
				marks = append(marks, keys[key])
			}
		default:
			return nil
		}
	}
	if !slices.Contains(marks, true) {
		return nil
	}
	return marks
}

// IsConstantDefault reports a default the bytecode compiler stores as a constant rather than evaluating per use.
func IsConstantDefault(expr Expression) bool {
	switch e := expr.(type) {
	case *PrefixExpression:
		if e.Operator != "-" {
			return false
		}
		switch e.Right.(type) {
		case *IntegerLiteral, *DecimalLiteral, *FloatLiteral:
			return true
		}
	case *IntegerLiteral, *DecimalLiteral, *FloatLiteral, *StringLiteral, *EmbeddedLiteral:
		return true
	case *Literal:
		switch e.Value.(type) {
		case bool, nil:
			return true
		}
	case *ListLiteral:
		return len(e.Elements) == 0
	case *SetLiteral:
		return len(e.Elements) == 0
	case *DictLiteral:
		return len(e.Entries) == 0
	}
	return false
}

// IsIntegerLiteral reports whether expr is an integer literal, optionally negated, or a conditional of two.
func IsIntegerLiteral(expr Expression) bool {
	switch e := expr.(type) {
	case *PrefixExpression:
		if e.Operator == "-" {
			_, ok := e.Right.(*IntegerLiteral)
			return ok
		}
	case *TernaryExpression:
		return IsIntegerLiteral(e.ThenExpr) && IsIntegerLiteral(e.ElseExpr)
	case *IntegerLiteral:
		return true
	case *PrecomputedValue:
		return e.IntegerLiteral
	}
	return false
}
