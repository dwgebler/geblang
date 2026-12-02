package lower

import (
	"strconv"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/transpiler/emit"
	"geblang/internal/transpiler/types"
)

type missMode int

const (
	missAny missMode = iota + 1
	missPtr
	missThrow
)

// dictMiss is how a typed dict read behaves when its key is missing.
type dictMiss struct {
	mode  missMode
	class string
	msg   string
	// peer is a later pure dict read whose own absence changes msg to peerMsg.
	peer    ast.Expression
	peerMsg string
}

func throwMiss(class, msg string) *dictMiss {
	return &dictMiss{mode: missThrow, class: class, msg: msg}
}

// missSite is a typed slot (declaration, argument, return, field) a read may flow into.
type missSite struct {
	expr ast.Expression
	ty   *types.Type
	msg  func(t *types.Type) string
}

// funcSite names the enclosing function for return-type errors.
type funcSite struct {
	name string
	ret  *types.Type
}

// dictReadParts reports the dict type, identity node, receiver and key of a d[k] or d.get(k) read.
func (l *Lowerer) dictReadParts(e ast.Expression) (*types.Type, any, ast.Expression, ast.Expression) {
	switch x := e.(type) {
	case *ast.IndexExpression:
		if t := l.inferExpressionType(x.Left); t != nil && t.Kind == types.KindDict {
			return t, x, x.Left, x.Index
		}
	case *ast.CallExpression:
		sel, ok := x.Callee.(*ast.SelectorExpression)
		if ok && !sel.Optional && sel.Name.Value == "get" && len(x.Arguments) == 1 && x.Arguments[0].Name == nil && !x.Arguments[0].Spread {
			if t := l.inferExpressionType(sel.Object); t != nil && t.Kind == types.KindDict {
				return t, sel, sel.Object, x.Arguments[0].Value
			}
		}
	}
	return nil, nil, nil, nil
}

// missSensitive reports a value type whose Go zero value cannot stand in for null.
func missSensitive(v *types.Type) bool {
	if v == nil || v.Nullable {
		return false
	}
	if isNonNullableKind(v.Kind) || v.Kind == types.KindTypeParam {
		return true
	}
	return v.Kind == types.KindEnum && v.EnumScalar
}

func (l *Lowerer) sensitiveRead(e ast.Expression) bool {
	dt, _, _, _ := l.dictReadParts(e)
	return dt != nil && missSensitive(dt.Value)
}

func (l *Lowerer) markMiss(e ast.Expression, m *dictMiss) {
	if dt, id, _, _ := l.dictReadParts(e); dt != nil {
		l.armMiss(id, m)
	}
}

func (l *Lowerer) armMiss(id any, m *dictMiss) {
	if l.pendingMiss == nil {
		l.pendingMiss = map[any]*dictMiss{}
	}
	l.pendingMiss[id] = m
}

func (l *Lowerer) markSensitiveMiss(e ast.Expression, m *dictMiss) {
	if l.sensitiveRead(e) {
		l.markMiss(e, m)
	}
}

func (l *Lowerer) takeMiss(id any) *dictMiss {
	m, ok := l.pendingMiss[id]
	if ok {
		delete(l.pendingMiss, id)
	}
	return m
}

// emitDictRead lowers a typed dict read; a miss yields null, the interpreter's error, or a loud failure.
func (l *Lowerer) emitDictRead(id any, recv, key ast.Expression, dictTy *types.Type) {
	m := l.takeMiss(id)
	method := ""
	switch {
	case m != nil && m.mode == missAny:
		method = "GetAny"
	case m != nil && m.mode == missPtr:
		method = "GetPtr"
	case m != nil && m.mode == missThrow:
		l.requireUncaughtHandler()
		l.lowerExpression(recv)
		l.w.WriteString(".MustGet(")
		l.lowerExpression(key)
		l.w.WriteString(", " + strconv.Quote(m.class) + ", ")
		if m.peer != nil {
			_, _, precv, pkey := l.dictReadParts(m.peer)
			l.w.WriteString("func() string { if _, __ok := ")
			l.lowerExpression(precv)
			l.w.WriteString(".Get(")
			l.lowerExpression(pkey)
			l.w.WriteString("); __ok { return " + strconv.Quote(m.msg) + " }; return " + strconv.Quote(m.peerMsg) + " }()")
		} else {
			l.w.WriteString(strconv.Quote(m.msg))
		}
		l.w.WriteString(")")
		return
	case missSensitive(dictTy.Value):
		method = "GetPresent"
	}
	if method != "" {
		l.emitGetter(method, recv, key)
		return
	}
	valGo := types.ToGo(dictTy.Value, l.Module.IntMode)
	l.Module.AddTypeImports(valGo)
	l.w.WriteString("func() " + valGo.Source + " { __v, _ := ")
	l.lowerExpression(recv)
	l.w.WriteString(".Get(")
	l.lowerExpression(key)
	l.w.WriteString("); return __v }()")
}

