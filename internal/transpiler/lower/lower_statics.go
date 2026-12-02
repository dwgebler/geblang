package lower

import (
	"reflect"
	"strconv"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/transpiler/emit"
	"geblang/internal/transpiler/types"
)

// Statics are package-level state behind declaration-checked accessors; see docs/user/13-bundling.md.

func isStaticField(d *ast.DeclarationStatement) bool { return strings.HasPrefix(d.Kind, "static") }

func instanceFields(decls []*ast.DeclarationStatement) []*ast.DeclarationStatement {
	out := make([]*ast.DeclarationStatement, 0, len(decls))
	for _, d := range decls {
		if !isStaticField(d) {
			out = append(out, d)
		}
	}
	return out
}

// isStaticLiteral mirrors the interpreter's constant static initialisers, which hold from declaration.
func isStaticLiteral(e ast.Expression) bool {
	switch v := e.(type) {
	case nil, *ast.IntegerLiteral, *ast.FloatLiteral, *ast.DecimalLiteral, *ast.StringLiteral, *ast.EmbeddedLiteral:
		return true
	case *ast.Literal:
		return v.Value == nil || isBool(v.Value)
	case *ast.PrefixExpression:
		switch v.Right.(type) {
		case *ast.IntegerLiteral, *ast.FloatLiteral, *ast.DecimalLiteral:
			return v.Operator == "-"
		}
	case *ast.ListLiteral:
		return len(v.Elements) == 0
	case *ast.DictLiteral:
		return len(v.Entries) == 0
	}
	return false
}

func isBool(v any) bool {
	_, ok := v.(bool)
	return ok
}

// staticField finds the static name visible on class gbName, returning its declaring class.
func (l *Lowerer) staticField(gbName, name string) (string, *ast.DeclarationStatement, bool) {
	for _, cls := range l.ancestry(gbName) {
		decl, ok := l.Module.ClassDecl(cls)
		if !ok {
			continue
		}
		for _, m := range decl.Members {
			if d, ok := m.(*ast.DeclarationStatement); ok && isStaticField(d) && d.Name.Value == name {
				return cls, d, true
			}
		}
	}
	return "", nil, false
}

// staticSelector resolves `Class.name` to a static field, or ok=false.
func (l *Lowerer) staticSelector(e ast.Expression) (string, *ast.DeclarationStatement, bool) {
	sel, ok := e.(*ast.SelectorExpression)
	if !ok || sel.Optional {
		return "", nil, false
	}
	class := ""
	switch base := sel.Object.(type) {
	case *ast.Identifier:
		if _, bound := l.scope.Lookup(base.Value); !bound {
			class = base.Value
		}
	case *ast.SelectorExpression:
		if mod, ok := base.Object.(*ast.Identifier); ok {
			if _, isModule := l.Module.UserModulePrefix(mod.Value); isModule {
				class = base.Name.Value
			}
		}
	}
	if class == "" || !l.Module.IsClass(class) {
		return "", nil, false
	}
	return l.staticField(class, sel.Name.Value)
}

func (l *Lowerer) staticType(d *ast.DeclarationStatement) *types.Type {
	if d.Type != nil {
		return l.resolveTypeRef(d.Type)
	}
	if t := l.inferExpressionType(d.Value); t != nil && t.Kind != types.KindUnknown {
		return t
	}
	return types.Any()
}

func staticVar(owner, name string) string {
	return emit.MangleIdent(owner) + "__s_" + emit.MangleIdent(name)
}

func staticReadyVar(owner, name string) string {
	return emit.MangleIdent(owner) + "__ok_" + emit.MangleIdent(name)
}

func staticDeclaredVar(owner string) string { return emit.MangleIdent(owner) + "__declared" }

func staticGetter(owner, name string) string {
	return emit.MangleIdent(owner) + "__get_" + emit.MangleIdent(name)
}

func staticSetter(owner, name string) string {
	return emit.MangleIdent(owner) + "__set_" + emit.MangleIdent(name)
}

// nilableGo reports whether the Go zero value of t is nil, i.e. the interpreter's null.
func nilableGo(t *types.Type) bool {
	if t == nil || t.Nullable {
		return true
	}
	switch t.Kind {
	case types.KindInt, types.KindFloat, types.KindBool, types.KindString, types.KindTypeParam:
		return false
	case types.KindEnum:
		return !t.EnumScalar
	}
	return true
}

