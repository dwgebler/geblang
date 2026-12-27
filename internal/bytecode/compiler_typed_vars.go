package bytecode

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

func (c *Compiler) emitCollectionParameterBindings(index int64, params []ast.Parameter, line, column int) {
	for _, param := range params {
		if parameterHasCollectionType(param.Type) || (param.Variadic && param.Type != nil) {
			c.emitAt(OpBindCollectionParams, line, column, index)
			return
		}
	}
}

func parameterHasCollectionType(ref *ast.TypeRef) bool {
	if ref == nil {
		return false
	}
	if ref.Operator != "" {
		return parameterHasCollectionType(ref.Left) || parameterHasCollectionType(ref.Right)
	}
	return isCollectionTypeRef(ref)
}

// emitTypedVariableCheck asserts the value on the stack against a typed variable's declared type unless the compiler can prove it fits.
func (c *Compiler) emitTypedVariableCheck(declRef *ast.TypeRef, value ast.Expression, line, column int) {
	if declRef == nil {
		return
	}
	proven := value != nil && (c.provenCollectionCast(declRef, value) || (!isCollectionTypeRef(declRef) && c.provenAssignable(declRef, value)))
	c.emitTypedAssert(declRef, proven, line, column)
}

// provenCollectionCast reports a cast that already checked and bound the value to exactly the declared builtin collection type.
func (c *Compiler) provenCollectionCast(declRef *ast.TypeRef, value ast.Expression) bool {
	cast, ok := value.(*ast.CastExpression)
	if !ok || cast.Type == nil || !isCollectionTypeRef(declRef) || len(c.enclosingTypeParameters()) > 0 {
		return false
	}
	if !builtinOnlyTypeRef(declRef) || !builtinOnlyTypeRef(cast.Type) {
		return false
	}
	return c.bytecodeTypeNameForParam(cast.Type, nil) == c.bytecodeTypeNameForParam(declRef, nil)
}

func builtinOnlyTypeRef(ref *ast.TypeRef) bool {
	if ref == nil || ref.Operator != "" || ref.Nullable {
		return false
	}
	switch ref.Name {
	case "int", "string", "bool", "float", "decimal", "bytes", "any", "list", "dict", "set":
	default:
		return false
	}
	for _, arg := range ref.Arguments {
		if !builtinOnlyTypeRef(arg) {
			return false
		}
	}
	return true
}

func (c *Compiler) emitTypedAssert(declRef *ast.TypeRef, proven bool, line, column int) {
	if declRef == nil || proven {
		return
	}
	if !isCollectionTypeRef(declRef) {
		if declRef.Operator == "" && declRef.Name == "any" {
			return
		}
	}
	fullTypeName := c.bytecodeTypeNameForParam(declRef, nil)
	typeStrIdx := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: fullTypeName})
	operands := []int64{typeStrIdx}
	if display := c.declaredTypeName(declRef); display != fullTypeName {
		operands = append(operands, int64(len(c.chunk.Constants)))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: display})
	}
	c.emitAt(OpTypeAssert, line, column, operands...)
}

// parameterDeclaredType is nil for variadic parameters, whose local holds the packed list.
func (c *Compiler) parameterDeclaredType(param ast.Parameter) *ast.TypeRef {
	if param.Type == nil || param.Variadic {
		return nil
	}
	return c.resolvedDeclarationType(param.Type)
}

func isCollectionTypeRef(ref *ast.TypeRef) bool {
	if ref.Operator != "" {
		return false
	}
	if ref.ListAlias {
		return true
	}
	if len(ref.Arguments) == 0 {
		return false
	}
	switch strings.ToLower(ref.Name) {
	case "list", "set", "dict":
		return true
	}
	return false
}

func (c *Compiler) inScopeTypeParams() map[string]bool {
	names := c.enclosingTypeParameters()
	if len(names) == 0 {
		return nil
	}
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[strings.ToLower(name)] = true
	}
	return set
}

// namesTypeParameter reports a type that mentions a type parameter in scope, which hides any declared type of the same name.
func (c *Compiler) namesTypeParameter(typ string) bool {
	return mentionsTypeName(typ, c.inScopeTypeParams())
}

func mentionsTypeName(typ string, names map[string]bool) bool {
	if len(names) == 0 {
		return false
	}
	for _, leaf := range strings.FieldsFunc(typ, func(r rune) bool { return strings.ContainsRune("<>[]()|&?,: ", r) }) {
		if names[strings.ToLower(leaf)] {
			return true
		}
	}
	return false
}

// provenAssignable is stricter than staticTypeAssignable: an unknown or any actual is never proven.
func (c *Compiler) provenAssignable(target *ast.TypeRef, value ast.Expression) bool {
	// An inferred binding can differ from a T-typed value's runtime type, so the copy must be checked and widened.
	if runtime.TypeRefUsesTypeParameter(target, c.inScopeTypeParams()) {
		return false
	}
	targetName := c.bytecodeTypeNameForParam(target, nil)
	if isNumericLiteralTarget(targetName) && ast.IsIntegerLiteral(value) {
		return true
	}
	actual := c.provenStaticType(value)
	if actual == "" || strings.EqualFold(strings.TrimPrefix(actual, "?"), "any") || strings.ContainsAny(actual, "<[") {
		return false
	}
	if strings.ContainsAny(targetName, "<[") {
		return false
	}
	return c.staticTypeProven(targetName, actual)
}