func (l *Lowerer) emitGetter(method string, recv, key ast.Expression) {
	l.lowerExpression(recv)
	l.w.WriteString("." + method + "(")
	l.lowerExpression(key)
	l.w.WriteString(")")
}

func (l *Lowerer) setSlotSite(value ast.Expression, ty *types.Type, msg func(t *types.Type) string) {
	l.slotSite = &missSite{expr: value, ty: ty, msg: msg}
}

func assignNullMsg(t *types.Type) string {
	return "type error: cannot assign null to " + gbTypeString(t)
}

// lowerDictSlot classifies a dict read flowing into a typed slot; true means it emitted the read.
func (l *Lowerer) lowerDictSlot(target *types.Type, value ast.Expression) bool {
	site := l.slotSite
	if site != nil && site.expr == value {
		l.slotSite = nil
	} else {
		site = nil
	}
	dt, id, _, _ := l.dictReadParts(value)
	if dt == nil {
		return false
	}
	if site != nil && site.ty != nil {
		target = site.ty
	}
	if target == nil {
		return false
	}
	v := dt.Value
	switch {
	case target.Kind == types.KindAny:
		l.armMiss(id, &dictMiss{mode: missAny})
	case target.Nullable:
		if nullableValuePtr(target) && missSensitive(v) && v.Kind == target.Kind && v.Name == target.Name {
			l.armMiss(id, &dictMiss{mode: missPtr})
			l.lowerExpression(value)
			return true
		}
	case target.Kind == types.KindUnknown || target.Kind == types.KindTypeParam:
	case site != nil && site.msg != nil:
		l.armMiss(id, throwMiss("TypeError", site.msg(target)))
	}
	return false
}

// argSite marks args[i] as a typed parameter slot when the later args cannot observe evaluation order.
func (l *Lowerer) argSite(calleeKey string, params []string, i int, value ast.Expression, rest []ast.Expression) {
	if i >= len(params) || !l.isDictRead(value) {
		return
	}
	for _, r := range rest {
		if !isPureOperand(r) {
			return
		}
	}
	name := l.calleeDisplayName(calleeKey)
	if name == "" {
		return
	}
	param := params[i]
	l.setSlotSite(value, nil, func(t *types.Type) string {
		return name + " expects " + gbTypeString(t) + " for parameter '" + param + "', got null"
	})
}

func (l *Lowerer) isDictRead(e ast.Expression) bool {
	dt, _, _, _ := l.dictReadParts(e)
	return dt != nil
}

// calleeDisplayName is the callee as the interpreter names it in argument errors.
func (l *Lowerer) calleeDisplayName(key string) string {
	fn := l.Module.calleeFuncs[key]
	if fn == nil || fn.Name == nil {
		return ""
	}
	if hash := strings.Index(key, "#"); hash >= 0 {
		class := key[:hash]
		if !l.Module.IsClass(class) {
			return ""
		}
		return class + "." + fn.Name.Value
	}
	if strings.HasPrefix(key, "New") && l.Module.IsClass(fn.Name.Value) {
		return fn.Name.Value
	}
	if class, ok := strings.CutSuffix(key, "_"+emit.MangleIdent(fn.Name.Value)); ok && l.Module.IsClass(class) {
		return class + "." + fn.Name.Value
	}
	return fn.Name.Value
}