// lowerStaticFields declares s's statics and, in the entry module, initialises them where the class statement runs.
func (l *Lowerer) lowerStaticFields(s *ast.ClassStatement) {
	var statics []*ast.DeclarationStatement
	for _, m := range s.Members {
		if d, ok := m.(*ast.DeclarationStatement); ok && isStaticField(d) {
			statics = append(statics, d)
		}
	}
	if len(statics) == 0 {
		return
	}
	owner := s.Name.Value
	for _, d := range statics {
		if !l.staticFieldLowerable(s, d, statics) {
			return
		}
	}
	l.requireUncaughtHandler()
	decls := l.Module.TopDecls()
	declared := staticDeclaredVar(owner)
	if l.IsEntry {
		decls.WriteLine("var " + declared + " bool")
	} else {
		decls.WriteLine("var " + declared + " = true")
	}
	notDeclared := `panic(&transpilert.Error{Class: "RuntimeError", Message: ` + strconv.Quote(strconv.Quote(owner)+" is not declared") + `, Parents: []string{"Error"}})`
	for _, d := range statics {
		ty := l.staticType(d)
		goTy := types.ToGo(ty, l.Module.IntMode)
		l.Module.AddTypeImports(goTy)
		name := d.Name.Value
		v := staticVar(owner, name)
		guarded := !isStaticLiteral(d.Value) && !nilableGo(ty)
		decls.WriteString("var " + v + " " + goTy.Source)
		if d.Value != nil && isStaticLiteral(d.Value) {
			decls.WriteString(" = ")
			saved := l.w
			l.w = decls
			l.withExpectedType(ty, func() { l.lowerValueAs(ty, d.Value) })
			l.w = saved
		}
		decls.WriteLine("")
		if guarded {
			decls.WriteLine("var " + staticReadyVar(owner, name) + " bool")
		}
		decls.WriteLine("func " + staticGetter(owner, name) + "() " + goTy.Source + " {")
		decls.Indent()
		decls.WriteLine("if !" + declared + " { " + notDeclared + " }")
		if guarded {
			msg := "--native cannot represent null in static " + owner + "." + name + " read before its initializer ran"
			decls.WriteLine("if !" + staticReadyVar(owner, name) + ` { panic(&transpilert.Error{Class: "RuntimeError", Message: ` + strconv.Quote(msg) + `, Parents: []string{"Error"}}) }`)
		}
		decls.WriteLine("return " + v)
		decls.Dedent()
		decls.WriteLine("}")
		decls.WriteLine("func " + staticSetter(owner, name) + "(v " + goTy.Source + ") {")
		decls.Indent()
		decls.WriteLine("if !" + declared + " { " + notDeclared + " }")
		decls.WriteLine(v + " = v")
		if guarded {
			decls.WriteLine(staticReadyVar(owner, name) + " = true")
		}
		decls.Dedent()
		decls.WriteLine("}")
		decls.Newline()
	}
	if !l.IsEntry {
		return
	}
	l.w.WriteLine(declared + " = true")
	for _, d := range statics {
		if isStaticLiteral(d.Value) {
			continue
		}
		ty := l.staticType(d)
		l.w.WriteString(staticSetter(owner, d.Name.Value) + "(")
		l.withExpectedType(ty, func() { l.lowerValueAs(ty, d.Value) })
		l.w.WriteLine(")")
	}
}

// staticFieldLowerable diagnoses the static forms whose interpreter behaviour the native build cannot reproduce.
func (l *Lowerer) staticFieldLowerable(s *ast.ClassStatement, d *ast.DeclarationStatement, statics []*ast.DeclarationStatement) bool {
	fail := func(msg, hint string) bool {
		l.errAt(d.Token.Line, d.Token.Column, "--native does not support "+msg+" (static "+s.Name.Value+"."+d.Name.Value+")", hint)
		return false
	}
	switch {
	case len(d.Decorators) > 0 || len(s.FieldDecorators[d.Name.Value]) > 0:
		return fail("decorators on a static field", "remove the decorator, or use 'geblang build'")
	case len(s.Generics) > 0:
		return fail("static fields on a generic class", "move the state to a module-level variable, or use 'geblang build'")
	case d.Value == nil && !nilableGo(l.staticType(d)):
		return fail("a static field without an initializer, which is null in Geblang", "give it an initial value or a nullable type")
	case !isStaticLiteral(d.Value) && !l.IsEntry:
		return fail("a computed static initializer outside the entry module", "use a literal initializer, or use 'geblang build'")
	}
	if isStaticLiteral(d.Value) {
		return true
	}
	self := -1
	for i, other := range statics {
		if other == d {
			self = i
		}
	}
	bad := ""
	walkExpressions(reflect.ValueOf(d.Value), func(e ast.Expression) {
		if bad != "" {
			return
		}
		owner, ref, ok := l.staticSelector(e)
		if !ok || owner != s.Name.Value || isStaticLiteral(ref.Value) || nilableGo(l.staticType(ref)) {
			return
		}
		for i, other := range statics {
			if other == ref && i >= self {
				bad = ref.Name.Value
			}
		}
	})
	if bad != "" {
		return fail("reading static "+bad+" before its initializer ran, which is null in Geblang", "reorder the static fields")
	}
	return true
}

// walkExpressions visits every expression under v, not descending into function literals.
func walkExpressions(v reflect.Value, visit func(ast.Expression)) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return
		}
		if _, ok := v.Interface().(*ast.FunctionLiteral); ok {
			return
		}
		if e, ok := v.Interface().(ast.Expression); ok {
			visit(e)
		}
		walkExpressions(v.Elem(), visit)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				walkExpressions(v.Field(i), visit)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			walkExpressions(v.Index(i), visit)
		}
	}
}

// instanceStaticAccess diagnoses reading a static through an instance, which the interpreter rejects at run time.
func (l *Lowerer) instanceStaticAccess(e *ast.SelectorExpression) bool {
	recv := l.inferExpressionType(e.Object)
	if recv == nil || (recv.Kind != types.KindClass && recv.Kind != types.KindInterface) {
		return false
	}
	gbName := recv.Name
	if id, ok := e.Object.(*ast.Identifier); ok && id.Value == "this" && l.currentClassGb != "" {
		gbName = l.currentClassGb
	}
	if _, _, ok := l.staticField(gbName, e.Name.Value); !ok || l.Module.ClassHasField(gbName, e.Name.Value) {
		return false
	}
	l.errAt(e.Token.Line, e.Token.Column,
		"static field "+e.Name.Value+" must be accessed through its class, not an instance",
		"write "+gbName+"."+e.Name.Value)
	l.w.WriteString("nil")
	return true
}

// staticMethodOwner returns the class in gbName's ancestry that declares static method name.
func (l *Lowerer) staticMethodOwner(gbName, name string) string {
	for _, cls := range l.ancestry(gbName) {
		decl, ok := l.Module.ClassDecl(cls)
		if !ok {
			continue
		}
		for _, m := range decl.Members {
			if fn, ok := m.(*ast.FunctionStatement); ok && fn.Static && fn.Name.Value == name {
				return cls
			}
		}
	}
	return gbName
}