// staticTypeProven reports that every value of type actual fits target, unlike staticTypeAssignable which accepts any overlap.
func (c *Compiler) staticTypeProven(target, actual string) bool {
	if c.namesTypeParameter(target) || c.namesTypeParameter(actual) {
		return target == actual
	}
	target, actual = c.expandStaticAliases(target), c.expandStaticAliases(actual)
	if strings.ContainsAny(actual, "()&") || strings.ContainsAny(target, "()") {
		return false
	}
	if branches, ok := splitTopLevelTypeOp(actual, '|'); ok {
		for _, branch := range branches {
			if !c.staticTypeProven(target, branch) {
				return false
			}
		}
		return true
	}
	if rest, nullable := strings.CutPrefix(actual, "?"); nullable {
		return c.staticTypeAssignable(target, "null") && c.staticTypeProven(target, rest)
	}
	// A widened int still needs the runtime check that converts it.
	if actual == "int" && runtime.IntWidensToName(target) != "" {
		return false
	}
	return c.staticTypeFit(target, actual) == fitYes
}

func isNumericLiteralTarget(target string) bool {
	switch strings.TrimPrefix(target, "?") {
	case "int", "float", "decimal":
		return true
	}
	return false
}

func (c *Compiler) provenStaticType(expr ast.Expression) string {
	switch e := expr.(type) {
	case *ast.InfixExpression:
		return infixStaticResult(e.Operator, c.provenStaticType(e.Left), c.provenStaticType(e.Right))
	case *ast.PrefixExpression:
		operand := c.provenStaticType(e.Right)
		switch e.Operator {
		case "!":
			if operand == "bool" {
				return "bool"
			}
		case "-":
			if isNumericStatic(operand) {
				return operand
			}
		}
		return ""
	case *ast.CallExpression:
		if typ, ok := c.provenCallReturnType(e); ok {
			return typ
		}
		if typ := c.provenMemberCallReturnType(e); typ != "" {
			return typ
		}
		if typ := c.provenPrimitiveMethodType(e); typ != "" {
			return typ
		}
	}
	return c.expressionStaticType(expr)
}

func isNumericStatic(typ string) bool {
	return typ == "int" || typ == "float" || typ == "decimal"
}

func isPrimitiveStatic(typ string) bool {
	return isNumericStatic(typ) || typ == "string" || typ == "bool"
}

func infixStaticResult(op, left, right string) string {
	switch op {
	case "==", "!=", "<", ">", "<=", ">=":
		if isPrimitiveStatic(left) && isPrimitiveStatic(right) {
			return "bool"
		}
		return ""
	case "&&", "||":
		if left == "bool" && right == "bool" {
			return "bool"
		}
		return ""
	case "+":
		if left == "string" && right == "string" {
			return "string"
		}
	case "%", "//":
		if left == "int" && right == "int" {
			return "int"
		}
		return ""
	case "-", "*":
	default:
		return ""
	}
	if !isNumericStatic(left) || !isNumericStatic(right) {
		return ""
	}
	switch {
	case left == right:
		return left
	case left == "int":
		return right
	case right == "int":
		return left
	}
	return ""
}

// provenCallReturnType types a same-module function call; its return value is checked at runtime.
func (c *Compiler) provenCallReturnType(call *ast.CallExpression) (string, bool) {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok || len(call.TypeArguments) > 0 {
		return "", false
	}
	indices, found := c.topLevelCallee(ident.Value)
	if !found {
		return "", false
	}
	result := ""
	for _, index := range indices {
		fn := c.chunk.Functions[index]
		if !returnsDeclaredType(fn) || len(fn.TypeParameters) > 0 || fn.ReturnCheckType == "" {
			return "", false
		}
		if result != "" && result != fn.ReturnCheckType {
			return "", false
		}
		result = fn.ReturnCheckType
	}
	return result, true
}