func isPureOperand(e ast.Expression) bool {
	switch x := e.(type) {
	case *ast.IntegerLiteral, *ast.FloatLiteral, *ast.DecimalLiteral, *ast.StringLiteral, *ast.Literal, *ast.Identifier:
		return true
	case *ast.PrefixExpression:
		return x.Operator == "-" && isPureOperand(x.Right)
	}
	return false
}

// primitiveOperandName is the runtime type name of a non-null primitive operand, or "".
func (l *Lowerer) primitiveOperandName(e ast.Expression) string {
	t := l.inferExpressionType(e)
	if t == nil || t.Nullable {
		return ""
	}
	switch t.Kind {
	case types.KindInt, types.KindFloat, types.KindDecimal, types.KindString, types.KindBool:
		return gbTypeString(t)
	}
	return ""
}

func conditionMiss() *dictMiss {
	return throwMiss("TypeError", "condition must be bool, got null")
}

// markInfixMiss classifies dict-read operands of arithmetic, ordering and logical operators.
func (l *Lowerer) markInfixMiss(e *ast.InfixExpression) {
	op := e.Operator
	var msg func(a, b string) string
	switch op {
	case "+", "-", "*", "/", "%", "//", "**":
		msg = func(a, b string) string { return "unsupported operands for " + op + ": " + a + " and " + b }
	case "<", ">", "<=", ">=":
		msg = func(a, b string) string { return "cannot compare " + a + " and " + b }
	case "&&", "||":
		l.markSensitiveMiss(e.Left, conditionMiss())
		l.markSensitiveMiss(e.Right, conditionMiss())
		return
	default:
		return
	}
	ls, rs := l.sensitiveRead(e.Left), l.sensitiveRead(e.Right)
	switch {
	case ls && rs:
		lname, rname := l.primitiveOperandName(e.Left), l.primitiveOperandName(e.Right)
		_, _, rrecv, rkey := l.dictReadParts(e.Right)
		if lname == "" || rname == "" || !isPureOperand(rrecv) || !isPureOperand(rkey) {
			return
		}
		m := throwMiss("TypeError", msg("null", rname))
		m.peer, m.peerMsg = e.Right, msg("null", "null")
		l.markMiss(e.Left, m)
		l.markMiss(e.Right, throwMiss("TypeError", msg(lname, "null")))
	case rs:
		if name := l.primitiveOperandName(e.Left); name != "" {
			l.markMiss(e.Right, throwMiss("TypeError", msg(name, "null")))
		}
	case ls:
		if name := l.primitiveOperandName(e.Right); name != "" && isPureOperand(e.Right) {
			l.markMiss(e.Left, throwMiss("TypeError", msg("null", name)))
		}
	}
}

// lowerDictEquality lowers ==/!= with a missing-key-sensitive dict read, where null equals only null.
func (l *Lowerer) lowerDictEquality(e *ast.InfixExpression) bool {
	ls, rs := l.sensitiveRead(e.Left), l.sensitiveRead(e.Right)
	if ls == rs {
		return false
	}
	read, other := e.Left, e.Right
	if rs {
		read, other = e.Right, e.Left
	}
	dt, _, recv, key := l.dictReadParts(read)
	v := dt.Value
	eq := e.Operator == "=="
	if isNullLiteral(other) {
		l.w.WriteString("func() bool { _, __ok := ")
		l.lowerExpression(recv)
		l.w.WriteString(".Get(")
		l.lowerExpression(key)
		if eq {
			l.w.WriteString("); return !__ok }()")
		} else {
			l.w.WriteString("); return __ok }()")
		}
		return true
	}
	switch v.Kind {
	case types.KindInt:
		if l.Module.IntMode == types.IntModeBigInt {
			return false
		}
	case types.KindFloat, types.KindString, types.KindBool:
	default:
		if !(v.Kind == types.KindEnum && v.EnumScalar) {
			return false
		}
	}
	ot := l.inferExpressionType(other)
	if ot == nil || ot.Nullable || ot.Kind != v.Kind || ot.Name != v.Name {
		return false
	}
	goV := types.ToGo(v, l.Module.IntMode)
	l.Module.AddTypeImports(goV)
	emitRead := func() {
		l.w.WriteString("__v, __ok := ")
		l.lowerExpression(recv)
		l.w.WriteString(".Get(")
		l.lowerExpression(key)
		l.w.WriteString("); ")
	}
	emitOther := func() {
		l.w.WriteString("var __o " + goV.Source + " = ")
		l.lowerValueAs(v, other)
		l.w.WriteString("; ")
	}
	l.w.WriteString("func() bool { ")
	if rs {
		emitOther()
		emitRead()
	} else {
		emitRead()
		emitOther()
	}
	if eq {
		l.w.WriteString("return __ok && __v == __o }()")
	} else {
		l.w.WriteString("return !__ok || __v != __o }()")
	}
	return true
}

// lowerDictCoalesce lowers `d[k] ?? fallback` for a missing-key-sensitive read.
func (l *Lowerer) lowerDictCoalesce(e *ast.InfixExpression, target *types.Type) bool {
	dt, _, recv, key := l.dictReadParts(e.Left)
	if dt == nil || !missSensitive(dt.Value) {
		return false
	}
	v := dt.Value
	if isNullLiteral(e.Right) {
		switch {
		case target != nil && target.Kind == types.KindAny:
			l.emitGetter("GetAny", recv, key)
		case nullableValuePtr(target) && target.Kind == v.Kind && target.Name == v.Name:
			l.emitGetter("GetPtr", recv, key)
		default:
			return false
		}
		return true
	}
	if target != nil && target.Kind != types.KindUnknown && (target.Nullable || target.Kind != v.Kind || target.Name != v.Name) {
		return false
	}
	if ot := l.inferExpressionType(e.Right); ot == nil || ot.Nullable || ot.Kind != v.Kind || ot.Name != v.Name {
		if !isNumericLiteral(e.Right) || !isNumericKind(v.Kind) {
			return false
		}
	}
	goV := types.ToGo(v, l.Module.IntMode)
	l.Module.AddTypeImports(goV)
	l.w.WriteString("func() " + goV.Source + " { if __v, __ok := ")
	l.lowerExpression(recv)
	l.w.WriteString(".Get(")
	l.lowerExpression(key)
	l.w.WriteString("); __ok { return __v }; return ")
	l.withExpectedType(v, func() { l.lowerValueAs(v, e.Right) })
	l.w.WriteString(" }()")
	return true
}

func (l *Lowerer) swapFuncSite(site *funcSite) func() {
	saved := l.funcSite
	l.funcSite = site
	return func() { l.funcSite = saved }
}

// returnSite names a sync function or method for return-type errors; nil otherwise.
func (l *Lowerer) returnSite(name string, fn *ast.FunctionStatement) *funcSite {
	if fn == nil || fn.Async || fn.ReturnType == nil {
		return nil
	}
	ret := l.resolveTypeRef(fn.ReturnType)
	if ret == nil || ret.Kind == types.KindGenerator || ret.Kind == types.KindVoid {
		return nil
	}
	return &funcSite{name: name, ret: ret}
}

func (l *Lowerer) markReturnSite(value ast.Expression) {
	site := l.funcSite
	if site == nil {
		return
	}
	l.setSlotSite(value, site.ret, func(t *types.Type) string {
		return site.name + " expects " + gbTypeString(t) + " return, got null"
	})
}

func isNumericLiteral(e ast.Expression) bool {
	switch x := e.(type) {
	case *ast.IntegerLiteral, *ast.FloatLiteral, *ast.DecimalLiteral:
		return true
	case *ast.PrefixExpression:
		return x.Operator == "-" && isNumericLiteral(x.Right)
	}
	return false
}

func isNumericKind(k types.Kind) bool {
	return k == types.KindInt || k == types.KindFloat || k == types.KindDecimal
}

// lowerDictNullCoalesce lowers `d[k] ?? null` into a slot that can hold null.
func (l *Lowerer) lowerDictNullCoalesce(target *types.Type, value ast.Expression) bool {
	c, ok := value.(*ast.InfixExpression)
	return ok && c.Operator == "??" && isNullLiteral(c.Right) && l.lowerDictCoalesce(c, target)
}