// provenMemberCallReturnType types a static call on a local class, or a method call on a binding whose runtime class is exactly a local class; the callee checks its return at runtime.
func (c *Compiler) provenMemberCallReturnType(call *ast.CallExpression) string {
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Optional || selector.Name == nil || len(call.TypeArguments) > 0 {
		return ""
	}
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok {
		return ""
	}
	className, static := ident.Value, true
	if resolved, bound := c.resolveName(ident.Value); bound {
		className, static = resolved.exact, false
	}
	classIndex, ok := c.classes[strings.ToLower(className)]
	if className == "" || !ok || c.chunk.Classes[classIndex].Name != className || !c.finalPlainClassChain(classIndex) {
		return ""
	}
	method := strings.ToLower(selector.Name.Value)
	lookup := c.lookupMethod
	if static {
		lookup = c.lookupStaticMethod
	} else if c.classChainHasField(classIndex, method) {
		return ""
	}
	indices, ok := lookup(c.chunk.Classes[classIndex], method)
	if !ok || len(indices) == 0 {
		return ""
	}
	result := ""
	for _, index := range indices {
		if index < 0 || int(index) >= len(c.chunk.Functions) {
			return ""
		}
		fn := &c.chunk.Functions[index]
		owner := c.declaringChainClass(classIndex, index, static)
		if owner < 0 || !returnsDeclaredType(*fn) || len(fn.TypeParameters) > 0 || len(fn.OuterTypeParameters) > 0 || !c.provableParamType(fn.ReturnCheckType) {
			return ""
		}
		decorators := c.chunk.Classes[owner].MethodDecorators
		if static {
			decorators = c.chunk.Classes[owner].StaticDecorators
		}
		if len(decorators[method]) > 0 || (result != "" && result != fn.ReturnCheckType) {
			return ""
		}
		result = fn.ReturnCheckType
	}
	return result
}

// finalPlainClassChain reports a fully compiled chain of undecorated, non-generic classes declared in this chunk.
func (c *Compiler) finalPlainClassChain(classIndex int64) bool {
	names := make(map[string]int, len(c.chunk.Classes))
	for _, classInfo := range c.chunk.Classes {
		names[strings.ToLower(classInfo.Name)]++
	}
	for index := classIndex; index >= 0 && int(index) < len(c.chunk.Classes); index = c.chunk.Classes[index].ParentIndex {
		if c.pendingClasses[index] {
			return false
		}
	}
	return c.plainClassChain(classIndex, names)
}

func (c *Compiler) classChainHasField(classIndex int64, lowered string) bool {
	for index := classIndex; index >= 0 && int(index) < len(c.chunk.Classes); index = c.chunk.Classes[index].ParentIndex {
		for _, field := range c.chunk.Classes[index].FieldNames {
			if strings.ToLower(field) == lowered {
				return true
			}
		}
	}
	return false
}

// provenLoopElementType types the elements of an int range; other iterables are checked per element.
func (c *Compiler) provenLoopElementType(iterable ast.Expression) string {
	rng, ok := iterable.(*ast.RangeExpression)
	if !ok || c.provenStaticType(rng.Start) != "int" || c.provenStaticType(rng.End) != "int" {
		return ""
	}
	return "int"
}

func (c *Compiler) loopVarStaticType(ref *ast.TypeRef) string {
	if ref == nil {
		return ""
	}
	return c.bytecodeTypeName(ref)
}

// provenPrimitiveMethodType types the inline-dispatched primitive queries on a receiver of known primitive type.
func (c *Compiler) provenPrimitiveMethodType(call *ast.CallExpression) string {
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Name == nil || selector.Optional {
		return ""
	}
	receiver := c.provenStaticType(selector.Object)
	if lt := strings.Index(receiver, "<"); lt >= 0 {
		receiver = receiver[:lt]
	}
	switch receiver {
	case "string", "list", "dict", "set", "bytes":
	default:
		return ""
	}
	switch {
	case selector.Name.Value == "length" && len(call.Arguments) == 0:
		return "int"
	case selector.Name.Value == "isEmpty" && len(call.Arguments) == 0:
		return "bool"
	case selector.Name.Value == "contains" && len(call.Arguments) == 1:
		return "bool"
	}
	return ""
}

// provenThisFieldWrite returns the setFieldProven code for a `this.f = value` whose value is proven to be the primitive declared for f.
func (c *Compiler) provenThisFieldWrite(left *ast.SelectorExpression, value ast.Expression) int64 {
	receiver, ok := left.Object.(*ast.Identifier)
	if !ok || !strings.EqualFold(receiver.Value, "this") || left.Name == nil || len(c.classStack) == 0 {
		return 0
	}
	if _, bound := c.resolveName("this"); !bound {
		return 0
	}
	target, ok := c.chainFieldCheckType(c.classStack[len(c.classStack)-1], left.Name.Value)
	if !ok {
		return 0
	}
	base := strings.TrimPrefix(target, "?")
	code, ok := setFieldProvenCodes[base]
	if !ok || c.provenStaticType(value) != base || !c.staticTypeProven(target, base) {
		return 0
	}
	return code
}

// chainFieldCheckType is the declared type of the nearest same-chunk declaration of field name.
func (c *Compiler) chainFieldCheckType(classIndex int64, name string) (string, bool) {
	seen := map[int64]bool{}
	for classIndex >= 0 && int(classIndex) < len(c.chunk.Classes) && !seen[classIndex] {
		seen[classIndex] = true
		class := &c.chunk.Classes[classIndex]
		for i, field := range class.FieldNames {
			if field == name {
				if i < len(class.FieldCheckTypes) {
					return class.FieldCheckTypes[i], true
				}
				return "", false
			}
		}
		classIndex = class.ParentIndex
	}
	return "", false
}
