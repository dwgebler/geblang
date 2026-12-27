package bytecode

import (
	"fmt"
	"geblang/internal/ast"
	argbinding "geblang/internal/binding"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
	"geblang/internal/token"
	"geblang/internal/typealias"
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

func (c *Compiler) compileExpression(expr ast.Expression) error {
	return c.compileExpressionWithExpected(expr, "")
}

func (c *Compiler) compileExpressionWithExpected(expr ast.Expression, expected string) error {
	if call, ok := expr.(*ast.CallExpression); ok && expected != "" && expected != "any" {
		if err := c.compileExpecting(expr, expected); err != nil {
			return err
		}
		c.recordExpectedReturn(call, expected)
		return nil
	}
	return c.compileExpecting(expr, expected)
}

// recordExpectedReturn notes the type a method call's site expects when the runtime picks the overload.
func (c *Compiler) recordExpectedReturn(call *ast.CallExpression, expected string) {
	last := &c.chunk.Instructions[len(c.chunk.Instructions)-1]
	position := 0
	switch last.Op {
	case OpMethodCall, OpMethodCallNamed, OpMethodCallSpread, OpCallImported, OpCallImportedStatic, OpPrimMethod:
	case OpCallStaticMethod, OpCallStaticMethodSpread, OpCallParentMethod, OpCallParentMethodNamed, OpPrimMethodGlobal, OpPrimMethodLocal:
		position = 1
	default:
		return
	}
	called := "__invoke"
	if selector, ok := call.Callee.(*ast.SelectorExpression); ok {
		called = selector.Name.Value
	}
	name := last.Operands[position]
	// `(o.field)(x)` calls the value that the field holds.
	if value, ok := c.chunk.Constants[name].(runtime.String); !ok || value.Value != called && value.Value != "__invoke" {
		return
	}
	if c.chunk.ExpectedReturns == nil {
		c.chunk.ExpectedReturns = map[int64]string{}
	}
	c.chunk.ExpectedReturns[name] = expected
}

func (c *Compiler) compileExpecting(expr ast.Expression, expected string) error {
	c.expectedTypes = append(c.expectedTypes, expected)
	defer func() {
		c.expectedTypes = c.expectedTypes[:len(c.expectedTypes)-1]
	}()
	mark := c.literalMark
	c.literalMark, c.branchMark = 0, 0
	if slot, ok := c.literalMarks[expr]; ok {
		c.emitLiteralMark(expr, slot, false)
		mark = slot + 1
	}
	if mark == 0 {
		return c.compileExpressionInner(expr)
	}
	if ast.IsIntegerLiteral(expr) {
		if err := c.compileExpressionInner(expr); err != nil {
			return err
		}
		c.emitLiteralMark(expr, mark-1, true)
		return nil
	}
	if ast.HasIntegerLiteralResult(expr) {
		c.branchMark = mark
	}
	return c.compileExpressionInner(expr)
}

func (c *Compiler) emitLiteralMark(expr ast.Expression, slot int64, taken bool) {
	line, column := expressionLocation(expr)
	c.emitConstant(runtime.Bool{Value: taken}, line, column)
	c.emitAt(OpDefineLocal, line, column, slot)
}

// takeBranchMark hands a branching expression the mark its integer-literal result branches set.
func (c *Compiler) takeBranchMark() int64 {
	mark := c.branchMark
	c.branchMark = 0
	return mark
}

// markBranchLiteralArgs gives each positional argument whose integer-literal-ness depends on its branch a mark local.
func (c *Compiler) markBranchLiteralArgs(args []ast.CallArgument) func() {
	var marked []ast.Expression
	for _, arg := range args {
		if arg.Spread || !ast.IsBranchIntegerLiteral(arg.Value) {
			continue
		}
		if c.literalMarks == nil {
			c.literalMarks = map[ast.Expression]int64{}
		}
		if _, ok := c.literalMarks[arg.Value]; !ok {
			c.literalMarks[arg.Value] = c.allocateLocal()
			marked = append(marked, arg.Value)
		}
	}
	return func() {
		for _, expr := range marked {
			delete(c.literalMarks, expr)
		}
	}
}

func (c *Compiler) compileExpressionInner(expr ast.Expression) error {
	switch expr := expr.(type) {
	case *ast.IntegerLiteral:
		value, err := runtime.NewIntLiteral(expr.Value)
		if err != nil {
			return err
		}
		switch ast.IntegerLiteralTarget(parsedBindingRef(c.expandRecordedTypeAlias(c.currentExpectedType()))) {
		case "decimal":
			c.emitConstant(native.IntToDecimal(value), expr.Token.Line, expr.Token.Column)
			return nil
		case "float":
			if !runtime.IntFitsFloat(value) {
				return fmt.Errorf("integer literal %s is too large for float", expr.Value)
			}
			f, _ := new(big.Rat).SetInt(value.Value).Float64()
			c.emitConstant(runtime.Float{Value: f}, expr.Token.Line, expr.Token.Column)
			return nil
		}
		if value.Value.IsInt64() {
			c.emitConstant(runtime.SmallInt{Value: value.Value.Int64()}, expr.Token.Line, expr.Token.Column)
		} else {
			c.emitConstant(value, expr.Token.Line, expr.Token.Column)
		}
		return nil
	case *ast.DecimalLiteral:
		value, err := runtime.NewDecimalLiteral(expr.Value)
		if err != nil {
			return err
		}
		c.emitConstant(value, expr.Token.Line, expr.Token.Column)
		return nil
	case *ast.FloatLiteral:
		stripped := strings.ReplaceAll(expr.Value[:len(expr.Value)-1], "_", "")
		value, err := strconv.ParseFloat(stripped, 64)
		if err != nil {
			return fmt.Errorf("invalid float literal %q", expr.Value)
		}
		c.emitConstant(runtime.Float{Value: value}, expr.Token.Line, expr.Token.Column)
		return nil
	case *ast.StringLiteral:
		c.emitConstant(runtime.String{Value: expr.Value}, expr.Token.Line, expr.Token.Column)
		return nil
	case *ast.EmbeddedLiteral:
		c.recordEmbed(expr)
		if expr.Binary {
			c.emitConstant(runtime.Bytes{Value: expr.Content}, expr.Token.Line, expr.Token.Column)
		} else {
			c.emitConstant(runtime.String{Value: string(expr.Content)}, expr.Token.Line, expr.Token.Column)
		}
		return nil
	case *ast.InterpolatedString:
		if len(expr.Parts) == 0 {
			c.emitConstant(runtime.String{Value: ""}, expr.Token.Line, expr.Token.Column)
			return nil
		}
		for i, part := range expr.Parts {
			if err := c.compileExpression(part); err != nil {
				return err
			}
			_, isStr := part.(*ast.StringLiteral)
			_, isFmt := part.(*ast.FormattedInterpolation)
			if !isStr && !isFmt {
				// display semantics (__string/Inspect), not `as string` cast semantics
				c.emitAt(OpDisplayString, expr.Token.Line, expr.Token.Column)
			}
			if i > 0 {
				c.emitAt(OpAdd, expr.Token.Line, expr.Token.Column)
			}
		}
		return nil
	case *ast.FormattedInterpolation:
		if err := c.compileExpression(expr.Value); err != nil {
			return err
		}
		c.emitConstant(runtime.String{Value: expr.Spec}, expr.Token.Line, expr.Token.Column)
		c.emitAt(OpFormatSpec, expr.Token.Line, expr.Token.Column)
		return nil
	case *ast.Literal:
		switch value := expr.Value.(type) {
		case bool:
			c.emitConstant(runtime.Bool{Value: value}, expr.Token.Line, expr.Token.Column)
			return nil
		case nil:
			c.emitConstant(runtime.Null{}, expr.Token.Line, expr.Token.Column)
			return nil
		default:
			return parityErrorf("bytecode compiler does not support literal %T", value)
		}
	case *ast.ListLiteral:
		if !listHasSpread(expr.Elements) {
			for _, element := range expr.Elements {
				if err := c.compileExpression(element); err != nil {
					return err
				}
			}
			c.emitAt(OpBuildList, expr.Token.Line, expr.Token.Column, int64(len(expr.Elements)))
			return nil
		}
		segLines := []int64{}
		segStart := 0
		for i, element := range expr.Elements {
			spread, ok := element.(*ast.SpreadExpression)
			if !ok {
				continue
			}
			if i > segStart {
				for _, e := range expr.Elements[segStart:i] {
					if err := c.compileExpression(e); err != nil {
						return err
					}
				}
				c.emitAt(OpBuildList, expr.Token.Line, expr.Token.Column, int64(i-segStart))
				segLines = append(segLines, int64(expr.Token.Line))
			}
			if err := c.compileExpression(spread.Value); err != nil {
				return err
			}
			segLines = append(segLines, int64(spread.Token.Line))
			segStart = i + 1
		}
		if segStart < len(expr.Elements) {
			for _, e := range expr.Elements[segStart:] {
				if err := c.compileExpression(e); err != nil {
					return err
				}
			}
			c.emitAt(OpBuildList, expr.Token.Line, expr.Token.Column, int64(len(expr.Elements)-segStart))
			segLines = append(segLines, int64(expr.Token.Line))
		}
		c.emitAt(OpListConcat, expr.Token.Line, expr.Token.Column, append([]int64{int64(len(segLines))}, segLines...)...)
		return nil
	case *ast.SpreadExpression:
		return fmt.Errorf("spread expression is only valid inside a list literal or function call")

	case *ast.DictLiteral:
		if dictHasSpread(expr.Entries) {
			return c.compileDictLiteralWithSpread(expr)
		}
		if dictHasDistinctStringLiteralKeys(expr.Entries) {
			operands := make([]int64, 0, 1+2*len(expr.Entries))
			operands = append(operands, int64(len(expr.Entries)))
			for _, entry := range expr.Entries {
				if err := c.compileExpression(entry.Value); err != nil {
					return err
				}
				key := runtime.String{Value: entry.Key.(*ast.StringLiteral).Value}
				operands = append(operands, c.addConstant(key), c.addConstant(runtime.String{Value: native.DictKey(key)}))
			}
			c.emitAt(OpBuildDictConstKeys, expr.Token.Line, expr.Token.Column, operands...)
			return nil
		}
		for _, entry := range expr.Entries {
			if err := c.compileExpression(entry.Key); err != nil {
				return err
			}
			if err := c.compileExpression(entry.Value); err != nil {
				return err
			}
		}
		c.emitAt(OpBuildDict, expr.Token.Line, expr.Token.Column, int64(len(expr.Entries)))
		return nil
	case *ast.SetLiteral:
		if setHasSpread(expr.Elements) {
			return c.compileSetLiteralWithSpread(expr)
		}
		for _, element := range expr.Elements {
			if err := c.compileExpression(element); err != nil {
				return err
			}
		}
		c.emitAt(OpBuildSet, expr.Token.Line, expr.Token.Column, int64(len(expr.Elements)))
		return nil
	case *ast.PipeExpression:
		call, ok := ast.LowerPipe(expr)
		if !ok {
			return fmt.Errorf("`|>` right side must be a call, identifier, or selector")
		}
		return c.compileExpression(call)
	case *ast.PartialExpression:
		return c.compileExpression(ast.LowerPartial(expr))
	case *ast.GeneratorComprehension:
		return c.compileExpression(ast.LowerGeneratorComprehension(expr))
	case *ast.IterableSource:
		if err := c.compileExpression(expr.Value); err != nil {
			return err
		}
		c.emitAt(OpCheckIterable, expr.Token.Line, expr.Token.Column)
		return nil
	case *ast.ListComprehension:
		return c.compileExpression(desugarListComprehension(expr))
	case *ast.SetComprehension:
		return c.compileExpression(desugarSetComprehension(expr))
	case *ast.DictComprehension:
		return c.compileExpression(desugarDictComprehension(expr))
	case *ast.RangeExpression:
		if err := c.compileRangeOperands(expr); err != nil {
			return err
		}
		if expr.Exclusive {
			c.emitAt(OpBuildRange, expr.Token.Line, expr.Token.Column, 1)
		} else {
			c.emitAt(OpBuildRange, expr.Token.Line, expr.Token.Column, 0)
		}
		return nil
	case *ast.IndexExpression:
		if err := c.compileExpression(expr.Left); err != nil {
			return err
		}
		if rng, ok := expr.Index.(*ast.RangeExpression); ok {
			if rng.Start == nil {
				c.emitConstant(runtime.Null{}, expr.Token.Line, expr.Token.Column)
			} else if err := c.compileExpression(rng.Start); err != nil {
				return err
			}
			if rng.End == nil {
				c.emitConstant(runtime.Null{}, expr.Token.Line, expr.Token.Column)
			} else if err := c.compileExpression(rng.End); err != nil {
				return err
			}
			if rng.Step == nil {
				c.emitConstant(runtime.Null{}, expr.Token.Line, expr.Token.Column)
			} else if err := c.compileExpression(rng.Step); err != nil {
				return err
			}
			if rng.Exclusive {
				c.emitAt(OpSlice, expr.Token.Line, expr.Token.Column, 1)
			} else {
				c.emitAt(OpSlice, expr.Token.Line, expr.Token.Column, 0)
			}
			return nil
		}
		if err := c.compileExpression(expr.Index); err != nil {
			return err
		}
		c.emitAt(OpIndex, expr.Token.Line, expr.Token.Column)
		return nil
	case *ast.Identifier:
		resolved, ok := c.resolveName(expr.Value)
		if !ok {
			if classIndex, found := c.classes[strings.ToLower(expr.Value)]; found && int(classIndex) < len(c.chunk.Classes) && c.chunk.Classes[classIndex].Name == expr.Value {
				classInfo := c.chunk.Classes[classIndex]
				c.emitAt(OpCheckClassDeclared, expr.Token.Line, expr.Token.Column, classIndex)
				c.emitConstant(runtime.BytecodeClass{
					Name:             classInfo.Name,
					Doc:              classInfo.Doc,
					Index:            classIndex,
					Decorators:       classInfo.ReflectionDecorators(),
					MethodDecorators: classInfo.MethodDecorators,
					StaticDecorators: classInfo.StaticDecorators,
				}, expr.Token.Line, expr.Token.Column)
				return nil
			}
			if enumConstIndex, found := c.enums[strings.ToLower(expr.Value)]; found && c.namesEnum(enumConstIndex, expr.Value) {
				c.emitEnumValue(enumConstIndex, expr.Token.Line, expr.Token.Column)
				return nil
			}
			// A named top-level function used as a value: one overload becomes a zero-upvalue closure; several become an OverloadedFunction so call-time selection sees every overload.
			if indices, found := c.funcs[strings.ToLower(expr.Value)]; found && len(indices) > 0 && int(indices[0]) < len(c.chunk.Functions) && c.chunk.Functions[indices[0]].Name == expr.Value {
				if len(indices) > 1 {
					c.emitAt(OpMakeOverloaded, expr.Token.Line, expr.Token.Column, indices...)
				} else {
					c.emitAt(OpMakeClosure, expr.Token.Line, expr.Token.Column, indices[0], 0)
				}
				return nil
			}
			if index, found := c.interfaces[strings.ToLower(expr.Value)]; found && int(index) < len(c.chunk.Interfaces) && c.chunk.Interfaces[index].Name == expr.Value {
				c.emitAt(OpCheckInterfaceDeclared, expr.Token.Line, expr.Token.Column, index)
				c.emitAt(OpLoadInterface, expr.Token.Line, expr.Token.Column, c.addConstant(runtime.String{Value: expr.Value}))
				return nil
			}
			if owner, ok := c.typeParamOwner(expr.ParamName()); ok {
				c.emitAt(OpLoadTypeParam, expr.Token.Line, expr.Token.Column, c.addConstant(runtime.String{Value: expr.ParamName()}), c.addConstant(runtime.String{Value: owner}))
				return nil
			}
			if runtime.IsBuiltinErrorClass(expr.Value) {
				c.emitAt(OpLoadErrorClass, expr.Token.Line, expr.Token.Column, c.addConstant(runtime.String{Value: expr.Value}))
				return nil
			}
			if runtime.IsBuiltinTypeName(strings.ToLower(expr.Value)) {
				c.emitConstant(runtime.Type{Name: strings.ToLower(expr.Value)}, expr.Token.Line, expr.Token.Column)
				return nil
			}
			return c.unknownNameError(expr.ParamName())
		}
		if resolved.kind == "local" {
			c.emitAt(OpGetLocal, expr.Token.Line, expr.Token.Column, resolved.slot)
		} else {
			c.emitAt(OpGetGlobal, expr.Token.Line, expr.Token.Column, resolved.slot)
		}
		return nil
	case *ast.InfixExpression:
		if expr.Operator == "instanceof" {
			if err := c.compileExpression(expr.Left); err != nil {
				return err
			}
			typeName, err := typeNameFromExpression(expr.Right)
			if err != nil {
				return err
			}
			c.emitInstanceofTarget(typeName, expr.RightType, expr.Token.Line, expr.Token.Column)
			return nil
		}
		if expr.Operator == "is" || expr.Operator == "is not" {
			if err := c.compileExpression(expr.Left); err != nil {
				return err
			}
			if err := c.compileExpression(expr.Right); err != nil {
				return err
			}
			c.emitAt(OpIdentical, expr.Token.Line, expr.Token.Column)
			if expr.Operator == "is not" {
				c.emitAt(OpNot, expr.Token.Line, expr.Token.Column)
			}
			return nil
		}
		if expr.Operator == "&&" || expr.Operator == "||" {
			return c.compileShortCircuitExpression(expr)
		}
		if expr.Operator == "??" {
			return c.compileNullCoalesceExpression(expr)
		}
		if folded, ok, err := foldConstantBinary(expr.Operator, expr.Left, expr.Right); ok {
			if err != nil {
				return fmt.Errorf("%d:%d: %s", expr.Token.Line, expr.Token.Column, err.Error())
			}
			c.emitConstant(folded, expr.Token.Line, expr.Token.Column)
			return nil
		}
		bothInt := c.staticIntExpr(expr.Left) && c.staticIntExpr(expr.Right)
		bothString := !bothInt && expr.Operator == "+" && c.staticStringExpr(expr.Left) && c.staticStringExpr(expr.Right)
		// `acc + "literal"` (the common string-builder pattern): bake
		// the literal's constant index into a specialised opcode so
		// the runtime only pops one operand instead of two.
		if bothString {
			if rightLit, ok := expr.Right.(*ast.StringLiteral); ok {
				if !isStringLiteral(expr.Left) {
					if err := c.compileExpression(expr.Left); err != nil {
						return err
					}
					constIdx := int64(len(c.chunk.Constants))
					c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: rightLit.Value})
					c.emitAt(OpAddStringConst, expr.Token.Line, expr.Token.Column, constIdx)
					return nil
				}
			}
		}
		if bothInt && (expr.Operator == "+" || expr.Operator == "-") {
			if slot, literal, ok := c.intLocalAndLiteral(expr.Left, expr.Right); ok {
				op := OpLocalAddIntConst
				if expr.Operator == "-" {
					op = OpLocalSubIntConst
				}
				c.emitAt(op, expr.Token.Line, expr.Token.Column, slot, literal)
				return nil
			}
		}
		if err := c.compileExpression(expr.Left); err != nil {
			return err
		}
		if err := c.compileExpression(expr.Right); err != nil {
			return err
		}
		switch expr.Operator {
		case "in":
			c.emitAt(OpContains, expr.Token.Line, expr.Token.Column)
		case "+":
			if bothInt {
				c.emitAt(OpAddInt, expr.Token.Line, expr.Token.Column)
			} else if bothString {
				c.emitAt(OpAddString, expr.Token.Line, expr.Token.Column)
			} else {
				c.emitAt(OpAdd, expr.Token.Line, expr.Token.Column)
			}
		case "-":
			if bothInt {
				c.emitAt(OpSubInt, expr.Token.Line, expr.Token.Column)
			} else {
				c.emitAt(OpSub, expr.Token.Line, expr.Token.Column)
			}
		case "*":
			if bothInt {
				c.emitAt(OpMulInt, expr.Token.Line, expr.Token.Column)
			} else {
				c.emitAt(OpMul, expr.Token.Line, expr.Token.Column)
			}
		case "/":
			c.emitAt(OpDiv, expr.Token.Line, expr.Token.Column)
		case "//":
			c.emitAt(OpIntDiv, expr.Token.Line, expr.Token.Column)
		case "%":
			if bothInt {
				c.emitAt(OpModInt, expr.Token.Line, expr.Token.Column)
			} else {
				c.emitAt(OpMod, expr.Token.Line, expr.Token.Column)
			}
		case "**":
			c.emitAt(OpPow, expr.Token.Line, expr.Token.Column)
		case "==":
			if bothInt {
				c.emitAt(OpEqualInt, expr.Token.Line, expr.Token.Column)
			} else {
				c.emitAt(OpEqual, expr.Token.Line, expr.Token.Column)
			}
		case "!=":
			if bothInt {
				c.emitAt(OpEqualInt, expr.Token.Line, expr.Token.Column)
			} else {
				c.emitAt(OpEqual, expr.Token.Line, expr.Token.Column)
			}
			c.emitAt(OpNot, expr.Token.Line, expr.Token.Column)
		case "<":
			if bothInt {
				c.emitAt(OpLessInt, expr.Token.Line, expr.Token.Column)
			} else {
				c.emitAt(OpLess, expr.Token.Line, expr.Token.Column)
			}
		case "<=":
			if bothInt {
				c.emitAt(OpLessEqualInt, expr.Token.Line, expr.Token.Column)
			} else {
				c.emitAt(OpLessEqual, expr.Token.Line, expr.Token.Column)
			}
		case ">":
			if bothInt {
				c.emitAt(OpGreaterInt, expr.Token.Line, expr.Token.Column)
			} else {
				c.emitAt(OpGreater, expr.Token.Line, expr.Token.Column)
			}
		case ">=":
			if bothInt {
				c.emitAt(OpGreaterEqualInt, expr.Token.Line, expr.Token.Column)
			} else {
				c.emitAt(OpGreaterEqual, expr.Token.Line, expr.Token.Column)
			}
		case "xor":
			c.emitAt(OpBoolXor, expr.Token.Line, expr.Token.Column)
		case "&":
			c.emitAt(OpBitAnd, expr.Token.Line, expr.Token.Column)
		case "|":
			c.emitAt(OpBitOr, expr.Token.Line, expr.Token.Column)
		case "^":
			c.emitAt(OpBitXor, expr.Token.Line, expr.Token.Column)
		case "<<":
			c.emitAt(OpLShift, expr.Token.Line, expr.Token.Column)
		case ">>":
			c.emitAt(OpRShift, expr.Token.Line, expr.Token.Column)
		default:
			return parityErrorf("bytecode compiler does not support operator %q", expr.Operator)
		}
		return nil
	case *ast.PrefixExpression:
		if ast.IsIncrementOperator(expr.Operator) {
			return c.compileIncrement(expr.Right, expr.Operator, true, expr.Token)
		}
		operandExpected := ""
		if expr.Operator == "-" && ast.IsIntegerLiteral(expr) {
			operandExpected = c.currentExpectedType()
		}
		if err := c.compileExpressionWithExpected(expr.Right, operandExpected); err != nil {
			return err
		}
		switch expr.Operator {
		case "!":
			c.emitAt(OpNot, expr.Token.Line, expr.Token.Column)
		case "-":
			c.emitAt(OpNegate, expr.Token.Line, expr.Token.Column)
		case "~":
			c.emitAt(OpBitNot, expr.Token.Line, expr.Token.Column)
		default:
			return parityErrorf("bytecode compiler does not support prefix operator %q", expr.Operator)
		}
		return nil
	case *ast.PostfixExpression:
		return c.compileIncrement(expr.Left, expr.Operator, false, expr.Token)
	case *ast.AssignmentExpression:
		return c.compileAssignmentExpression(expr)
	case *ast.CallExpression:
		defer c.markBranchLiteralArgs(expr.Arguments)()
		if ident, ok := expr.Callee.(*ast.Identifier); ok {
			if ident.Value == "parent" {
				if len(c.classStack) == 0 {
					return fmt.Errorf("parent is only available inside class methods")
				}
				currentClass := c.chunk.Classes[c.classStack[len(c.classStack)-1]]
				isBuiltinErrorParent := isBuiltinErrorClass(currentClass.ParentName) && (currentClass.ParentIndex < 0 || int(currentClass.ParentIndex) >= len(c.chunk.Classes))
				isCrossModuleParent := !isBuiltinErrorParent && (currentClass.ParentIndex < 0 || int(currentClass.ParentIndex) >= len(c.chunk.Classes)) && strings.Contains(currentClass.ParentName, ".")
				if !isBuiltinErrorParent && !isCrossModuleParent && (currentClass.ParentIndex < 0 || int(currentClass.ParentIndex) >= len(c.chunk.Classes)) {
					return fmt.Errorf("%s has no parent class", currentClass.Name)
				}
				if expr.InDestructor {
					if err := c.compileExpression(&ast.Identifier{Token: expr.Token, Value: "this"}); err != nil {
						return err
					}
					c.emitAt(OpCallParentConstructor, expr.Token.Line, expr.Token.Column, c.classStack[len(c.classStack)-1], parentDestructorArgs)
					return nil
				}
				if _, hasSpread := callSpreadIndex(expr.Arguments); hasSpread {
					return c.compileParentConstructorByName(expr)
				}
				var orderedArgs []ast.Expression
				selectedCtor := int64(-1)
				if !isBuiltinErrorParent && !isCrossModuleParent {
					parent := c.chunk.Classes[currentClass.ParentIndex]
					if len(parent.ConstructorIndices) > 0 {
						var err error
						selectedCtor, orderedArgs, err = c.selectFunctionIndicesCallIgnoringReturn(parent.Name, parent.ConstructorIndices, expr.Arguments, 1)
						if c.argumentsDecideOverload(parent.ConstructorIndices, selectedCtor, err, expr.Arguments, 1, false) {
							if orderedArgs = positionalArguments(expr.Arguments); orderedArgs == nil {
								return c.compileParentConstructorByName(expr)
							}
							selectedCtor, err = -1, nil
						}
						if err != nil {
							return err
						}
					} else if c.classExtendsBuiltinError(parent) || c.foreignRootedChain(parent) {
						var err error
						if orderedArgs, err = errorMessageArguments(parent.Name, expr.Arguments); err != nil {
							return err
						}
					} else {
						orderedArgs = positionalArguments(expr.Arguments)
						if orderedArgs == nil && len(expr.Arguments) > 0 {
							return fmt.Errorf("%s constructor does not accept named arguments", parent.Name)
						}
					}
				} else if isBuiltinErrorParent {
					var err error
					if orderedArgs, err = errorMessageArguments(currentClass.ParentName, expr.Arguments); err != nil {
						return err
					}
				} else {
					// Cross-module parent: positional only at compile time;
					// the module loader selects the overload at run time.
					orderedArgs = positionalArguments(expr.Arguments)
					if orderedArgs == nil && len(expr.Arguments) > 0 {
						if isCrossModuleParent {
							return c.compileCrossModuleParentNamed(expr, -1)
						}
						return fmt.Errorf("%s constructor does not accept named arguments", currentClass.ParentName)
					}
				}
				resolved, ok := c.resolveName("this")
				if !ok {
					return fmt.Errorf("parent constructor is only available inside instance methods")
				}
				if resolved.kind == "local" {
					c.emitAt(OpGetLocal, expr.Token.Line, expr.Token.Column, resolved.slot)
				} else {
					c.emitAt(OpGetGlobal, expr.Token.Line, expr.Token.Column, resolved.slot)
				}
				if err := c.compileParentCallArguments(selectedCtor, orderedArgs, expr); err != nil {
					return err
				}
				c.emitPlantIntLiteralArgs(expr, false)
				operands := []int64{c.classStack[len(c.classStack)-1], int64(len(orderedArgs))}
				if selectedCtor >= 0 {
					if chosen := c.chosenByName(c.chunk.Classes[currentClass.ParentIndex].ConstructorIndices, selectedCtor, expr.Arguments); chosen != nil {
						operands = append(operands, chosenArgMeta, selectedCtor)
					}
				}
				c.emitAt(OpCallParentConstructor, expr.Token.Line, expr.Token.Column, operands...)
				return nil
			}
			if ident.Value == "dir" {
				if len(expr.Arguments) != 1 || expr.Arguments[0].Name != nil {
					return parityErrorf("dir(value) expects one positional argument; dir() scope introspection is evaluator/REPL-only")
				}
				// A pure-native module alias is not a VM value, so emit its
				// member list as a compile-time string list. Source-backed
				// aliases ARE global module values: fall through to OpDir so
				// their runtime Exports (the external surface) are listed.
				if arg, ok := expr.Arguments[0].Value.(*ast.Identifier); ok && c.nativeSymbols != nil && !c.sourceModuleAliases[arg.Value] {
					if canonical, isModule := c.moduleAliases[arg.Value]; isModule {
						if names := native.ModuleDirNames(canonical, c.nativeSymbols); names != nil {
							for _, name := range names {
								c.emitConstant(runtime.String{Value: name}, expr.Token.Line, expr.Token.Column)
							}
							c.emitAt(OpBuildList, expr.Token.Line, expr.Token.Column, int64(len(names)))
							return nil
						}
					}
				}
				if err := c.compileExpression(expr.Arguments[0].Value); err != nil {
					return err
				}
				c.emitAt(OpDir, expr.Token.Line, expr.Token.Column)
				return nil
			}
			if ident.Value == "dump" {
				if len(expr.Arguments) != 1 || expr.Arguments[0].Name != nil {
					return fmt.Errorf("dump expects exactly one positional argument")
				}
				if err := c.compileExpression(expr.Arguments[0].Value); err != nil {
					return err
				}
				c.emitAt(OpDump, expr.Token.Line, expr.Token.Column)
				return nil
			}
			if ident.Value == "typeof" {
				if len(expr.Arguments) != 1 || expr.Arguments[0].Name != nil {
					return fmt.Errorf("typeof expects exactly one positional argument")
				}
				if err := c.compileExpression(expr.Arguments[0].Value); err != nil {
					return err
				}
				c.emitAt(OpTypeOf, expr.Token.Line, expr.Token.Column)
				return nil
			}
			if ident.Value == "assert" {
				return c.compileAssertCall(expr)
			}
			if ident.Value == "range" {
				if len(expr.Arguments) < 1 || len(expr.Arguments) > 3 {
					return fmt.Errorf("range expects (n), (start, end), or (start, end, step)")
				}
				for _, arg := range expr.Arguments {
					if arg.Name != nil {
						return fmt.Errorf("range does not accept named arguments")
					}
					if err := c.compileExpression(arg.Value); err != nil {
						return err
					}
				}
				c.emitAt(OpRange, expr.Token.Line, expr.Token.Column, int64(len(expr.Arguments)))
				return nil
			}
			if ident.Value == "zrange" {
				if len(expr.Arguments) < 1 || len(expr.Arguments) > 3 {
					return fmt.Errorf("zrange expects (n), (start, end), or (start, end, step)")
				}
				for _, arg := range expr.Arguments {
					if arg.Name != nil {
						return fmt.Errorf("zrange does not accept named arguments")
					}
					if err := c.compileExpression(arg.Value); err != nil {
						return err
					}
				}
				c.emitAt(OpZRange, expr.Token.Line, expr.Token.Column, int64(len(expr.Arguments)))
				return nil
			}
			if c.namesBuiltinError(ident.Value) {
				if _, hasSpread := callSpreadIndex(expr.Arguments); hasSpread {
					classIndex := int64(len(c.chunk.Constants))
					c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: ident.Value})
					meta, err := c.compileSpreadCallArguments(expr.Arguments, nil)
					if err != nil {
						return err
					}
					operands := append([]int64{classIndex, int64(len(expr.Arguments))}, meta...)
					c.emitAt(OpMakeError, expr.Token.Line, expr.Token.Column, operands...)
					return nil
				}
				if len(expr.Arguments) > 1 {
					return fmt.Errorf("%s expects zero or one argument", ident.Value)
				}
				for _, arg := range expr.Arguments {
					if arg.Name != nil && !strings.EqualFold(arg.Name.Value, "message") {
						return fmt.Errorf("%s has no parameter %s", ident.Value, arg.Name.Value)
					}
					if err := c.compileExpression(arg.Value); err != nil {
						return err
					}
				}
				classIndex := int64(len(c.chunk.Constants))
				c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: ident.Value})
				c.emitAt(OpMakeError, expr.Token.Line, expr.Token.Column, classIndex, int64(len(expr.Arguments)))
				return nil
			}
			/* Class dispatch is case-sensitive at the call site: when
			 * `view(...)` is called we must not bind to a `View`
			 * class. The compiler's internal storage keys are
			 * lowercased but the language distinguishes case. */
			if classIndex, ok := c.classes[strings.ToLower(ident.Value)]; ok && c.chunk.Classes[classIndex].Name == ident.Value && !c.isBoundName(ident.Value) {
				classInfo := c.chunk.Classes[classIndex]
				if _, hasSpread := callSpreadIndex(expr.Arguments); hasSpread {
					return c.compileSpreadConstruction(expr, classIndex)
				}
				var orderedArgs []ast.Expression
				var functionIndex int64
				deferSelection := false
				if len(classInfo.ConstructorIndices) > 0 {
					var bindings map[string]string
					if len(expr.TypeArguments) > 0 && len(classInfo.TypeParameters) > 0 {
						bindings = map[string]string{}
						for i, arg := range expr.TypeArguments {
							if i >= len(classInfo.TypeParameters) {
								break
							}
							if arg != nil {
								bindings[classInfo.TypeParameters[i]] = c.bytecodeTypeNameForParam(arg, nil)
							}
						}
					}
					var err error
					functionIndex, orderedArgs, err = c.selectFunctionIndicesCallBound(classInfo.Name, classInfo.ConstructorIndices, expr.Arguments, 1, false, bindings)
					if err != nil {
						if c.deferredCall == expr {
							// A deferred construction binds its constructor when it runs.
							return c.compileSpreadConstruction(expr, classIndex)
						}
						if !isAmbiguousOverload(err) {
							return err
						}
					}
					if c.argumentsDecideOverload(classInfo.ConstructorIndices, functionIndex, err, expr.Arguments, 1, false) {
						if orderedArgs = positionalArguments(expr.Arguments); orderedArgs == nil {
							return c.compileSpreadConstruction(expr, classIndex)
						}
						deferSelection = true
					}
				} else if c.classExtendsBuiltinError(classInfo) {
					if len(expr.Arguments) > 1 {
						return fmt.Errorf("%s expects zero or one argument", classInfo.Name)
					}
					for _, arg := range expr.Arguments {
						if arg.Name != nil && !strings.EqualFold(arg.Name.Value, "message") {
							return fmt.Errorf("%s has no parameter %s", classInfo.Name, arg.Name.Value)
						}
						orderedArgs = append(orderedArgs, arg.Value)
					}
				} else if len(expr.Arguments) == 1 && expr.Arguments[0].Name != nil && strings.EqualFold(expr.Arguments[0].Name.Value, "message") && c.foreignRootedChain(classInfo) {
					// Whether an imported ancestor is an error class is known only once its module loads.
					orderedArgs = []ast.Expression{expr.Arguments[0].Value}
				} else {
					orderedArgs = positionalArguments(expr.Arguments)
					if orderedArgs == nil && len(expr.Arguments) > 0 {
						return fmt.Errorf("%s constructor does not accept named arguments", classInfo.Name)
					}
				}
				if len(classInfo.ConstructorIndices) > 0 && !deferSelection {
					if err := c.compileOrderedArguments(c.chunk.Functions[functionIndex], orderedArgs, expr.Arguments, 1, expr.Token.Line, expr.Token.Column); err != nil {
						return err
					}
				} else {
					for _, arg := range orderedArgs {
						if err := c.compileExpression(arg); err != nil {
							return err
						}
					}
				}
				// Plant explicit `<TypeArgs>` before construction so the
				// constructor's argument validation sees the caller's bindings.
				c.emitPlantCallTypeBindings(expr, classInfo.TypeParameters)
				c.emitPlantIntLiteralArgs(expr, false)
				operands := append([]int64{classIndex, int64(len(orderedArgs))}, c.chosenByName(classInfo.ConstructorIndices, functionIndex, expr.Arguments)...)
				c.emitAt(OpConstructClass, expr.Token.Line, expr.Token.Column, operands...)
				// Explicit type arguments on the call site (e.g. `Container<T>(...)`)
				// pin the reified bindings on the freshly-constructed instance, so
				// runtime invariance checks against a typed parameter see the
				// caller's intent rather than only those bindings inferred from
				// constructor argument types.
				if len(expr.TypeArguments) > 0 && len(classInfo.TypeParameters) > 0 {
					operands := []int64{0}
					count := int64(0)
					for i, arg := range expr.TypeArguments {
						if i >= len(classInfo.TypeParameters) {
							break
						}
						if arg == nil {
							continue
						}
						paramNameIdx := int64(len(c.chunk.Constants))
						c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: classInfo.TypeParameters[i]})
						typeNameIdx := int64(len(c.chunk.Constants))
						c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: c.bytecodeTypeNameForParam(arg, nil)})
						operands = append(operands, paramNameIdx, typeNameIdx)
						count++
					}
					if count > 0 {
						operands[0] = count
						c.emitAt(OpSetTypeBindings, expr.Token.Line, expr.Token.Column, operands...)
					}
				}
				return nil
			}
			resolved, isVar := c.resolveName(ident.Value)
			typeParamOwner, isTypeParam := "", false
			if !isVar && len(c.funcs[strings.ToLower(ident.Value)]) == 0 {
				typeParamOwner, isTypeParam = c.typeParamOwner(ident.ParamName())
			}
			if isVar || isTypeParam {
				switch {
				case isTypeParam:
					c.emitAt(OpLoadTypeParam, expr.Token.Line, expr.Token.Column, c.addConstant(runtime.String{Value: ident.ParamName()}), c.addConstant(runtime.String{Value: typeParamOwner}), typeParamLoadConstruct)
				case resolved.kind == "local":
					c.emitAt(OpGetLocal, expr.Token.Line, expr.Token.Column, resolved.slot)
				default:
					c.emitAt(OpGetGlobal, expr.Token.Line, expr.Token.Column, resolved.slot)
				}
				c.emitCalleeCheck(expr)
				if _, hasSpread := callSpreadIndex(expr.Arguments); hasSpread {
					meta, err := c.compileSpreadCallArguments(expr.Arguments, nil)
					if err != nil {
						return err
					}
					nameIndex := c.invokeNameConstant(expr)
					operands := append([]int64{nameIndex, int64(len(expr.Arguments))}, meta...)
					c.emitPlantCallTypeArgs(expr)
					c.emitAt(OpMethodCallSpread, expr.Token.Line, expr.Token.Column, operands...)
					return nil
				}
				hasNamedArgs := false
				for _, arg := range expr.Arguments {
					hasNamedArgs = hasNamedArgs || arg.Name != nil
					if err := c.compileExpression(arg.Value); err != nil {
						return err
					}
				}
				nameIndex := c.invokeNameConstant(expr)
				if hasNamedArgs {
					operands := []int64{nameIndex, int64(len(expr.Arguments))}
					for _, arg := range expr.Arguments {
						argNameIndex := int64(-1)
						if arg.Name != nil {
							argNameIndex = int64(len(c.chunk.Constants))
							c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: arg.Name.Value})
						}
						operands = append(operands, argNameIndex)
					}
					c.emitPlantCallTypeArgs(expr)
					c.emitPlantIntLiteralArgs(expr, true)
					c.emitAt(OpMethodCallNamed, expr.Token.Line, expr.Token.Column, operands...)
					return nil
				}
				c.emitPlantCallTypeArgs(expr)
				c.emitPlantIntLiteralArgs(expr, false)
				c.emitAt(OpMethodCall, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
				return nil
			}
			if _, hasSpread := callSpreadIndex(expr.Arguments); hasSpread {
				if indices := c.funcs[strings.ToLower(ident.Value)]; len(indices) > 1 {
					return c.compileOverloadedSpreadCall(indices, expr)
				}
				index, err := c.selectFunctionCallSpread(ident.Value)
				if err != nil {
					return err
				}
				if len(expr.TypeArguments) > 0 {
					return c.compileOverloadedSpreadCall([]int64{index}, expr)
				}
				meta, err := c.compileSpreadCallArguments(expr.Arguments, c.sharedArgumentHints([]int64{index}, expr.Arguments, 0))
				if err != nil {
					return err
				}
				operands := append([]int64{index, int64(len(expr.Arguments))}, meta...)
				c.emitAt(OpCallSpread, expr.Token.Line, expr.Token.Column, operands...)
				return nil
			}
			index, orderedArgs, err := c.selectFunctionCall(ident.Value, expr.Arguments, 0)
			indices := c.funcs[strings.ToLower(ident.Value)]
			if c.argumentsDecideOverload(indices, index, err, expr.Arguments, 0, true) {
				return c.compileRuntimeOverloadedCall(indices, expr)
			}
			if err != nil {
				return err
			}
			if err := c.compileOrderedArguments(c.chunk.Functions[index], orderedArgs, expr.Arguments, 0, expr.Token.Line, expr.Token.Column); err != nil {
				return err
			}
			c.emitPlantCallTypeBindings(expr, c.chunk.Functions[index].TypeParameters)
			if mask, names := c.provenArgMask(c.chunk.Functions[index], orderedArgs); mask != 0 && c.signatureCompiled[index] {
				operands := []int64{index, int64(len(orderedArgs)), mask}
				c.provenSites = append(c.provenSites, provenCallSite{operands: operands, names: names})
				c.emitAt(OpCall, expr.Token.Line, expr.Token.Column, operands...)
				return nil
			}
			c.emitAt(OpCall, expr.Token.Line, expr.Token.Column, index, int64(len(orderedArgs)))
			return nil
		}
		if selector, ok := expr.Callee.(*ast.SelectorExpression); ok && selector.Parenthesized {
			/* `(obj.fn)(args)` invokes the value of obj.fn rather
			 * than dispatching as a method call on obj. Compile
			 * the selector as a value, push args, OpMethodCall
			 * __invoke. */
			if _, hasSpread := callSpreadIndex(expr.Arguments); hasSpread {
				if err := c.compileExpression(expr.Callee); err != nil {
					return err
				}
				c.emitCalleeCheck(expr)
				meta, err := c.compileSpreadCallArguments(expr.Arguments, nil)
				if err != nil {
					return err
				}
				nameIndex := c.invokeNameConstant(expr)
				operands := append([]int64{nameIndex, int64(len(expr.Arguments))}, meta...)
				c.emitPlantCallTypeArgs(expr)
				c.emitAt(OpMethodCallSpread, expr.Token.Line, expr.Token.Column, operands...)
				return nil
			}
			if err := c.compileExpression(expr.Callee); err != nil {
				return err
			}
			c.emitCalleeCheck(expr)
			hasNamedArgs := false
			for _, arg := range expr.Arguments {
				hasNamedArgs = hasNamedArgs || arg.Name != nil
				if err := c.compileExpression(arg.Value); err != nil {
					return err
				}
			}
			nameIndex := c.invokeNameConstant(expr)
			if hasNamedArgs {
				operands := []int64{nameIndex, int64(len(expr.Arguments))}
				for _, arg := range expr.Arguments {
					argNameIndex := int64(-1)
					if arg.Name != nil {
						argNameIndex = int64(len(c.chunk.Constants))
						c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: arg.Name.Value})
					}
					operands = append(operands, argNameIndex)
				}
				c.emitPlantCallTypeArgs(expr)
				c.emitPlantIntLiteralArgs(expr, true)
				c.emitAt(OpMethodCallNamed, expr.Token.Line, expr.Token.Column, operands...)
				return nil
			}
			c.emitPlantCallTypeArgs(expr)
			c.emitPlantIntLiteralArgs(expr, false)
			c.emitAt(OpMethodCall, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
			return nil
		}
		if selector, ok := expr.Callee.(*ast.SelectorExpression); ok {
			if object, ok := selector.Object.(*ast.Identifier); ok && object.Value == "parent" {
				if len(c.classStack) == 0 {
					return fmt.Errorf("parent is only available inside class methods")
				}
				currentClass := c.chunk.Classes[c.classStack[len(c.classStack)-1]]
				isCrossModuleParent := (currentClass.ParentIndex < 0 || int(currentClass.ParentIndex) >= len(c.chunk.Classes)) && strings.Contains(currentClass.ParentName, ".")
				if !isCrossModuleParent && (currentClass.ParentIndex < 0 || int(currentClass.ParentIndex) >= len(c.chunk.Classes)) {
					return fmt.Errorf("%s has no parent class", currentClass.Name)
				}
				var orderedArgs []ast.Expression
				selectedMethod := int64(-1)
				var chosenByName []int64
				crossModuleAncestor := ""
				if !isCrossModuleParent {
					parent := c.chunk.Classes[currentClass.ParentIndex]
					indices, ok := c.lookupMethod(parent, selector.Name.Value)
					if !ok {
						// Method may live in a cross-module ancestor above this
						// same-chunk parent; defer overload selection to runtime.
						if qualified, boundary := c.crossModuleBoundary(parent); boundary {
							crossModuleAncestor = qualified
						} else if crossModuleAncestor = c.importedInterfaceOf(parent); crossModuleAncestor == "" {
							return fmt.Errorf("unknown parent method %s.%s", parent.Name, selector.Name.Value)
						}
					} else {
						if _, spread := callSpreadIndex(expr.Arguments); spread {
							return c.compileParentMethodSpread(expr, selector.Name.Value)
						}
						var err error
						selectedMethod, orderedArgs, err = c.selectFunctionIndicesCall(selector.Name.Value, indices, expr.Arguments, 1)
						if _, foreignAncestor := c.crossModuleBoundary(parent); foreignAncestor || c.methodArgumentsDecide(indices, selectedMethod, err, expr.Arguments, 1) || c.typedNamedOverload(indices, expr) {
							if orderedArgs = positionalArguments(expr.Arguments); orderedArgs == nil {
								return c.compileCrossModuleParentNamed(expr, c.addConstant(runtime.String{Value: selector.Name.Value}))
							}
							selectedMethod, err = -1, nil
						}
						if err != nil {
							return err
						}
						chosenByName = c.chosenByName(indices, selectedMethod, expr.Arguments)
					}
				}
				if isCrossModuleParent || crossModuleAncestor != "" {
					if _, spread := callSpreadIndex(expr.Arguments); spread {
						return c.compileParentMethodSpread(expr, selector.Name.Value)
					}
					// Cross-module parent method: positional args; overload
					// selection runs in the parent module's VM at runtime.
					orderedArgs = positionalArguments(expr.Arguments)
					if orderedArgs == nil && len(expr.Arguments) > 0 {
						return c.compileCrossModuleParentNamed(expr, c.addConstant(runtime.String{Value: selector.Name.Value}))
					}
				}
				resolved, ok := c.resolveName("this")
				if !ok {
					return fmt.Errorf("parent method is only available inside instance methods")
				}
				if resolved.kind == "local" {
					c.emitAt(OpGetLocal, expr.Token.Line, expr.Token.Column, resolved.slot)
				} else {
					c.emitAt(OpGetGlobal, expr.Token.Line, expr.Token.Column, resolved.slot)
				}
				if crossModuleAncestor != "" || isCrossModuleParent {
					selectedMethod = -1
				}
				if err := c.compileParentCallArguments(selectedMethod, orderedArgs, expr); err != nil {
					return err
				}
				nameIndex := int64(len(c.chunk.Constants))
				c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: selector.Name.Value})
				c.emitPlantCallTypeArgs(expr)
				c.emitPlantIntLiteralArgs(expr, false)
				operands := append([]int64{c.classStack[len(c.classStack)-1], nameIndex, int64(len(orderedArgs))}, chosenByName...)
				c.emitAt(OpCallParentMethod, expr.Token.Line, expr.Token.Column, operands...)
				return nil
			}
			if object, ok := selector.Object.(*ast.Identifier); ok {
				if _, resolvedName := c.resolveName(object.Value); !resolvedName {
					if classIndex, ok := c.classes[strings.ToLower(object.Value)]; ok && c.chunk.Classes[classIndex].Name == object.Value && !c.namedCallToInheritedStatic(classIndex, selector.Name.Value, expr.Arguments, len(expr.TypeArguments) > 0) {
						indices, ok := c.lookupStaticMethod(c.chunk.Classes[classIndex], selector.Name.Value)
						if _, hasSpread := callSpreadIndex(expr.Arguments); hasSpread {
							var hints []string
							if _, foreignAncestor := c.crossModuleBoundary(c.chunk.Classes[classIndex]); !foreignAncestor {
								hints = c.sharedArgumentHints(indices, expr.Arguments, 0)
							}
							meta, err := c.compileSpreadCallArguments(expr.Arguments, hints)
							if err != nil {
								return err
							}
							nameIndex := int64(len(c.chunk.Constants))
							c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: selector.Name.Value})
							operands := append([]int64{classIndex, nameIndex, int64(len(expr.Arguments))}, meta...)
							c.emitPlantCallTypeArgs(expr)
							c.emitPlantSpreadLiterals(expr)
							c.emitAt(OpCallStaticMethodSpread, expr.Token.Line, expr.Token.Column, operands...)
							return nil
						}
						var orderedArgs []ast.Expression
						var functionIndex int64
						var err error
						resolvedStatic := false
						var chosenByName []int64
						if ok {
							functionIndex, orderedArgs, err = c.selectFunctionIndicesCall(selector.Name.Value, indices, expr.Arguments, 0)
							_, foreignAncestor := c.crossModuleBoundary(c.chunk.Classes[classIndex])
							deferred := (foreignAncestor || c.methodArgumentsDecide(indices, functionIndex, err, expr.Arguments, 0)) && positionalArguments(expr.Arguments) != nil
							if err != nil && !deferred {
								return err
							}
							if deferred {
								orderedArgs = positionalArguments(expr.Arguments)
								for _, arg := range orderedArgs {
									if err := c.compileExpression(arg); err != nil {
										return err
									}
								}
							} else if err := c.compileOrderedArguments(c.chunk.Functions[functionIndex], orderedArgs, expr.Arguments, 0, expr.Token.Line, expr.Token.Column); err != nil {
								return err
							} else {
								resolvedStatic = !foreignAncestor
								chosenByName = c.chosenByName(indices, functionIndex, expr.Arguments)
							}
						} else {
							orderedArgs = make([]ast.Expression, 0, len(expr.Arguments))
							for _, arg := range expr.Arguments {
								orderedArgs = append(orderedArgs, arg.Value)
							}
							for _, arg := range orderedArgs {
								if err := c.compileExpression(arg); err != nil {
									return err
								}
							}
						}
						nameIndex := int64(len(c.chunk.Constants))
						c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: selector.Name.Value})
						c.emitPlantCallTypeArgs(expr)
						if resolvedStatic && len(expr.TypeArguments) == 0 {
							c.recordStaticCallSite(classIndex, nameIndex, selector.Name.Value, len(orderedArgs), functionIndex, chosenByName != nil)
						} else if !resolvedStatic {
							c.emitPlantIntLiteralArgs(expr, false)
						}
						operands := append([]int64{classIndex, nameIndex, int64(len(orderedArgs))}, chosenByName...)
						c.emitAt(OpCallStaticMethod, expr.Token.Line, expr.Token.Column, operands...)
						return nil
					}
					if enumConstIndex, ok := c.enums[strings.ToLower(object.Value)]; ok {
						c.emitEnumValue(enumConstIndex, expr.Token.Line, expr.Token.Column)
						for _, arg := range expr.Arguments {
							if err := c.compileExpression(arg.Value); err != nil {
								return err
							}
						}
						nameIndex := int64(len(c.chunk.Constants))
						c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: selector.Name.Value})
						c.emitPlantCallTypeArgs(expr)
						c.emitAt(OpMethodCall, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
						return nil
					}
				}
			}
			if module, name, ok := selectorName(expr.Callee); ok {
				canonical := c.canonicalModule(module)
				if isBytecodeCallableModule(canonical) && !isDualNameSourceModule(canonical) {
					// resolveName uses the *original* identifier so a local
					// variable shadowing the alias still wins over module
					// dispatch (the established precedence).
					if _, resolved := c.resolveName(module); !resolved {
						return c.compileBuiltinCall(expr, canonical, name)
					}
				}
			}
			hasNamedMethodArgs := false
			for _, arg := range expr.Arguments {
				if arg.Name != nil {
					hasNamedMethodArgs = true
					break
				}
			}
			_, hasSpreadMethodArg := callSpreadIndex(expr.Arguments)
			if !selector.Optional && !hasNamedMethodArgs && !hasSpreadMethodArg {
				if fnIndex, ok := c.staticallyResolveMethodCall(selector, expr.Arguments); ok {
					if err := c.compileExpression(selector.Object); err != nil {
						return err
					}
					if err := c.compileOrderedArguments(c.chunk.Functions[fnIndex], positionalArguments(expr.Arguments), nil, 1, expr.Token.Line, expr.Token.Column); err != nil {
						return err
					}
					c.emitPlantCallTypeBindings(expr, c.chunk.Functions[fnIndex].TypeParameters)
					c.emitAt(OpCallResolvedMethod, expr.Token.Line, expr.Token.Column, fnIndex, int64(len(expr.Arguments)))
					return nil
				}
			}
			if hasNamedMethodArgs {
				if positional, ok := c.positionalPrimitiveCall(expr, selector); ok {
					if c.deferredCall == expr {
						c.deferredCall = positional
					}
					return c.compileExpression(positional)
				}
			}
			receiverStart := len(c.chunk.Instructions)
			if err := c.compileExpression(selector.Object); err != nil {
				return err
			}
			if c.importAliasReceiver(selector) {
				c.emitImportedMemberCheck(expr, selector.Name.Value)
			}
			argsStart := len(c.chunk.Instructions)
			var optionalJump int
			if selector.Optional {
				optionalJump = c.emitJump(OpOptionalChain, expr.Token.Line, expr.Token.Column)
			}
			if _, hasSpread := callSpreadIndex(expr.Arguments); hasSpread {
				meta, err := c.compileSpreadCallArguments(expr.Arguments, nil)
				if err != nil {
					return err
				}
				nameIndex := int64(len(c.chunk.Constants))
				c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: selector.Name.Value})
				operands := append([]int64{nameIndex, int64(len(expr.Arguments))}, meta...)
				c.emitPlantCallTypeArgs(expr)
				c.emitPlantSpreadLiterals(expr)
				c.emitAt(OpMethodCallSpread, expr.Token.Line, expr.Token.Column, operands...)
				if selector.Optional {
					c.patchJump(optionalJump)
				}
				return nil
			}
			literalHints := c.methodLiteralHints(selector, expr.Arguments)
			for i, arg := range expr.Arguments {
				if err := c.compileExpressionWithExpected(arg.Value, literalHints[i]); err != nil {
					return err
				}
			}
			nameIndex := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: selector.Name.Value})
			if hasNamedMethodArgs {
				operands := []int64{nameIndex, int64(len(expr.Arguments))}
				for _, arg := range expr.Arguments {
					argNameIndex := int64(-1)
					if arg.Name != nil {
						argNameIndex = int64(len(c.chunk.Constants))
						c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: arg.Name.Value})
					}
					operands = append(operands, argNameIndex)
				}
				c.emitPlantIntLiteralArgs(expr, true)
				c.emitPlantCallTypeArgs(expr)
				c.emitAt(OpMethodCallNamed, expr.Token.Line, expr.Token.Column, operands...)
				if selector.Optional {
					c.patchJump(optionalJump)
				}
				return nil
			}
			c.emitPlantIntLiteralArgs(expr, false)
			c.emitPlantCallTypeArgs(expr)
			if c.importAliasReceiver(selector) && len(expr.TypeArguments) == 0 {
				c.emitAt(OpCallImported, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
			} else if c.importedMemberReceiver(selector, receiverStart, argsStart) && len(expr.TypeArguments) == 0 {
				c.chunk.Instructions[argsStart-1].Op = OpGetImportedMember
				c.emitAt(OpCallImportedStatic, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
			} else if c.recordMethodCallSite(selector, expr, nameIndex) {
				c.emitAt(OpMethodCall, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
			} else if id := hotPrimitiveMethodID(selector.Name.Value, len(expr.Arguments)); id != 0 && len(expr.TypeArguments) == 0 {
				if fused, slot, ok := c.fusablePrimReceiver(receiverStart, argsStart, len(expr.Arguments)); ok && c.deferredCall != expr {
					c.chunk.Instructions = append(c.chunk.Instructions[:receiverStart], c.chunk.Instructions[receiverStart+1:]...)
					c.emitAt(fused, expr.Token.Line, expr.Token.Column, slot, nameIndex, int64(len(expr.Arguments)), id)
				} else {
					c.emitAt(OpPrimMethod, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)), id)
				}
			} else {
				c.emitAt(OpMethodCall, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
			}
			if selector.Optional {
				c.patchJump(optionalJump)
			}
			return nil
		}
		if _, hasSpread := callSpreadIndex(expr.Arguments); hasSpread {
			if err := c.compileExpression(expr.Callee); err != nil {
				return err
			}
			c.emitCalleeCheck(expr)
			meta, err := c.compileSpreadCallArguments(expr.Arguments, nil)
			if err != nil {
				return err
			}
			nameIndex := c.invokeNameConstant(expr)
			operands := append([]int64{nameIndex, int64(len(expr.Arguments))}, meta...)
			c.emitPlantCallTypeArgs(expr)
			c.emitAt(OpMethodCallSpread, expr.Token.Line, expr.Token.Column, operands...)
			return nil
		}
		if err := c.compileExpression(expr.Callee); err != nil {
			return err
		}
		c.emitCalleeCheck(expr)
		hasNamedArgs := false
		for _, arg := range expr.Arguments {
			hasNamedArgs = hasNamedArgs || arg.Name != nil
			if err := c.compileExpression(arg.Value); err != nil {
				return err
			}
		}
		nameIndex := c.invokeNameConstant(expr)
		if hasNamedArgs {
			operands := []int64{nameIndex, int64(len(expr.Arguments))}
			for _, arg := range expr.Arguments {
				argNameIndex := int64(-1)
				if arg.Name != nil {
					argNameIndex = int64(len(c.chunk.Constants))
					c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: arg.Name.Value})
				}
				operands = append(operands, argNameIndex)
			}
			c.emitPlantCallTypeArgs(expr)
			c.emitPlantIntLiteralArgs(expr, true)
			c.emitAt(OpMethodCallNamed, expr.Token.Line, expr.Token.Column, operands...)
			return nil
		}
		c.emitPlantCallTypeArgs(expr)
		c.emitPlantIntLiteralArgs(expr, false)
		c.emitAt(OpMethodCall, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
		return nil
	case *ast.SelectorExpression:
		if expr.Name.Value == "type" && !expr.Optional {
			if ident, ok := expr.Object.(*ast.Identifier); ok {
				if c.compileCompositeAliasType(expr, ident) {
					return nil
				}
				if builtin, ok := c.fromImportedBuiltinAlias(ident.Value); ok {
					c.emitConstant(runtime.Type{Name: builtin}, expr.Token.Line, expr.Token.Column)
					return nil
				}
				if _, resolvedName := c.resolveName(ident.Value); !resolvedName {
					if owner, isTypeParam := c.typeParamOwner(ident.ParamName()); isTypeParam {
						c.emitAt(OpLoadTypeParam, expr.Token.Line, expr.Token.Column, c.addConstant(runtime.String{Value: ident.ParamName()}), c.addConstant(runtime.String{Value: owner}), typeParamLoadTypeOf)
						return nil
					}
					if target, isAlias := c.aliasTypeTarget(ident); isAlias {
						return c.compileExpression(&ast.SelectorExpression{Token: expr.Token, Object: target, Name: expr.Name})
					}
					if enumConstIndex, ok := c.enums[strings.ToLower(ident.Value)]; ok && c.namesEnum(enumConstIndex, ident.Value) {
						c.emitEnumValue(enumConstIndex, expr.Token.Line, expr.Token.Column)
						c.emitAt(OpTypeOf, expr.Token.Line, expr.Token.Column)
						return nil
					}
					if !c.namesUnresolvedDeclaration(ident.Value) {
						return c.unknownNameError(ident.ParamName())
					}
					if !c.namesFunctionDeclaration(ident.Value) {
						if classIndex, ok := c.classes[strings.ToLower(ident.Value)]; ok && int(classIndex) < len(c.chunk.Classes) && c.chunk.Classes[classIndex].Name == ident.Value {
							c.emitAt(OpCheckClassDeclared, expr.Token.Line, expr.Token.Column, classIndex)
						}
						if ifaceIndex, ok := c.interfaces[strings.ToLower(ident.Value)]; ok && int(ifaceIndex) < len(c.chunk.Interfaces) && c.chunk.Interfaces[ifaceIndex].Name == ident.Value {
							c.emitAt(OpCheckInterfaceDeclared, expr.Token.Line, expr.Token.Column, ifaceIndex)
						}
						c.emitConstant(runtime.Type{Name: ident.Value}, expr.Token.Line, expr.Token.Column)
						return nil
					}
				}
			}
			if c.compileModuleAliasType(expr) {
				return nil
			}
			// Resolved variable or non-identifier: evaluate and get type at runtime.
			if err := c.compileExpression(expr.Object); err != nil {
				return err
			}
			if c.namesImportedType(expr.Object) {
				c.emitAt(OpTypeOf, expr.Token.Line, expr.Token.Column, typeOfNamedType)
			} else {
				c.emitAt(OpTypeOf, expr.Token.Line, expr.Token.Column)
			}
			return nil
		}
		if !expr.Optional {
			if object, ok := expr.Object.(*ast.Identifier); ok {
				if _, resolvedName := c.resolveName(object.Value); !resolvedName {
					if classIndex, ok := c.classes[strings.ToLower(object.Value)]; ok && c.chunk.Classes[classIndex].Name == object.Value {
						nameIndex := int64(len(c.chunk.Constants))
						c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: expr.Name.Value})
						c.emitAt(OpGetStaticValue, expr.Token.Line, expr.Token.Column, classIndex, nameIndex)
						return nil
					}
					if enumConstIndex, ok := c.enums[strings.ToLower(object.Value)]; ok {
						c.emitEnumValue(enumConstIndex, expr.Token.Line, expr.Token.Column)
						nameIndex := int64(len(c.chunk.Constants))
						c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: expr.Name.Value})
						c.emitAt(OpGetField, expr.Token.Line, expr.Token.Column, nameIndex)
						return nil
					}
					// Native modules are not runtime values, so a member used as a value gets a dedicated push.
					if _, imported := c.moduleAliases[object.Value]; imported {
						canonical := c.canonicalModule(object.Value)
						if native.IsNativeModule(canonical) {
							canonicalIdx := int64(len(c.chunk.Constants))
							c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: canonical})
							nameIdx := int64(len(c.chunk.Constants))
							c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: expr.Name.Value})
							c.emitAt(OpNativeValue, expr.Token.Line, expr.Token.Column, canonicalIdx, nameIdx)
							return nil
						}
					}
				}
			}
		}
		if err := c.compileExpression(expr.Object); err != nil {
			return err
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: expr.Name.Value})
		if expr.Optional {
			endJump := c.emitJump(OpOptionalChain, expr.Token.Line, expr.Token.Column)
			c.emitAt(OpGetField, expr.Token.Line, expr.Token.Column, nameIndex)
			c.patchJump(endJump)
		} else if c.namesBuiltinType(expr.Object) {
			c.emitAt(OpGetField, expr.Token.Line, expr.Token.Column, nameIndex, getFieldTypeNamespace)
		} else {
			c.emitAt(OpGetField, expr.Token.Line, expr.Token.Column, nameIndex)
		}
		return nil
	case *ast.CastExpression:
		if err := c.compileExpression(expr.Value); err != nil {
			return err
		}
		target := c.bytecodeTypeNameForParam(expr.Type, nil)
		plainPrimitive := int64(0)
		switch target {
		case "int":
			plainPrimitive = castCodeInt
		case "bool":
			plainPrimitive = castCodeBool
		case "float":
			plainPrimitive = castCodeFloat
		case "string":
			plainPrimitive = castCodeString
		}
		index := c.addConstant(runtime.String{Value: target})
		if classParams := c.castClassTypeParams(expr.Type); classParams != "" {
			c.emitAt(OpCast, expr.Token.Line, expr.Token.Column, index, plainPrimitive, c.addConstant(runtime.String{Value: classParams}))
			return nil
		}
		c.emitAt(OpCast, expr.Token.Line, expr.Token.Column, index, plainPrimitive)
		return nil
	case *ast.MatchExpression:
		return c.compileMatchExpression(expr)
	case *ast.FunctionLiteral:
		return c.compileFunctionLiteral(expr)
	case *ast.AwaitExpression:
		if err := c.compileExpression(expr.Value); err != nil {
			return err
		}
		c.emitAt(OpAwait, expr.Token.Line, expr.Token.Column)
		return nil
	case *ast.TernaryExpression:
		return c.compileTernaryExpression(expr)
	default:
		return parityErrorf("bytecode compiler does not support %T yet", expr)
	}
}

func (c *Compiler) compileTernaryExpression(node *ast.TernaryExpression) error {
	mark := c.takeBranchMark()
	jumpFalsePos, err := c.compileConditionAndJumpIfFalse(node.Condition, node.Token.Line, node.Token.Column)
	if err != nil {
		return err
	}
	expected := c.currentExpectedType()
	c.literalMark = mark
	if err := c.compileExpressionWithExpected(node.ThenExpr, expected); err != nil {
		return err
	}
	jumpPos := c.emitJump(OpJump, node.Token.Line, node.Token.Column)
	c.patchJump(jumpFalsePos)
	c.literalMark = mark
	if err := c.compileExpressionWithExpected(node.ElseExpr, expected); err != nil {
		return err
	}
	c.patchJump(jumpPos)
	return nil
}

// freeVarSet walks an AST node collecting identifiers that are used but not
// declared within the subtree. Nested function literals are handled: their own
// free variables are propagated up unless they are locally shadowed.
type freeVarSet struct {
	defined map[string]bool
	free    map[string]bool
	// sameFrame skips nested function bodies, collecting only names the scanned code reads directly.
	sameFrame bool
}

func newFreeVarSet(params []ast.Parameter) *freeVarSet {
	s := &freeVarSet{defined: map[string]bool{}, free: map[string]bool{}}
	for _, p := range params {
		if p.Name != nil {
			// Identifiers in Geblang are case-sensitive (locals are
			// looked up by exact name in the enclosing scope). The
			// scanner used to lowercase here, which silently
			// dropped captured upvalues whose names contained
			// uppercase letters - the closure body then emitted
			// `OpGetLocal <outer-slot>` that, at runtime, indexed
			// into the closure's own locals frame at the wrong slot.
			s.defined[p.Name.Value] = true
		}
	}
	return s
}

// scanFunction scans a body and parameter defaults; each default sees only earlier parameters.
func (s *freeVarSet) scanFunction(params []ast.Parameter, body *ast.BlockStatement) {
	s.scanBlock(body)
	all := s.defined
	for k, param := range params {
		if param.Default == nil {
			continue
		}
		s.defined = map[string]bool{}
		for _, earlier := range params[:k] {
			if earlier.Name != nil {
				s.defined[earlier.Name.Value] = true
			}
		}
		s.scanExpr(param.Default)
	}
	s.defined = all
}

func (s *freeVarSet) scanBlock(block *ast.BlockStatement) {
	if block == nil {
		return
	}
	outer := s.defined
	s.defined = make(map[string]bool, len(outer))
	for name := range outer {
		s.defined[name] = true
	}
	defer func() { s.defined = outer }()
	for _, name := range block.FunctionNames() {
		s.defined[name] = true
	}
	for _, stmt := range block.Statements {
		s.scanStatement(stmt)
	}
}

func (s *freeVarSet) scanStatement(stmt ast.Statement) {
	if stmt == nil {
		return
	}
	switch stmt := stmt.(type) {
	case *ast.DeclarationStatement:
		if stmt.Value != nil {
			s.scanExpr(stmt.Value)
		}
		if stmt.Name != nil {
			s.defined[stmt.Name.Value] = true
		}
	case *ast.DestructuringStatement:
		s.scanExpr(stmt.Value)
		for _, name := range stmt.Names {
			if name == nil {
				continue
			}
			if stmt.Define {
				s.defined[name.Value] = true
			} else {
				s.scanExpr(name)
			}
		}
	case *ast.ReturnStatement:
		if stmt.Value != nil {
			s.scanExpr(stmt.Value)
		}
	case *ast.YieldStatement:
		if stmt.Value != nil {
			s.scanExpr(stmt.Value)
		}
	case *ast.ExpressionStatement:
		s.scanExpr(stmt.Expression)
	case *ast.DelStatement:
		if stmt.Target != nil {
			s.scanExpr(stmt.Target)
		}
	case *ast.IfStatement:
		s.scanExpr(stmt.Condition)
		s.scanBlock(stmt.Consequence)
		for _, branch := range stmt.ElseIfs {
			s.scanExpr(branch.Condition)
			s.scanBlock(branch.Body)
		}
		s.scanBlock(stmt.Alternative)
	case *ast.WhileStatement:
		s.scanExpr(stmt.Condition)
		s.scanBlock(stmt.Body)
	case *ast.ForStatement:
		outer := s.defined
		s.defined = make(map[string]bool, len(outer))
		for name := range outer {
			s.defined[name] = true
		}
		defer func() { s.defined = outer }()
		s.scanStatement(stmt.Init)
		s.scanExpr(stmt.Condition)
		s.scanStatement(stmt.Update)
		s.scanExpr(stmt.Iterable)
		if stmt.VarName != nil {
			s.defined[stmt.VarName.Value] = true
		}
		for _, v := range stmt.VarNames {
			if v != nil {
				s.defined[v.Value] = true
			}
		}
		s.scanExpr(stmt.Step)
		s.scanBlock(stmt.Body)
	case *ast.TryStatement:
		s.scanBlock(stmt.Body)
		for _, catch := range stmt.Catches {
			if catch.Name != nil {
				inner := &freeVarSet{defined: map[string]bool{catch.Name.Value: true}, free: map[string]bool{}, sameFrame: s.sameFrame}
				for k := range s.defined {
					inner.defined[k] = true
				}
				inner.scanBlock(catch.Body)
				for name := range inner.free {
					if !s.defined[name] {
						s.free[name] = true
					}
				}
			} else {
				s.scanBlock(catch.Body)
			}
		}
		s.scanBlock(stmt.Finally)
	case *ast.FunctionStatement:
		if stmt.Name != nil {
			s.defined[stmt.Name.Value] = true
		}
		if s.sameFrame {
			return
		}
		inner := newFreeVarSet(stmt.Parameters)
		inner.scanFunction(stmt.Parameters, stmt.Body)
		for name := range inner.free {
			if !s.defined[name] {
				s.free[name] = true
			}
		}
	case *ast.SimpleStatement:
		s.scanExpr(stmt.Value)
	case *ast.MatchStatement:
		s.scanExpr(stmt.Expr)
		for _, mc := range stmt.Cases {
			s.scanMatchCase(mc)
		}
	case *ast.SelectStatement:
		for _, sc := range stmt.Cases {
			s.scanExpr(sc.Channel)
			if sc.Kind == "send" {
				s.scanExpr(sc.Value)
			}
			// A recv binding is a fresh local scoped to its case body.
			if sc.Kind == "recv" && sc.Binding != "" {
				inner := &freeVarSet{defined: map[string]bool{sc.Binding: true}, free: map[string]bool{}, sameFrame: s.sameFrame}
				for k := range s.defined {
					inner.defined[k] = true
				}
				inner.scanBlock(sc.Body)
				for name := range inner.free {
					if !s.defined[name] {
						s.free[name] = true
					}
				}
			} else {
				s.scanBlock(sc.Body)
			}
		}
		s.scanBlock(stmt.Default)
	case *ast.ClassStatement:
		if stmt.Name != nil {
			s.defined[stmt.Name.Value] = true
		}
	case *ast.WithStatement:
		s.scanExpr(stmt.Value)
		if stmt.Name != nil {
			inner := &freeVarSet{defined: map[string]bool{stmt.Name.Value: true}, free: map[string]bool{}, sameFrame: s.sameFrame}
			for k := range s.defined {
				inner.defined[k] = true
			}
			inner.scanBlock(stmt.Body)
			for name := range inner.free {
				if !s.defined[name] {
					s.free[name] = true
				}
			}
		} else {
			s.scanBlock(stmt.Body)
		}
	}
}

// captureReflectLocals makes a body with a computed reflect lookup capture every local it could name.
func (c *Compiler) captureReflectLocals(scanner *freeVarSet) {
	if !scanner.free[reflectAllLocals] {
		return
	}
	for _, name := range c.visibleLocals() {
		scanner.free[name] = true
	}
}

// reflectAllLocals marks a body whose computed reflect.function/class name may read any local in scope.
const reflectAllLocals = "<reflect-locals>"

// scanReflectLookup records the locals a reflect.function/class name lookup can read, since the name is not an identifier.
func (s *freeVarSet) scanReflectLookup(call *ast.CallExpression) {
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || len(call.Arguments) != 1 || (selector.Name.Value != "function" && selector.Name.Value != "class") {
		return
	}
	if _, ok := selector.Object.(*ast.Identifier); !ok {
		return
	}
	if literal, ok := call.Arguments[0].Value.(*ast.StringLiteral); ok {
		if !strings.Contains(literal.Value, ".") && !s.defined[literal.Value] {
			s.free[literal.Value] = true
		}
		return
	}
	s.free[reflectAllLocals] = true
}

func (s *freeVarSet) scanExpr(expr ast.Expression) {
	if expr == nil {
		return
	}
	switch expr := expr.(type) {
	case *ast.Identifier:
		name := expr.Value
		if name == "parent" && !s.defined["this"] {
			s.free["this"] = true
		}
		if !s.defined[name] {
			s.free[name] = true
		}
	case *ast.FunctionLiteral:
		if s.sameFrame {
			return
		}
		inner := newFreeVarSet(expr.Parameters)
		inner.scanFunction(expr.Parameters, expr.Body)
		for name := range inner.free {
			if !s.defined[name] {
				s.free[name] = true
			}
		}
	case *ast.InfixExpression:
		s.scanExpr(expr.Left)
		s.scanExpr(expr.Right)
	case *ast.PrefixExpression:
		s.scanExpr(expr.Right)
	case *ast.PostfixExpression:
		s.scanExpr(expr.Left)
	case *ast.AssignmentExpression:
		s.scanExpr(expr.Left)
		s.scanExpr(expr.Value)
	case *ast.CallExpression:
		s.scanReflectLookup(expr)
		s.scanExpr(expr.Callee)
		for _, arg := range expr.Arguments {
			s.scanExpr(arg.Value)
		}
	case *ast.SelectorExpression:
		s.scanExpr(expr.Object)
	case *ast.IndexExpression:
		s.scanExpr(expr.Left)
		s.scanExpr(expr.Index)
	case *ast.ListLiteral:
		for _, el := range expr.Elements {
			s.scanExpr(el)
		}
	case *ast.DictLiteral:
		for _, entry := range expr.Entries {
			s.scanExpr(entry.Key)
			s.scanExpr(entry.Value)
		}
	case *ast.SetLiteral:
		for _, el := range expr.Elements {
			s.scanExpr(el)
		}
	case *ast.RangeExpression:
		s.scanExpr(expr.Start)
		s.scanExpr(expr.End)
		s.scanExpr(expr.Step)
	case *ast.MatchExpression:
		s.scanExpr(expr.Expr)
		for _, mc := range expr.Cases {
			s.scanMatchCase(mc)
		}
	case *ast.SpreadExpression:
		s.scanExpr(expr.Value)
	case *ast.CastExpression:
		s.scanExpr(expr.Value)
	case *ast.AwaitExpression:
		s.scanExpr(expr.Value)
	case *ast.TernaryExpression:
		s.scanExpr(expr.Condition)
		s.scanExpr(expr.ThenExpr)
		s.scanExpr(expr.ElseExpr)
	case *ast.InterpolatedString:
		for _, part := range expr.Parts {
			s.scanExpr(part)
		}
	case *ast.FormattedInterpolation:
		s.scanExpr(expr.Value)
	case *ast.PipeExpression:
		s.scanExpr(expr.Left)
		s.scanExpr(expr.Right)
	case *ast.PartialExpression:
		s.scanExpr(expr.Callee)
		for _, arg := range expr.Arguments {
			if !arg.Hole {
				s.scanExpr(arg.Value)
			}
		}
	case *ast.ListComprehension:
		s.scanExpr(desugarListComprehension(expr))
	case *ast.SetComprehension:
		s.scanExpr(desugarSetComprehension(expr))
	case *ast.DictComprehension:
		s.scanExpr(desugarDictComprehension(expr))
	case *ast.GeneratorComprehension:
		s.scanExpr(ast.LowerGeneratorComprehension(expr))
	case *ast.IterableSource:
		s.scanExpr(expr.Value)
	}
}

// scanMatchCase covers Alternates and list-pattern literal bindings that the Pattern/Guard/Value/Body scan missed.
func (s *freeVarSet) scanMatchCase(mc ast.MatchCase) {
	s.scanExpr(mc.Pattern)
	s.scanExpr(mc.Guard)
	s.scanExpr(mc.Value)
	s.scanBlock(mc.Body)
	for _, alt := range mc.Alternates {
		if ident, ok := alt.(*ast.Identifier); ok {
			s.scanCaseName(ident.Token, ident.Value)
			continue
		}
		s.scanExpr(alt)
	}
	if leaves, ok := ast.CaseNameLeaves(mc.Type); ok && mc.Name == nil {
		for _, leaf := range leaves {
			s.scanCaseName(leaf.Token, leaf.Name)
		}
	}
	if mc.ListPattern != nil {
		for _, binding := range mc.ListPattern.Bindings {
			s.scanExpr(binding.Literal)
		}
	}
}

// scanCaseName records the head of a bare case name, which compiles to a read of that binding.
func (s *freeVarSet) scanCaseName(tok token.Token, name string) {
	head, _, _ := strings.Cut(name, ".")
	s.scanExpr(&ast.Identifier{Token: tok, Value: head})
}

func (c *Compiler) compileFunctionLiteral(expr *ast.FunctionLiteral) error {
	return c.compileFunctionLiteralAt(expr, -1)
}

// compileFunctionLiteralAt compiles expr into a fresh function slot, or into reserved when it is not negative.
func (c *Compiler) compileFunctionLiteralAt(expr *ast.FunctionLiteral, reserved int64) error {

	// Collect free variables: identifiers used in body not declared as params.
	scanner := newFreeVarSet(expr.Parameters)
	scanner.scanFunction(expr.Parameters, expr.Body)
	c.captureReflectLocals(scanner)

	// Resolve which free variables are local upvalues vs. globals.
	type upvalueCapture struct {
		name      string
		outerSlot int64
		declared  *ast.TypeRef
	}
	var captures []upvalueCapture
	for name := range scanner.free {
		b, ok := c.resolveCaptureName(name)
		if !ok || b.kind != "local" {
			continue
		}
		captures = append(captures, upvalueCapture{name: name, outerSlot: b.slot, declared: b.declared})
	}
	// Sort for deterministic slot assignment.
	for i := 1; i < len(captures); i++ {
		for j := i; j > 0 && captures[j].name < captures[j-1].name; j-- {
			captures[j], captures[j-1] = captures[j-1], captures[j]
		}
	}

	index := reserved
	if index < 0 {
		name := "<closure>"
		if expr.Inline {
			name = inlineFrameName
		}
		index = c.declareFunction(name)
	}
	c.chunk.Functions[index].DefLine = int64(expr.Token.Line)
	c.chunk.Functions[index].DefColumn = int64(expr.Token.Column)
	skipJump := c.emitJump(OpJump, expr.Token.Line, expr.Token.Column)
	entry := int64(len(c.chunk.Instructions))
	c.pushScope()
	c.pushFunctionLocals()

	// Allocate upvalue slots first (indices 0..N-1 in ParamSlots).
	upvalueCount := int64(len(captures))
	paramSlots := make([]int64, 0, upvalueCount+int64(len(expr.Parameters)))
	paramNames := make([]string, 0, cap(paramSlots))
	paramDisplayNames := make([]string, 0, cap(paramSlots))
	paramTypes := make([]string, 0, cap(paramSlots))
	paramDisplayTypes := make([]string, 0, cap(paramSlots))
	defaultConstants := make([]int64, 0, cap(paramSlots))

	for _, cap := range captures {
		slot := c.defineTypedLocal(cap.name, "", cap.declared)
		paramSlots = append(paramSlots, slot)
		paramNames = append(paramNames, cap.name)
		paramDisplayNames = append(paramDisplayNames, cap.name)
		paramTypes = append(paramTypes, "")
		paramDisplayTypes = append(paramDisplayTypes, "any")
		defaultConstants = append(defaultConstants, -1)
	}

	// Allocate parameter slots.
	preParams := maps.Clone(c.scopes[len(c.scopes)-1])
	var computed []computedDefault
	var constSlots []int64
	for _, param := range expr.Parameters {
		if param.Name == nil {
			c.popFunctionLocals()
			c.popScope()
			return fmt.Errorf("function literal parameter has no name")
		}
		slot := c.defineTypedLocal(param.Name.Value, c.bytecodeTypeName(param.Type), c.parameterDeclaredType(param))
		c.markParamChecked(param)
		if param.Const {
			constSlots = append(constSlots, slot)
		}
		paramSlots = append(paramSlots, slot)
		paramNames = append(paramNames, strings.ToLower(param.Name.Value))
		paramDisplayNames = append(paramDisplayNames, param.Name.Value)
		paramTypes = append(paramTypes, c.bytecodeTypeNameForParam(param.Type, nil))
		paramDisplayTypes = append(paramDisplayTypes, c.declaredTypeName(param.Type))
		if param.Default == nil {
			defaultConstants = append(defaultConstants, -1)
			continue
		}
		defaultIndex, isComputed := c.parameterDefaultConstant(param.Default, param.Type)
		if isComputed {
			computed = append(computed, computedDefault{paramIndex: len(paramSlots) - 1, slot: slot, expr: param.Default})
		}
		defaultConstants = append(defaultConstants, defaultIndex)
	}

	fn := &c.chunk.Functions[index]
	fn.Entry = entry
	fn.ParameterEntry = entry
	fn.ParamNames = paramNames
	fn.ParamDisplayNames = paramDisplayNames
	fn.ParamSlots = paramSlots
	fn.ParamTypes = paramTypes
	fn.ParamDisplayTypes = paramDisplayTypes
	fn.ReturnType = c.bytecodeReturnType(expr.ReturnType)
	fn.ReturnCheckType = c.bytecodeReturnCheckType(expr.ReturnType)
	fn.OuterTypeParameters = c.enclosingTypeParameters()
	fn.DefaultConstants = defaultConstants
	fn.UpvalueCount = upvalueCount
	fn.Variadic = len(expr.Parameters) > 0 && expr.Parameters[len(expr.Parameters)-1].Variadic
	fn.IsGenerator = ast.BlockContainsYield(expr.Body)
	// An async function containing yield is a generator, not a task.
	fn.Async = expr.Async && !fn.IsGenerator

	c.literalDepth++
	defer func() { c.literalDepth-- }()
	c.inFunc++
	c.returnTypes = append(c.returnTypes, c.expectedTypeName(expr.ReturnType))
	c.yieldTypes = append(c.yieldTypes, c.yieldTypeFor(expr.ReturnType))
	defer func() { c.yieldTypes = c.yieldTypes[:len(c.yieldTypes)-1] }()
	// Isolate finalizers (see compileFunctionWithPrologue).
	savedLoops, savedFinalizers := c.loops, c.finalizers
	c.loops, c.finalizers = nil, nil
	defer func() { c.loops, c.finalizers = savedLoops, savedFinalizers }()
	savedExpected := c.expectedTypes
	c.expectedTypes = nil
	defer func() { c.expectedTypes = savedExpected }()
	if err := c.compileComputedDefaults(index, expr.Parameters, computed, preParams); err != nil {
		c.inFunc--
		c.returnTypes = c.returnTypes[:len(c.returnTypes)-1]
		c.popFunctionLocals()
		c.popScope()
		return err
	}
	for _, slot := range constSlots {
		c.emitAt(OpFreezeLocal, expr.Token.Line, expr.Token.Column, slot)
	}
	c.emitCollectionParameterBindings(index, expr.Parameters, expr.Token.Line, expr.Token.Column)
	if err := c.compileBlock(expr.Body); err != nil {
		c.inFunc--
		c.returnTypes = c.returnTypes[:len(c.returnTypes)-1]
		c.popFunctionLocals()
		c.popScope()
		return err
	}
	c.emitConstant(runtime.Null{}, expr.Token.Line, expr.Token.Column)
	c.emitAt(OpReturn, expr.Token.Line, expr.Token.Column)
	c.chunk.Functions[index].LocalCount = c.popFunctionLocals()
	c.inFunc--
	c.returnTypes = c.returnTypes[:len(c.returnTypes)-1]
	c.popScope()
	c.patchJump(skipJump)

	// Emit OpMakeClosure: [funcIndex, N, outerSlot0, ..., outerSlotN-1].
	operands := make([]int64, 0, 2+len(captures))
	operands = append(operands, index, upvalueCount)
	for _, cap := range captures {
		operands = append(operands, cap.outerSlot)
	}
	c.emitAt(OpMakeClosure, expr.Token.Line, expr.Token.Column, operands...)
	return nil
}

func (c *Compiler) compileShortCircuitExpression(expr *ast.InfixExpression) error {
	if err := c.compileExpression(expr.Left); err != nil {
		return err
	}
	if expr.Operator == "&&" {
		falseJump := c.emitJump(OpJumpIfFalse, expr.Token.Line, expr.Token.Column)
		if err := c.compileExpression(expr.Right); err != nil {
			return err
		}
		rightFalseJump := c.emitJump(OpJumpIfFalse, expr.Token.Line, expr.Token.Column)
		c.emitConstant(runtime.Bool{Value: true}, expr.Token.Line, expr.Token.Column)
		endJump := c.emitJump(OpJump, expr.Token.Line, expr.Token.Column)
		c.patchJump(falseJump)
		c.patchJump(rightFalseJump)
		c.emitConstant(runtime.Bool{Value: false}, expr.Token.Line, expr.Token.Column)
		c.patchJump(endJump)
		return nil
	}
	rightJump := c.emitJump(OpJumpIfFalse, expr.Token.Line, expr.Token.Column)
	c.emitConstant(runtime.Bool{Value: true}, expr.Token.Line, expr.Token.Column)
	endJump := c.emitJump(OpJump, expr.Token.Line, expr.Token.Column)
	c.patchJump(rightJump)
	if err := c.compileExpression(expr.Right); err != nil {
		return err
	}
	rightFalseJump := c.emitJump(OpJumpIfFalse, expr.Token.Line, expr.Token.Column)
	c.emitConstant(runtime.Bool{Value: true}, expr.Token.Line, expr.Token.Column)
	rightEndJump := c.emitJump(OpJump, expr.Token.Line, expr.Token.Column)
	c.patchJump(rightFalseJump)
	c.emitConstant(runtime.Bool{Value: false}, expr.Token.Line, expr.Token.Column)
	c.patchJump(endJump)
	c.patchJump(rightEndJump)
	return nil
}

// compileBranchedFieldStore gives the field's numeric type only to a value taken from an integer-literal result branch.
func (c *Compiler) compileBranchedFieldStore(receiver int64, value ast.Expression, nameIndex int64, line, column int) error {
	c.emitAt(OpGetLocal, line, column, receiver)
	slot := c.allocateLocal()
	c.emitLiteralMark(value, slot, false)
	c.literalMark = slot + 1
	if err := c.compileExpression(value); err != nil {
		return err
	}
	c.emitAt(OpGetLocal, line, column, slot)
	plain := c.emitJump(OpJumpIfFalse, line, column)
	c.emitAt(OpSetField, line, column, nameIndex, setFieldIntLiteral)
	end := c.emitJump(OpJump, line, column)
	c.patchJump(plain)
	c.emitAt(OpSetField, line, column, nameIndex)
	c.patchJump(end)
	return nil
}

func (c *Compiler) compileNullCoalesceExpression(expr *ast.InfixExpression) error {
	mark := c.takeBranchMark()
	expected := c.currentExpectedType()
	c.literalMark = mark
	if err := c.compileExpressionWithExpected(expr.Left, expected); err != nil {
		return err
	}
	// If left is non-null, jump past right side (leaving left on stack).
	endJump := c.emitJump(OpNullCoalesce, expr.Token.Line, expr.Token.Column)
	// Left was null: pop it, then evaluate right side.
	c.literalMark = mark
	if err := c.compileExpressionWithExpected(expr.Right, expected); err != nil {
		return err
	}
	c.patchJump(endJump)
	return nil
}

// validateNativeNamedArgs rejects at compile time the named arguments a native call would reject when bound at run time.
func validateNativeNamedArgs(module, name string, args []ast.CallArgument) error {
	if native.ForwardsNamedArgs(module, name) {
		return nil
	}
	bargs := make([]argbinding.Arg, len(args))
	for i, arg := range args {
		if arg.Name != nil {
			bargs[i].Name = arg.Name.Value
		}
	}
	sig, ok := native.NativeCallSignature(module, name, bargs)
	for _, arg := range args {
		if arg.Name == nil {
			continue
		}
		if !ok {
			return fmt.Errorf("named arguments are only supported for Geblang functions and methods (%s.%s)", module, name)
		}
		known := false
		for _, param := range sig.ParamNames {
			if strings.EqualFold(param, arg.Name.Value) {
				known = true
				break
			}
		}
		if !known {
			return fmt.Errorf("%s has no parameter %s", name, arg.Name.Value)
		}
	}
	return nil
}

// validateNativeArity rejects at compile time a positional native call whose argument count does not fit the catalog signature.
func validateNativeArity(module, name string, args []ast.CallArgument) error {
	if native.ForwardsNamedArgs(module, name) {
		return nil
	}
	if fits, ok := native.NativeArityFits(module, name, len(args)); !ok || fits {
		return nil
	}
	sig, _ := native.NativeSignature(module, name)
	return fmt.Errorf("%s.%s(%s) does not accept %d argument(s)", module, name, strings.Join(sig.ParamNames, ", "), len(args))
}

func hasNamedCallArgument(args []ast.CallArgument) bool {
	for _, arg := range args {
		if arg.Name != nil {
			return true
		}
	}
	return false
}

func (c *Compiler) compileBuiltinCall(expr *ast.CallExpression, module, name string) error {
	if module == "reflect" {
		return c.compileReflectCall(expr, name)
	}
	_, hasSpread := callSpreadIndex(expr.Arguments)
	switch {
	case hasSpread && isSingleArgumentOpcodeBuiltin(module, name):
		// A spread call keeps native argument checking rather than the single-argument opcode.
		return c.compileNativeSpreadCall(expr, module, name)
	case module == "io" && name == "println":
		args, err := c.singleBuiltinArgument(expr, module, name)
		if err != nil {
			return err
		}
		if err := c.compileExpression(args[0]); err != nil {
			return err
		}
		c.emitAt(OpPrintln, expr.Token.Line, expr.Token.Column)
		c.emitDisplayResult(expr)
		return nil
	case module == "io" && (name == "print" || name == "stdoutWrite"):
		args, err := c.singleBuiltinArgument(expr, module, name)
		if err != nil {
			return err
		}
		if err := c.compileExpression(args[0]); err != nil {
			return err
		}
		if name == "stdoutWrite" {
			c.emitAt(OpPrint, expr.Token.Line, expr.Token.Column, c.addConstant(runtime.String{Value: expr.Callee.String() + " expects a string argument"}))
		} else {
			c.emitAt(OpPrint, expr.Token.Line, expr.Token.Column)
		}
		c.emitDisplayResult(expr)
		return nil
	case module == "sys" && name == "exit":
		args, err := c.singleBuiltinArgument(expr, module, name)
		if err != nil {
			return err
		}
		if err := c.compileExpression(args[0]); err != nil {
			return err
		}
		c.emitAt(OpExit, expr.Token.Line, expr.Token.Column)
		return nil
	case native.ModuleInterfaces(module)[name] != nil:
		// Arguments stay unevaluated, as the evaluator rejects the callee first.
		c.emitAt(OpNativeValue, expr.Token.Line, expr.Token.Column, c.addConstant(runtime.String{Value: module}), c.addConstant(runtime.String{Value: name}))
		c.emitAt(OpMethodCall, expr.Token.Line, expr.Token.Column, c.invokeNameConstant(expr), 0)
		return nil
	case native.IsPureBuiltin(module, name), isStatefulBytecodeBuiltin(module, name):
		if hasSpread {
			return c.compileNativeSpreadCall(expr, module, name)
		}
		hasNamedArgs := false
		for _, arg := range expr.Arguments {
			if arg.Name != nil {
				hasNamedArgs = true
			}
			if err := c.compileExpression(arg.Value); err != nil {
				return err
			}
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: module + "." + name})
		if !hasNamedArgs {
			if err := validateNativeArity(module, name, expr.Arguments); err != nil {
				return err
			}
			c.emitAt(OpNativeCall, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
			return nil
		}
		if err := validateNativeNamedArgs(module, name, expr.Arguments); err != nil {
			return err
		}
		operands := []int64{nameIndex, int64(len(expr.Arguments))}
		for _, arg := range expr.Arguments {
			argName := ""
			if arg.Name != nil {
				argName = arg.Name.Value
			}
			argNameIndex := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: argName})
			operands = append(operands, argNameIndex)
		}
		c.emitAt(OpNativeCallNamed, expr.Token.Line, expr.Token.Column, operands...)
		return nil
	case native.ModuleClasses(module)[name] != nil && !hasNamedCallArgument(expr.Arguments):
		canonicalIdx := c.addConstant(runtime.String{Value: module})
		nameIdx := c.addConstant(runtime.String{Value: name})
		c.emitAt(OpNativeValue, expr.Token.Line, expr.Token.Column, canonicalIdx, nameIdx)
		for _, arg := range expr.Arguments {
			if err := c.compileExpression(arg.Value); err != nil {
				return err
			}
		}
		c.emitAt(OpMethodCall, expr.Token.Line, expr.Token.Column, c.invokeNameConstant(expr), int64(len(expr.Arguments)))
		return nil
	case !native.IsKnownBuiltinMember(module, name):
		c.compileUnknownBuiltinCall(expr, module, name)
		return nil
	default:
		return parityErrorf("bytecode compiler does not support %s.%s; use --disable-vm to run with the tree-walking evaluator", module, name)
	}
}

// compileUnknownBuiltinCall throws the evaluator's error before any argument is evaluated.
func (c *Compiler) compileUnknownBuiltinCall(expr *ast.CallExpression, module, name string) {
	line, col := expr.Token.Line, expr.Token.Column
	c.emitConstant(runtime.String{Value: "unknown function " + module + "." + name}, line, col)
	c.emitAt(OpMakeError, line, col, c.addConstant(runtime.String{Value: "RuntimeError"}), 1)
	c.emitAt(OpThrow, line, col)
	c.emitConstant(runtime.Null{}, line, col)
}

func (c *Compiler) compileReflectCall(expr *ast.CallExpression, name string) error {
	switch name {
	case "function", "class", "interface":
		if len(expr.Arguments) != 1 {
			return fmt.Errorf("reflect.%s expects exactly one argument", name)
		}
		if literal, ok := expr.Arguments[0].Value.(*ast.StringLiteral); ok {
			value, handled, err := c.reflectNamedTarget(expr, name)
			if err != nil {
				return err
			}
			if !strings.Contains(literal.Value, ".") && c.reflectNameIsBound(name, literal.Value) && !c.isTopLevelVariable(literal.Value) {
				// The bound value itself, as the evaluator's environment lookup yields it.
				if err := c.compileExpression(&ast.Identifier{Token: literal.Token, Value: literal.Value}); err != nil {
					return err
				}
				c.emitConstant(runtime.Null{}, expr.Token.Line, expr.Token.Column)
				c.emitConstant(runtime.String{Value: literal.Value}, expr.Token.Line, expr.Token.Column)
				nameIndex := int64(len(c.chunk.Constants))
				c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "reflect." + name})
				c.emitAt(OpNativeCall, expr.Token.Line, expr.Token.Column, nameIndex, 3)
				return nil
			}
			if handled && name == "function" {
				c.emitConstant(value, expr.Token.Line, expr.Token.Column)
				return nil
			}
			// Qualified `module.export` form goes through the
			// compile-time lookup helper; bare names fall through
			// to the runtime native call so the VM's FindClassByName
			// can resolve them across loaded modules.
			if strings.Contains(literal.Value, ".") {
				argc, err := c.compileReflectQualifiedLookup(expr, name)
				if err != nil {
					return err
				}
				// argc==0 means the helper already pushed the result (a Null
				// for an unknown module, matching the evaluator's env-miss).
				if argc == 0 {
					return nil
				}
				nameIndex := int64(len(c.chunk.Constants))
				c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "reflect." + name})
				c.emitAt(OpNativeCall, expr.Token.Line, expr.Token.Column, nameIndex, int64(argc))
				return nil
			}
			c.emitConstant(runtime.String{Value: literal.Value}, expr.Token.Line, expr.Token.Column)
			nameIndex := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "reflect." + name})
			c.emitAt(OpNativeCall, expr.Token.Line, expr.Token.Column, nameIndex, 1)
			return nil
		}
		if err := c.compileExpression(expr.Arguments[0].Value); err != nil {
			return err
		}
		argc, err := c.emitReflectLocals(expr)
		if err != nil {
			return err
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "reflect." + name})
		c.emitAt(OpNativeCall, expr.Token.Line, expr.Token.Column, nameIndex, argc)
		return nil
	case "module":
		argc, err := c.compileReflectModuleLookup(expr)
		if err != nil {
			return err
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "reflect.module"})
		c.emitAt(OpNativeCall, expr.Token.Line, expr.Token.Column, nameIndex, argc)
		return nil
	case "method", "staticMethod", "getField", "setField", "reaches", "resolveClass", "typeParameters", "parentType", "resolveEnum", "enumCases", "enumBacking":
		for _, arg := range expr.Arguments {
			if err := c.compileExpression(arg.Value); err != nil {
				return err
			}
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "reflect." + name})
		c.emitAt(OpNativeCall, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
		return nil
	case "decorators", "hasDecorator", "decorator", "parameters", "returnType", "functionName", "returnClass", "parentClass", "isBuiltin", "doc", "docs", "typeOf", "location", "fields", "methods", "staticMethods", "parent", "interfaces", "className", "constructors", "typeBindings", "interfaceMethods", "interfaceParents":
		if name == "fields" && len(expr.Arguments) == 2 {
			if arg := expr.Arguments[1]; arg.Name != nil && arg.Name.Value != "inherited" {
				return fmt.Errorf("fields has no parameter %s", arg.Name.Value)
			}
		} else if reflectSingleValueCall(name) && len(expr.Arguments) != 1 {
			return fmt.Errorf("reflect.%s expects value", name)
		}
		if name == "decorators" && len(expr.Arguments) != 1 && len(expr.Arguments) != 2 {
			return fmt.Errorf("reflect.decorators expects value and optional decorator name")
		}
		if len(expr.Arguments) != 2 && name != "decorators" && !reflectSingleValueCall(name) {
			return fmt.Errorf("reflect.%s expects value and decorator name", name)
		}
		if name == "typeOf" || name == "interfaceMethods" || name == "interfaceParents" {
			if err := c.compileExpression(expr.Arguments[0].Value); err != nil {
				return err
			}
		} else {
			if err := c.compileReflectTargetArgument(expr.Arguments[0].Value); err != nil {
				return err
			}
		}
		for _, arg := range expr.Arguments[1:] {
			if err := c.compileExpression(arg.Value); err != nil {
				return err
			}
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "reflect." + name})
		c.emitAt(OpNativeCall, expr.Token.Line, expr.Token.Column, nameIndex, int64(len(expr.Arguments)))
		return nil
	case "exports":
		if len(expr.Arguments) != 1 {
			return fmt.Errorf("reflect.exports expects module")
		}
		if err := c.compileExpression(expr.Arguments[0].Value); err != nil {
			return err
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "reflect.exports"})
		c.emitAt(OpNativeCall, expr.Token.Line, expr.Token.Column, nameIndex, 1)
		return nil
	case "classes":
		if len(expr.Arguments) != 0 {
			return fmt.Errorf("reflect.classes takes no arguments")
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "reflect.classes"})
		c.emitAt(OpNativeCall, expr.Token.Line, expr.Token.Column, nameIndex, 0)
		return nil
	default:
		return parityErrorf("bytecode compiler does not support reflect.%s", name)
	}
}

func reflectSingleValueCall(name string) bool {
	switch name {
	case "parameters", "returnType", "functionName", "returnClass", "parentClass", "isBuiltin", "doc", "docs", "typeOf", "location", "fields", "methods", "staticMethods", "parent", "interfaces", "className", "constructors", "typeBindings", "interfaceMethods", "interfaceParents":
		return true
	default:
		return false
	}
}

// emitReflectLocals passes the locals in scope by name, since a computed name reads them at runtime; it returns the argument count.
func (c *Compiler) emitReflectLocals(expr *ast.CallExpression) (int64, error) {
	locals := c.visibleLocals()
	modules := c.bodyNativeAliases()
	if len(locals)+len(modules) == 0 {
		return 1, nil
	}
	for _, alias := range modules {
		c.emitConstant(runtime.String{Value: alias}, expr.Token.Line, expr.Token.Column)
		c.emitModuleValue(c.moduleAliases[alias], expr.Token.Line, expr.Token.Column)
	}
	for _, local := range locals {
		c.emitConstant(runtime.String{Value: local}, expr.Token.Line, expr.Token.Column)
		if err := c.compileExpression(&ast.Identifier{Token: expr.Token, Value: local}); err != nil {
			return 0, err
		}
	}
	c.emitAt(OpBuildDict, expr.Token.Line, expr.Token.Column, int64(len(locals)+len(modules)))
	return 2, nil
}

func (c *Compiler) compileReflectModuleLookup(expr *ast.CallExpression) (int64, error) {
	if len(expr.Arguments) != 1 {
		return 0, fmt.Errorf("reflect.module expects exactly one argument")
	}
	if literal, ok := expr.Arguments[0].Value.(*ast.StringLiteral); ok && !strings.Contains(literal.Value, ".") {
		if _, bound := c.resolveName(literal.Value); !bound {
			if canonical, isModule := c.moduleAliases[literal.Value]; isModule {
				c.emitModuleValue(canonical, expr.Token.Line, expr.Token.Column)
				c.emitConstant(runtime.String{Value: literal.Value}, expr.Token.Line, expr.Token.Column)
				return 2, nil
			}
		}
	}
	if err := c.compileExpression(expr.Arguments[0].Value); err != nil {
		return 0, err
	}
	return c.emitReflectLocals(expr)
}

// emitModuleValue emits an OpLoadModuleValue for the canonical module name.
func (c *Compiler) emitModuleValue(canonical string, line int, column int) {
	index := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: canonical})
	c.emitAt(OpLoadModuleValue, line, column, index)
}

// reflectFunctionTarget finds a declared function by its exact name; the table is keyed case-insensitively.
func (c *Compiler) reflectFunctionTarget(name string) (runtime.DecoratorTarget, bool) {
	target, ok := c.reflectFuncs[strings.ToLower(name)]
	if !ok || target.Function == nil || target.Function.Name != name {
		return runtime.DecoratorTarget{}, false
	}
	return target, true
}

// reflectClassTarget finds a declared class by its exact name; the table is keyed case-insensitively.
func (c *Compiler) reflectClassTarget(name string) (runtime.DecoratorTarget, bool) {
	target, ok := c.reflectClasses[strings.ToLower(name)]
	if !ok || target.Class == nil || target.Class.Name != name {
		return runtime.DecoratorTarget{}, false
	}
	return target, true
}

func (c *Compiler) compileReflectTargetArgument(expr ast.Expression) error {
	if target, ok, err := c.reflectTargetFromExpression(expr); ok || err != nil {
		if err != nil {
			return err
		}
		line, column := expressionLocation(expr)
		c.emitConstant(target, line, column)
		return nil
	}
	return c.compileExpression(expr)
}

func (c *Compiler) reflectTargetFromExpression(expr ast.Expression) (runtime.DecoratorTarget, bool, error) {
	if ident, ok := expr.(*ast.Identifier); ok {
		if target, ok := c.reflectFunctionTarget(ident.Value); ok {
			if err := validateReflectDecorators(target.Decorators); err != nil {
				return runtime.DecoratorTarget{}, false, err
			}
			return target, true, nil
		}
		if target, ok := c.reflectClassTarget(ident.Value); ok {
			if err := validateReflectDecorators(target.Decorators); err != nil {
				return runtime.DecoratorTarget{}, false, err
			}
			return target, true, nil
		}
	}
	if call, ok := expr.(*ast.CallExpression); ok {
		if module, name, ok := selectorName(call.Callee); ok && module == "reflect" {
			switch name {
			case "function", "class":
				// A value argument (e.g. an instance) resolves only at runtime.
				if len(call.Arguments) != 1 {
					return runtime.DecoratorTarget{}, false, nil
				}
				if _, ok := call.Arguments[0].Value.(*ast.StringLiteral); !ok {
					return runtime.DecoratorTarget{}, false, nil
				}
				target, handled, err := c.reflectNamedTarget(call, name)
				if err != nil {
					return runtime.DecoratorTarget{}, true, err
				}
				if !handled {
					return runtime.DecoratorTarget{}, false, nil
				}
				if targetValue, ok := target.(runtime.DecoratorTarget); ok {
					return targetValue, true, nil
				}
				return runtime.DecoratorTarget{}, false, nil
			case "method", "staticMethod":
				return runtime.DecoratorTarget{}, false, nil
			}
		}
	}
	return runtime.DecoratorTarget{}, false, nil
}

// reflectNameIsBound reports whether reflect.function or reflect.class should resolve name to the value it compiles to.
func (c *Compiler) reflectNameIsBound(lookup, name string) bool {
	if lookup == "function" {
		return c.namesFunctionValue(name)
	}
	if _, ok := c.resolveName(name); ok {
		return true
	}
	if _, ok := c.reflectClassTarget(name); ok {
		return false
	}
	_, ok := c.reflectFunctionTarget(name)
	return ok
}

// isTopLevelVariable reports a top-level variable, which may still be unset, so its lookup resolves at runtime as in the evaluator.
func (c *Compiler) isTopLevelVariable(name string) bool {
	resolved, ok := c.resolveName(name)
	return ok && resolved.kind == "global" && c.globalDeclKinds[name].kind == "var"
}

// namesFunctionValue reports whether name, exactly as written, compiles to a value: a binding in scope or a top-level function.
func (c *Compiler) namesFunctionValue(name string) bool {
	if _, ok := c.resolveName(name); ok {
		return true
	}
	indices, ok := c.funcs[strings.ToLower(name)]
	return ok && len(indices) > 0 && int(indices[0]) < len(c.chunk.Functions) && c.chunk.Functions[indices[0]].Name == name
}

func (c *Compiler) reflectNamedTarget(expr *ast.CallExpression, name string) (runtime.Value, bool, error) {
	if len(expr.Arguments) != 1 {
		return nil, false, fmt.Errorf("reflect.%s expects exactly one name", name)
	}
	nameLiteral, ok := expr.Arguments[0].Value.(*ast.StringLiteral)
	if !ok {
		return nil, false, fmt.Errorf("reflect.%s name must be a string literal in bytecode", name)
	}
	if strings.Contains(nameLiteral.Value, ".") {
		return nil, false, nil
	}
	switch name {
	case "function":
		target, ok := c.reflectFunctionTarget(nameLiteral.Value)
		if !ok {
			// Fall through to the runtime path so the VM can look
			// up the function in another loaded module via the
			// module loader.
			return nil, false, nil
		}
		if err := validateReflectDecorators(target.Decorators); err != nil {
			return nil, false, err
		}
		return target, true, nil
	case "class":
		target, ok := c.reflectClassTarget(nameLiteral.Value)
		if !ok {
			// Fall through to the runtime path so the VM's
			// FindClassByName can resolve classes declared in
			// other loaded modules.
			return nil, false, nil
		}
		if err := validateReflectDecorators(target.Decorators); err != nil {
			return nil, false, err
		}
		return target, true, nil
	case "interface":
		return nil, false, nil
	default:
		return nil, false, fmt.Errorf("unsupported reflect lookup %s", name)
	}
}

func (c *Compiler) compileReflectQualifiedLookup(expr *ast.CallExpression, name string) (int, error) {
	if len(expr.Arguments) != 1 {
		return 0, fmt.Errorf("reflect.%s expects exactly one name", name)
	}
	nameLiteral, ok := expr.Arguments[0].Value.(*ast.StringLiteral)
	if !ok {
		return 0, fmt.Errorf("reflect.%s name must be a string literal in bytecode", name)
	}
	moduleName, exportName, ok := strings.Cut(nameLiteral.Value, ".")
	if !ok || moduleName == "" || exportName == "" {
		return 0, fmt.Errorf("reflect.%s bytecode qualified name must be module.export", name)
	}
	// Multi-dot names match the evaluator: canonical classes resolve at runtime, functions are unknown.
	if strings.Contains(exportName, ".") {
		if name == "class" || name == "interface" {
			c.emitConstant(runtime.String{Value: nameLiteral.Value}, expr.Token.Line, expr.Token.Column)
			return 1, nil
		}
		c.emitConstant(runtime.Null{}, expr.Token.Line, expr.Token.Column)
		return 0, nil
	}
	resolved, ok := c.resolveName(moduleName)
	if !ok {
		// Native modules carry no global slot; load the module value so the
		// runtime reads module.Exports[export], as the evaluator does.
		if canonical, isModule := c.moduleAliases[moduleName]; isModule {
			c.emitModuleValue(canonical, expr.Token.Line, expr.Token.Column)
			c.emitConstant(runtime.String{Value: exportName}, expr.Token.Line, expr.Token.Column)
			c.emitConstant(runtime.String{Value: nameLiteral.Value}, expr.Token.Line, expr.Token.Column)
			return 3, nil
		}
		// The prefix may name a class or function, which the runtime rejects as not a module like the evaluator.
		c.emitConstant(runtime.String{Value: nameLiteral.Value}, expr.Token.Line, expr.Token.Column)
		return 1, nil
	}
	if resolved.kind == "local" {
		c.emitAt(OpGetLocal, expr.Token.Line, expr.Token.Column, resolved.slot)
	} else {
		c.emitAt(OpGetGlobal, expr.Token.Line, expr.Token.Column, resolved.slot)
	}
	c.emitConstant(runtime.String{Value: exportName}, expr.Token.Line, expr.Token.Column)
	c.emitConstant(runtime.String{Value: nameLiteral.Value}, expr.Token.Line, expr.Token.Column)
	return 3, nil
}

func (c *Compiler) reflectMethodTarget(expr *ast.CallExpression, static bool) (runtime.DecoratorTarget, bool, error) {
	label := "reflect.method"
	if static {
		label = "reflect.staticMethod"
	}
	if len(expr.Arguments) != 2 {
		return runtime.DecoratorTarget{}, false, fmt.Errorf("%s expects class and method name", label)
	}
	classIdent, ok := expr.Arguments[0].Value.(*ast.Identifier)
	if !ok {
		return runtime.DecoratorTarget{}, false, nil
	}
	if _, ok := c.resolveName(classIdent.Value); ok {
		return runtime.DecoratorTarget{}, false, nil
	}
	methodName, ok := expr.Arguments[1].Value.(*ast.StringLiteral)
	if !ok {
		return runtime.DecoratorTarget{}, false, fmt.Errorf("%s method name must be a string literal in bytecode", label)
	}
	classKey := strings.ToLower(classIdent.Value)
	if _, ok := c.reflectClassTarget(classIdent.Value); !ok {
		return runtime.DecoratorTarget{}, false, nil
	}
	methodKey := strings.ToLower(methodName.Value)
	target := "method"
	reflectTarget := runtime.DecoratorTarget{}
	if static {
		target = "staticMethod"
		if methods, ok := c.reflectStatics[classKey]; ok {
			reflectTarget = methods[methodKey]
		}
		if reflectTarget.Target == "" {
			if methods, ok := c.reflectMethods[classKey]; ok {
				reflectTarget = methods[methodKey]
			}
		}
	} else if methods, ok := c.reflectMethods[classKey]; ok {
		reflectTarget = methods[methodKey]
	}
	if reflectTarget.Target == "" {
		reflectTarget = runtime.DecoratorTarget{Target: target, Decorators: []runtime.DecoratorMetadata{}}
	}
	if err := validateReflectDecorators(reflectTarget.Decorators); err != nil {
		return runtime.DecoratorTarget{}, false, err
	}
	return reflectTarget, true, nil
}

func validateReflectDecorators(decorators []runtime.DecoratorMetadata) error {
	for _, decorator := range decorators {
		for _, value := range decorator.Args {
			if errValue, ok := value.(runtime.Error); ok {
				return fmt.Errorf("decorator %s metadata: %s", decorator.Name, errValue.Message)
			}
		}
		for _, value := range decorator.NamedArgs {
			if errValue, ok := value.(runtime.Error); ok {
				return fmt.Errorf("decorator %s metadata: %s", decorator.Name, errValue.Message)
			}
		}
	}
	return nil
}

// emitPlantCallTypeBindings emits an OpPlantCallTypeBindings instruction
// for a CallExpression whose explicit `<TypeArgs>` clause should pin the
// callee's type parameters before the matching OpCall consumes them.
// No instruction is emitted when there are no explicit type args, the
// callee declares no type parameters, or none of the args produce a
// usable binding. The order of operands mirrors OpSetTypeBindings so
// the runtime handler can be shared in spirit with the class-instance
// path.
func (c *Compiler) emitPlantCallTypeBindings(expr *ast.CallExpression, typeParameters []string) {
	if len(expr.TypeArguments) == 0 || len(typeParameters) == 0 {
		return
	}
	operands := []int64{0}
	count := int64(0)
	for i, arg := range expr.TypeArguments {
		if i >= len(typeParameters) {
			break
		}
		if arg == nil {
			continue
		}
		paramNameIdx := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: typeParameters[i]})
		typeNameIdx := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: c.bytecodeTypeNameForParam(arg, nil)})
		operands = append(operands, paramNameIdx, typeNameIdx)
		count++
	}
	if count == 0 {
		return
	}
	operands[0] = count
	c.emitAt(OpPlantCallTypeBindings, expr.Token.Line, expr.Token.Column, operands...)
}

// annotationConstructorCall copies `Box<int> x = Box(...)`'s initializer
// with the annotation's type args adopted; the AST stays untouched
// because the formatter and LSP reprint it.
func annotationConstructorCall(stmt *ast.DeclarationStatement) (*ast.CallExpression, bool) {
	if stmt.Type == nil || stmt.Type.Operator != "" || len(stmt.Type.Arguments) == 0 || stmt.Value == nil {
		return nil, false
	}
	call, ok := stmt.Value.(*ast.CallExpression)
	if !ok || len(call.TypeArguments) > 0 {
		return nil, false
	}
	name := ""
	switch callee := call.Callee.(type) {
	case *ast.Identifier:
		name = callee.Value
	case *ast.SelectorExpression:
		if obj, ok := callee.Object.(*ast.Identifier); ok && callee.Name != nil {
			name = obj.Value + "." + callee.Name.Value
		}
	}
	if name == "" || name != stmt.Type.Name {
		return nil, false
	}
	copied := *call
	copied.TypeArguments = stmt.Type.Arguments
	return &copied, true
}

// emitPlantCallTypeArgs stages a selector call's explicit `<TypeArgs>`
// positionally; the dispatch site zips them against the callee's params.
func (c *Compiler) emitPlantCallTypeArgs(expr *ast.CallExpression) {
	if len(expr.TypeArguments) == 0 {
		return
	}
	operands := []int64{0}
	count := int64(0)
	for _, arg := range expr.TypeArguments {
		if arg == nil {
			continue
		}
		typeNameIdx := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: c.bytecodeTypeNameForParam(arg, nil)})
		operands = append(operands, typeNameIdx)
		count++
	}
	if count == 0 {
		return
	}
	operands[0] = count
	c.emitAt(OpPlantCallTypeArgs, expr.Token.Line, expr.Token.Column, operands...)
}

func expressionLocation(expr ast.Expression) (int, int) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		return expr.Token.Line, expr.Token.Column
	case *ast.CallExpression:
		return expressionLocation(expr.Callee)
	case *ast.SelectorExpression:
		return expr.Token.Line, expr.Token.Column
	default:
		return 0, 0
	}
}

// emitDisplayResult pushes the null a print call yields as a value; a statement drops it again.
func (c *Compiler) emitDisplayResult(expr *ast.CallExpression) {
	c.emitConstant(runtime.Null{}, expr.Token.Line, expr.Token.Column)
	c.displayResultAt = len(c.chunk.Instructions) - 1
	c.displayResultCall = expr
}

func isSingleArgumentOpcodeBuiltin(module, name string) bool {
	return (module == "io" && (name == "println" || name == "print" || name == "stdoutWrite")) || (module == "sys" && name == "exit")
}

func (c *Compiler) compileNativeSpreadCall(expr *ast.CallExpression, module, name string) error {
	meta, err := c.compileSpreadCallArguments(expr.Arguments, nil)
	if err != nil {
		return err
	}
	nameIndex := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: module + "." + name})
	operands := append([]int64{nameIndex, int64(len(expr.Arguments))}, meta...)
	c.emitAt(OpNativeCallSpread, expr.Token.Line, expr.Token.Column, operands...)
	return nil
}

func (c *Compiler) singleBuiltinArgument(expr *ast.CallExpression, module, name string) ([]ast.Expression, error) {
	if len(expr.Arguments) != 1 {
		switch {
		case module == "io" && name == "println":
			return nil, fmt.Errorf("io.println expects exactly one argument")
		case module == "io" && (name == "print" || name == "stdoutWrite"):
			return nil, fmt.Errorf("%s.%s expects exactly one argument", module, name)
		case module == "sys" && name == "exit":
			return nil, fmt.Errorf("sys.exit expects exactly one argument")
		default:
			return nil, fmt.Errorf("%s.%s expects exactly one argument", module, name)
		}
	}
	return []ast.Expression{expr.Arguments[0].Value}, nil
}

// nativeModuleWriteError rejects writing a member of a native module, which is not a runtime value, with the analyzer's message.
func (c *Compiler) nativeModuleWriteError(left ast.Expression) error {
	selector, ok := left.(*ast.SelectorExpression)
	if !ok || selector.Name == nil {
		return nil
	}
	object, ok := selector.Object.(*ast.Identifier)
	if !ok || c.sourceModuleAliases[object.Value] {
		return nil
	}
	if _, imported := c.moduleAliases[object.Value]; !imported {
		return nil
	}
	if _, resolved := c.resolveName(object.Value); resolved {
		return nil
	}
	canonical := c.canonicalModule(object.Value)
	if !native.IsNativeModule(canonical) {
		return nil
	}
	if members, ok := c.nativeSymbols[canonical]; ok && len(members) > 0 {
		if _, exists := members[selector.Name.Value]; !exists {
			note := ""
			if c.moduleNote != nil {
				note = c.moduleNote(canonical)
			}
			return fmt.Errorf("line %d:%d: %s has no exported member %s%s", selector.Name.Token.Line, selector.Name.Token.Column, canonical, selector.Name.Value, note)
		}
	}
	return fmt.Errorf("line %d:%d: '%s' is a module, not a value; reference its members as '%s.<name>' or alias the import with 'import %s as <name>'", object.Token.Line, object.Token.Column, object.Value, object.Value, object.Value)
}

func (c *Compiler) compileAssignmentExpression(expr *ast.AssignmentExpression) error {
	if err := c.nativeModuleWriteError(expr.Left); err != nil {
		return err
	}
	if lowering, ok := ast.LowerCompound(expr); ok {
		c.pushScope()
		defer c.popScope()
		for _, temp := range lowering.Temps {
			if err := c.compileExpression(temp.Value); err != nil {
				return err
			}
			c.emitAt(OpDefineLocal, expr.Token.Line, expr.Token.Column, c.defineLocal(temp.Name))
		}
		return c.compileAssignmentExpression(lowering.Assign)
	}
	switch left := expr.Left.(type) {
	case *ast.Identifier:
		resolved, ok := c.resolveName(left.Value)
		if !ok {
			return c.unknownNameError(left.Value)
		}
		if arg, ok := selfListPushAssignment(left.Value, expr.Value); ok {
			if err := c.compileExpression(arg); err != nil {
				return err
			}
			if resolved.kind == "local" {
				c.emitAt(OpAppendLocalList, expr.Token.Line, expr.Token.Column, resolved.slot)
			} else {
				c.emitAt(OpAppendGlobalList, expr.Token.Line, expr.Token.Column, resolved.slot)
			}
			return nil
		}
		if resolved.typ == "int" {
			if op, rhsKind, rhsSlot, rhsConst, ok := c.selfIntArithAssignment(left.Value, expr.Value); ok {
				c.emitTypedIntSelfArith(op, resolved.kind, resolved.slot, rhsKind, rhsSlot, rhsConst, expr.Token.Line, expr.Token.Column)
				return nil
			}
		}
		if resolved.typ == "string" {
			if lit, ok := selfStringConstAppendAssignment(left.Value, expr.Value); ok {
				constIdx := int64(len(c.chunk.Constants))
				c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: lit})
				op := OpAppendStringConst
				if resolved.kind == "global" {
					op = OpAppendGlobalStringConst
				}
				c.emitAt(op, expr.Token.Line, expr.Token.Column, resolved.slot, constIdx)
				return nil
			}
		}
		expected := ""
		if resolved.declared != nil {
			expected = c.expectedTypeName(resolved.declared)
		}
		if err := c.compileExpressionWithExpected(expr.Value, expected); err != nil {
			return err
		}
		c.emitTypedVariableCheck(resolved.declared, expr.Value, expr.Token.Line, expr.Token.Column)
		if resolved.kind == "local" {
			c.emitAt(OpSetLocal, expr.Token.Line, expr.Token.Column, resolved.slot)
		} else {
			c.emitAt(OpSetGlobal, expr.Token.Line, expr.Token.Column, resolved.slot)
		}
		return nil
	case *ast.IndexExpression:
		if err := c.compileExpression(left.Left); err != nil {
			return err
		}
		if err := c.compileExpression(left.Index); err != nil {
			return err
		}
		if err := c.compileExpression(expr.Value); err != nil {
			return err
		}
		c.emitAt(OpSetIndex, expr.Token.Line, expr.Token.Column)
		return nil
	case *ast.SelectorExpression:
		if object, ok := left.Object.(*ast.Identifier); ok {
			if _, resolvedName := c.resolveName(object.Value); !resolvedName {
				if classIndex, ok := c.classes[strings.ToLower(object.Value)]; ok && c.chunk.Classes[classIndex].Name == object.Value {
					if err := c.compileExpressionWithExpected(expr.Value, c.staticFieldType(classIndex, left.Name.Value)); err != nil {
						return err
					}
					nameIndex := int64(len(c.chunk.Constants))
					c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: left.Name.Value})
					if ast.IsIntegerLiteral(expr.Value) {
						c.emitAt(OpSetStaticValue, expr.Token.Line, expr.Token.Column, classIndex, nameIndex, setFieldIntLiteral)
						return nil
					}
					c.emitAt(OpSetStaticValue, expr.Token.Line, expr.Token.Column, classIndex, nameIndex)
					return nil
				}
			}
		}
		if err := c.compileExpression(left.Object); err != nil {
			return err
		}
		if ast.IsBranchIntegerLiteral(expr.Value) {
			nameIndex := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: left.Name.Value})
			receiver := c.allocateLocal()
			c.emitAt(OpDefineLocal, expr.Token.Line, expr.Token.Column, receiver)
			return c.compileBranchedFieldStore(receiver, expr.Value, nameIndex, expr.Token.Line, expr.Token.Column)
		}
		if err := c.compileExpression(expr.Value); err != nil {
			return err
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: left.Name.Value})
		if ast.IsIntegerLiteral(expr.Value) {
			c.emitAt(OpSetField, expr.Token.Line, expr.Token.Column, nameIndex, setFieldIntLiteral)
			return nil
		}
		if proven := c.provenThisFieldWrite(left, expr.Value); proven != 0 {
			c.emitAt(OpSetField, expr.Token.Line, expr.Token.Column, nameIndex, proven)
			return nil
		}
		c.emitAt(OpSetField, expr.Token.Line, expr.Token.Column, nameIndex)
		return nil
	case *ast.ListLiteral:
		names := make([]*ast.Identifier, len(left.Elements))
		for i, element := range left.Elements {
			names[i], _ = element.(*ast.Identifier)
		}
		if err := c.compileDestructuringValue(names, nil, true, expr.Value); err != nil {
			return err
		}
		tempSlot := c.allocateLocal()
		c.emitAt(OpDefineLocal, expr.Token.Line, expr.Token.Column, tempSlot)
		c.emitAt(OpCheckUnpackLen, expr.Token.Line, expr.Token.Column, tempSlot, int64(len(left.Elements)))
		for i, element := range left.Elements {
			ident, ok := element.(*ast.Identifier)
			if !ok {
				return fmt.Errorf("list destructuring target must be identifier")
			}
			c.emitAt(OpGetLocal, expr.Token.Line, expr.Token.Column, tempSlot)
			idxConst := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.SmallInt{Value: int64(i)})
			c.emitAt(OpConstant, expr.Token.Line, expr.Token.Column, idxConst)
			c.emitAt(OpIndex, expr.Token.Line, expr.Token.Column)
			if err := c.emitDestructuredStore(ident.Value, expr.Token.Line, expr.Token.Column); err != nil {
				return err
			}
		}
		c.emitAt(OpGetLocal, expr.Token.Line, expr.Token.Column, tempSlot)
		return nil
	default:
		return fmt.Errorf("bytecode compiler only supports identifier, selector, index, and list destructuring assignment")
	}
}

// selfIntArithAssignment recognizes `target = target <op> rhs` where op is
// `+` or `-` and rhs is a statically int-typed term. Returns the operator, the
// rhs kind ("local" / "global" / "const"), the rhs slot or const value, and
// ok=true on match. Used to emit fused OpAdd/Sub<Scope>Int<Scope|Const> opcodes
// in compileAssignmentExpression.
func (c *Compiler) selfIntArithAssignment(targetName string, expr ast.Expression) (op string, rhsKind string, rhsSlot int64, rhsConst int64, ok bool) {
	infix, isInfix := expr.(*ast.InfixExpression)
	if !isInfix {
		return "", "", 0, 0, false
	}
	if infix.Operator != "+" && infix.Operator != "-" {
		return "", "", 0, 0, false
	}
	leftIdent, isLeftIdent := infix.Left.(*ast.Identifier)
	if !isLeftIdent || leftIdent.Value != targetName {
		return "", "", 0, 0, false
	}
	if rhsIdent, ok := infix.Right.(*ast.Identifier); ok {
		b, found := c.resolveName(rhsIdent.Value)
		if !found || b.typ != "int" {
			return "", "", 0, 0, false
		}
		return infix.Operator, b.kind, b.slot, 0, true
	}
	if intLit, ok := infix.Right.(*ast.IntegerLiteral); ok {
		value, err := runtime.NewIntLiteral(intLit.Value)
		if err != nil || !value.Value.IsInt64() {
			return "", "", 0, 0, false
		}
		return infix.Operator, "const", 0, value.Value.Int64(), true
	}
	return "", "", 0, 0, false
}

// emitTypedIntSelfArith emits the correct fused self-update arithmetic opcode
// for the destination kind, the rhs kind, and the operator. The result is
// stored back to dst and pushed onto the stack.
func (c *Compiler) emitTypedIntSelfArith(op, dstKind string, dstSlot int64, rhsKind string, rhsSlot, rhsConst int64, line, column int) {
	var opcode Op
	var rhsOperand int64
	switch dstKind {
	case "local":
		switch rhsKind {
		case "local":
			if op == "+" {
				opcode = OpAddLocalIntLocal
			} else {
				opcode = OpSubLocalIntLocal
			}
			rhsOperand = rhsSlot
		case "global":
			if op == "+" {
				opcode = OpAddLocalIntGlobal
			} else {
				opcode = OpSubLocalIntGlobal
			}
			rhsOperand = rhsSlot
		case "const":
			if op == "+" {
				opcode = OpAddLocalIntConst
			} else {
				opcode = OpSubLocalIntConst
			}
			rhsOperand = rhsConst
		}
	case "global":
		switch rhsKind {
		case "global":
			if op == "+" {
				opcode = OpAddGlobalIntGlobal
			} else {
				opcode = OpSubGlobalIntGlobal
			}
			rhsOperand = rhsSlot
		case "local":
			if op == "+" {
				opcode = OpAddGlobalIntLocal
			} else {
				opcode = OpSubGlobalIntLocal
			}
			rhsOperand = rhsSlot
		case "const":
			if op == "+" {
				opcode = OpAddGlobalIntConst
			} else {
				opcode = OpSubGlobalIntConst
			}
			rhsOperand = rhsConst
		}
	}
	c.emitAt(opcode, line, column, dstSlot, rhsOperand)
}

func selfListPushAssignment(name string, expr ast.Expression) (ast.Expression, bool) {
	call, ok := expr.(*ast.CallExpression)
	if !ok || len(call.Arguments) != 1 || call.Arguments[0].Name != nil || call.Arguments[0].Spread {
		return nil, false
	}
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Optional || !strings.EqualFold(selector.Name.Value, "push") {
		return nil, false
	}
	object, ok := selector.Object.(*ast.Identifier)
	if !ok || !strings.EqualFold(object.Value, name) {
		return nil, false
	}
	return call.Arguments[0].Value, true
}

func (c *Compiler) orderFunctionArguments(function FunctionInfo, args []ast.CallArgument, paramOffset int) ([]ast.Expression, error) {
	paramNames := function.ParamNames
	if paramOffset < len(paramNames) {
		paramNames = paramNames[paramOffset:]
	} else {
		paramNames = nil
	}
	hasDefault := make([]bool, len(paramNames))
	for i := range paramNames {
		paramIndex := i + paramOffset
		hasDefault[i] = paramIndex < len(function.DefaultConstants) && function.DefaultConstants[paramIndex] >= 0
	}
	sig := argbinding.Signature{
		FuncName:   function.Name,
		ParamNames: paramNames,
		HasDefault: hasDefault,
		Variadic:   function.Variadic,
	}
	bargs := make([]argbinding.Arg, len(args))
	hasNamed := false
	for i, arg := range args {
		if arg.Name != nil {
			bargs[i].Name = arg.Name.Value
			hasNamed = true
		}
	}
	result, err := argbinding.Order(sig, bargs)
	if err != nil {
		return nil, err
	}
	if !hasNamed {
		// Positional calls emit in source order; the runtime packs any
		// variadic tail and fills trailing defaults by arity.
		if len(args) == 0 {
			return nil, nil
		}
		ordered := make([]ast.Expression, 0, len(args))
		for _, arg := range args {
			ordered = append(ordered, arg.Value)
		}
		return ordered, nil
	}
	// Named calls emit one slot per parameter with nil holes where a
	// default applies, trimmed of trailing holes.
	ordered := make([]ast.Expression, len(result.Slots))
	for i, slot := range result.Slots {
		if slot != argbinding.DefaultSlot {
			ordered[i] = args[slot].Value
		}
	}
	for len(ordered) > 0 && ordered[len(ordered)-1] == nil {
		ordered = ordered[:len(ordered)-1]
	}
	return ordered, nil
}

func (c *Compiler) selectFunctionCall(name string, args []ast.CallArgument, paramOffset int) (int64, []ast.Expression, error) {
	indices := c.funcs[strings.ToLower(name)]
	if len(indices) == 0 {
		if c.namesLocalInterface(name) {
			return 0, nil, fmt.Errorf("%s is not callable", name)
		}
		return 0, nil, fmt.Errorf("unknown bytecode function %s", name)
	}
	return c.selectFunctionIndicesCall(name, indices, args, paramOffset)
}

func (c *Compiler) namesLocalInterface(name string) bool {
	index, ok := c.interfaces[strings.ToLower(name)]
	return ok && index >= 0 && int(index) < len(c.chunk.Interfaces) && c.chunk.Interfaces[index].Name == name
}

func (c *Compiler) selectFunctionIndicesCall(name string, indices []int64, args []ast.CallArgument, paramOffset int) (int64, []ast.Expression, error) {
	return c.selectFunctionIndicesCallWithReturnFilter(name, indices, args, paramOffset, true)
}

func (c *Compiler) selectFunctionIndicesCallIgnoringReturn(name string, indices []int64, args []ast.CallArgument, paramOffset int) (int64, []ast.Expression, error) {
	return c.selectFunctionIndicesCallBound(name, indices, args, paramOffset, false, nil)
}

func (c *Compiler) selectFunctionIndicesCallWithReturnFilter(name string, indices []int64, args []ast.CallArgument, paramOffset int, filterReturn bool) (int64, []ast.Expression, error) {
	return c.selectFunctionIndicesCallBound(name, indices, args, paramOffset, filterReturn, nil)
}

// selectFunctionIndicesCallBound picks the overload for a call. Candidates that depend on ancestry in another module count only when no other fits.
func (c *Compiler) selectFunctionIndicesCallBound(name string, indices []int64, args []ast.CallArgument, paramOffset int, filterReturn bool, bindings map[string]string) (int64, []ast.Expression, error) {
	saved := c.localFitsOnly
	defer func() { c.localFitsOnly = saved }()
	for _, localOnly := range []bool{true, false} {
		c.localFitsOnly = localOnly
		if index, ordered, found, err := c.selectFittingCall(name, indices, args, paramOffset, filterReturn, bindings); found || err != nil {
			return index, ordered, err
		}
	}
	if mismatch := c.overloadMismatchDetail(name, indices, args, paramOffset); mismatch != nil {
		return 0, nil, mismatch
	}
	return 0, nil, fmt.Errorf("no matching overload for %s", name)
}

// selectFittingCall breaks overload-selection ties with
// explicit bindings; single-candidate mismatches stay with runtime
// construct-site validation.
func (c *Compiler) selectFittingCall(name string, indices []int64, args []ast.CallArgument, paramOffset int, filterReturn bool, bindings map[string]string) (int64, []ast.Expression, bool, error) {
	matches := []int64{}
	orderedMatches := [][]ast.Expression{}
	// An overload taking the int as-is wins; widening to decimal or float is the fallback.
	saved := c.strictNumerics
	for _, strict := range []bool{true, false} {
		c.strictNumerics = strict
		for _, index := range indices {
			function := c.chunk.Functions[index]
			if len(function.ParamNames) == 0 && len(args) > 0 {
				continue
			}
			orderedArgs, err := c.orderFunctionArguments(function, args, paramOffset)
			if err != nil {
				continue
			}
			if !c.staticArgumentsMayMatch(function, orderedArgs, paramOffset) {
				continue
			}
			if expected := c.currentExpectedType(); filterReturn && expected != "" && !c.staticFunctionReturnAssignable(function, expected) {
				continue
			}
			matches = append(matches, index)
			orderedMatches = append(orderedMatches, orderedArgs)
		}
		if len(matches) > 0 {
			break
		}
	}
	c.strictNumerics = saved
	if len(matches) > 1 && len(bindings) > 0 {
		kept := matches[:0]
		keptOrdered := orderedMatches[:0]
		for i, index := range matches {
			if c.staticArgumentsMayMatchBound(c.chunk.Functions[index], orderedMatches[i], paramOffset, bindings) {
				kept = append(kept, index)
				keptOrdered = append(keptOrdered, orderedMatches[i])
			}
		}
		if len(kept) > 0 {
			matches = kept
			orderedMatches = keptOrdered
		}
	}
	if len(matches) == 0 {
		index, ordered, found := c.selectWithTypedIntLiterals(indices, args, paramOffset)
		return index, ordered, found, nil
	}
	if derived := preferDerived(matches, c.overloadDepth); len(derived) == 1 && len(matches) > 1 {
		pick := slices.Index(matches, derived[0])
		return matches[pick], orderedMatches[pick], true, nil
	}
	if len(matches) > 1 {
		return 0, nil, false, parityErrorf("ambiguous overload for %s; the evaluator resolves it at runtime, the bytecode VM resolves overloads at compile time", name)
	}
	return matches[0], orderedMatches[0], true, nil
}

// selectWithTypedIntLiterals retries selection with float/decimal-typed int literals, preferring the fewest conversions.
func (c *Compiler) selectWithTypedIntLiterals(indices []int64, args []ast.CallArgument, paramOffset int) (int64, []ast.Expression, bool) {
	found := int64(-1)
	var foundOrdered []ast.Expression
	best, tied := -1, false
	var tiedSet []int64
	var tiedOrdered map[int64][]ast.Expression
	for _, index := range indices {
		function := c.chunk.Functions[index]
		ordered, err := c.orderFunctionArguments(function, args, paramOffset)
		if err != nil {
			continue
		}
		typed, conversions := c.typedIntLiteralArgs(function, ordered, paramOffset)
		if conversions == 0 || !c.staticArgumentsMayMatch(function, typed, paramOffset) {
			continue
		}
		switch {
		case best < 0 || conversions < best:
			found, foundOrdered, best, tied = index, ordered, conversions, false
			tiedSet, tiedOrdered = []int64{index}, map[int64][]ast.Expression{index: ordered}
		case conversions == best:
			tied = true
			tiedSet = append(tiedSet, index)
			tiedOrdered[index] = ordered
		}
	}
	if tied {
		if derived := preferDerived(tiedSet, c.overloadDepth); len(derived) == 1 {
			found, foundOrdered, tied = derived[0], tiedOrdered[derived[0]], false
		}
	}
	if found < 0 || tied {
		return 0, nil, false
	}
	return found, foundOrdered, true
}

func (c *Compiler) typedIntLiteralArgs(function FunctionInfo, args []ast.Expression, paramOffset int) ([]ast.Expression, int) {
	typed := append([]ast.Expression(nil), args...)
	conversions := 0
	for i, arg := range args {
		if !ast.IsIntegerLiteral(arg) || i+paramOffset >= len(function.ParamTypes) {
			continue
		}
		line, column := expressionLocation(arg)
		tok := token.Token{Line: line, Column: column}
		switch ast.IntegerLiteralTarget(parsedBindingRef(c.expandRecordedTypeAlias(function.ParamTypes[i+paramOffset]))) {
		case "float":
			typed[i] = &ast.FloatLiteral{Token: tok, Value: "0f"}
			conversions++
		case "decimal":
			typed[i] = &ast.DecimalLiteral{Token: tok, Value: "0.0"}
			conversions++
		}
	}
	return typed, conversions
}

// overloadMismatchDetail mirrors the evaluator's per-parameter error for the
// lone arity-matching candidate; "" when it cannot pin one mismatch (caller
// falls back to the generic overload message).
func (c *Compiler) overloadMismatchDetail(name string, indices []int64, args []ast.CallArgument, paramOffset int) error {
	var candidate *FunctionInfo
	var ordered []ast.Expression
	for _, index := range indices {
		function := c.chunk.Functions[index]
		if len(function.ParamNames) == 0 && len(args) > 0 {
			continue
		}
		orderedArgs, err := c.orderFunctionArguments(function, args, paramOffset)
		if err != nil {
			continue
		}
		if candidate != nil {
			return nil
		}
		fn := function
		candidate = &fn
		ordered = orderedArgs
	}
	if candidate == nil || len(candidate.ParamTypes) == 0 {
		return nil
	}
	variadicIndex := -1
	if candidate.Variadic {
		variadicIndex = len(candidate.ParamTypes) - 1
	}
	for i, arg := range ordered {
		if arg == nil {
			continue
		}
		argType := c.expressionStaticType(arg)
		if argType == "" {
			continue
		}
		paramIndex := i + paramOffset
		if paramIndex >= len(candidate.ParamTypes) {
			if variadicIndex < 0 {
				return nil
			}
			paramIndex = variadicIndex
		}
		if !c.staticFunctionParamAssignable(*candidate, candidate.ParamTypes[paramIndex], argType) {
			paramName := ""
			if paramIndex < len(candidate.ParamNames) {
				paramName = candidate.ParamNames[paramIndex]
			}
			line, column := expressionLocation(arg)
			message := fmt.Errorf("%s expects %s for parameter '%s', got %s", name, candidate.ParamTypes[paramIndex], paramName, argType)
			if line > 0 {
				return locatedError{line: line, column: column, err: message}
			}
			return message
		}
	}
	return nil
}

func (c *Compiler) staticArgumentsMayMatch(function FunctionInfo, args []ast.Expression, paramOffset int) bool {
	return c.staticArgumentsMayMatchBound(function, args, paramOffset, nil)
}

func (c *Compiler) staticArgumentsMayMatchBound(function FunctionInfo, args []ast.Expression, paramOffset int, bindings map[string]string) bool {
	if len(function.ParamTypes) == 0 {
		return true
	}
	variadicIndex := -1
	if function.Variadic && len(function.ParamTypes) > 0 {
		variadicIndex = len(function.ParamTypes) - 1
	}
	for i, arg := range args {
		if arg == nil {
			continue
		}
		argType := c.expressionStaticType(arg)
		if argType == "" && ast.IsIntegerLiteral(arg) {
			argType = "int"
		}
		if argType == "" {
			continue
		}
		paramIndex := i + paramOffset
		if paramIndex >= len(function.ParamTypes) {
			if variadicIndex < 0 {
				return false
			}
			paramIndex = variadicIndex
		}
		paramType := function.ParamTypes[paramIndex]
		if bound, ok := bindings[paramType]; ok && bound != "" {
			paramType = bound
		}
		if !c.staticFunctionParamAssignable(function, paramType, argType) {
			return false
		}
	}
	return true
}

func (c *Compiler) expressionStaticType(expr ast.Expression) string {
	switch expr := expr.(type) {
	case *ast.IntegerLiteral:
		return "int"
	case *ast.DecimalLiteral:
		return "decimal"
	case *ast.FloatLiteral:
		return "float"
	case *ast.StringLiteral:
		return "string"
	case *ast.EmbeddedLiteral:
		if expr.Binary {
			return "bytes"
		}
		return "string"
	case *ast.InterpolatedString:
		return "string"
	case *ast.Literal:
		switch expr.Value.(type) {
		case bool:
			return "bool"
		case nil:
			return "null"
		}
	case *ast.ListLiteral:
		return "list"
	case *ast.DictLiteral:
		return "dict"
	case *ast.SetLiteral:
		return "set"
	case *ast.Identifier:
		if strings.EqualFold(expr.Value, "null") {
			return "null"
		}
		if resolved, ok := c.resolveName(expr.Value); ok {
			return resolved.typ
		}
	case *ast.CallExpression:
		if ident, ok := expr.Callee.(*ast.Identifier); ok {
			if _, shadowed := c.resolveName(ident.Value); shadowed {
				return ""
			}
			if classIndex, ok := c.classes[strings.ToLower(ident.Value)]; ok && c.chunk.Classes[classIndex].Name == ident.Value {
				return ident.Value
			}
			if typ, proven := c.provenCallReturnType(expr); proven {
				indices := c.funcs[strings.ToLower(ident.Value)]
				if _, _, err := c.selectFunctionIndicesCallIgnoringReturn(ident.Value, indices, expr.Arguments, 0); err == nil {
					return typ
				}
			}
		}
		if selector, ok := expr.Callee.(*ast.SelectorExpression); ok {
			return c.nativeHandleResult(selector)
		}
	case *ast.FunctionLiteral:
		return "func"
	case *ast.CastExpression:
		return c.bytecodeTypeName(expr.Type)
	}
	return ""
}

// nativeHandleResult types `mod.fn(...)` by its catalogued result when that is a resource handle.
func (c *Compiler) nativeHandleResult(selector *ast.SelectorExpression) string {
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok || selector.Name == nil || selector.Optional || c.sourceModuleAliases[ident.Value] {
		return ""
	}
	if _, shadowed := c.resolveName(ident.Value); shadowed {
		return ""
	}
	module, ok := c.moduleAliases[ident.Value]
	if !ok {
		return ""
	}
	doc, ok := native.StdlibModuleDoc(module)
	if !ok {
		return ""
	}
	fn, ok := doc.Functions[selector.Name.Value]
	if !ok {
		return ""
	}
	class := strings.TrimPrefix(strings.TrimSpace(fn.Result), module+".")
	if kind, isHandle := native.HandleKindNamed(class); !isHandle || kind.Module != module || doc.Classes[class] == "" {
		return ""
	}
	return module + "." + class
}

func (c *Compiler) staticTypeAssignable(target string, actual string) bool {
	return c.staticTypeFit(target, actual) != fitNo
}

func (c *Compiler) staticTypeFit(target string, actual string) typeFit {
	if target == "" || target == "any" {
		return fitYes
	}
	if actual == "" {
		return fitMaybe
	}
	target, actual = c.expandStaticAliases(target), c.expandStaticAliases(actual)
	// An `any` actual is statically opaque; runtime validation owns it.
	if strings.TrimPrefix(actual, "?") == "any" {
		return fitMaybe
	}
	// Union actual: any branch may be the runtime value, so only a union with no assignable branch is a static mismatch.
	if branches, ok := splitTopLevelTypeOp(actual, '|'); ok {
		best, worst := fitNo, fitYes
		for _, b := range branches {
			fit := c.staticTypeFit(target, b)
			best, worst = max(best, fit), min(worst, fit)
		}
		if best != worst {
			return fitMaybe
		}
		return best
	}
	if actual == "int" && !c.strictNumerics && runtime.IntWidensToName(target) != "" {
		return fitYes
	}
	// Union target: value is assignable when it matches any branch.
	if branches, ok := splitTopLevelTypeOp(target, '|'); ok {
		best := fitNo
		for _, b := range branches {
			if !intArmWidens(b, actual) {
				best = max(best, c.staticTypeFit(b, actual))
			}
		}
		return best
	}
	// Intersection target: value is assignable only when it matches
	// every branch. (Rare at the parameter boundary; mainly here for
	// symmetry with the runtime check.)
	if branches, ok := splitTopLevelTypeOp(target, '&'); ok {
		worst := fitYes
		for _, b := range branches {
			worst = min(worst, c.staticTypeFit(b, actual))
		}
		return worst
	}
	if sig := runtime.ParseSignatureTypeString(target); sig != nil {
		if c.signatureStaticallyAssignable(sig, actual) {
			return fitMaybe
		}
		return fitNo
	}
	target = normalizeCallableTypeName(target)
	actual = normalizeCallableTypeName(actual)
	target, nullableTarget := strings.CutPrefix(target, "?")
	if actual == "null" {
		if nullableTarget {
			return fitYes
		}
		return fitNo
	}
	actual, nullableActual := strings.CutPrefix(actual, "?")
	fit := c.staticPlainTypeFit(target, actual)
	if nullableActual && !nullableTarget {
		fit = min(fit, fitMaybe)
	}
	return fit
}

func (c *Compiler) staticPlainTypeFit(target, actual string) typeFit {
	if runtime.TypeNamesMatch(target, actual) {
		return fitYes
	}
	// Compare base type names by stripping generic type arguments. The
	// reified-generics element check is enforced at runtime; static checking
	// here only validates the base type compatibility.
	baseTarget, _, _ := strings.Cut(target, "<")
	baseActual, _, _ := strings.Cut(actual, "<")
	if runtime.TypeNamesMatch(baseTarget, baseActual) || runtime.TypeNamesMatch(c.staticCanonicalTypeName(baseTarget), c.staticCanonicalTypeName(baseActual)) {
		return fitYes
	}
	if isGeneratorTypeName(baseTarget) && isGeneratorTypeName(baseActual) {
		if baseTarget == "generator" {
			return fitMaybe
		}
		return fitYes
	}
	if baseTarget == "iterable" {
		if !isBuiltinType(baseActual) {
			return fitMaybe
		}
		if staticIterableSource(baseActual) {
			return fitYes
		}
	}
	if baseTarget == "func" {
		if c.staticTypeHasInvoke(baseActual, map[string]bool{}) {
			return fitMaybe
		}
		return fitNo
	}
	return c.staticClassFit(baseTarget, baseActual)
}

// staticTypeHasInvoke reports whether a value of the named type may be called through __invoke; types this chunk cannot see are left to the runtime.
func (c *Compiler) staticTypeHasInvoke(name string, seen map[string]bool) bool {
	lower := strings.ToLower(name)
	if seen[lower] || isBuiltinType(name) {
		return false
	}
	seen[lower] = true
	if c.importsType(name) {
		return true
	}
	if classIndex, ok := c.classes[lower]; ok {
		for classIndex >= 0 && int(classIndex) < len(c.chunk.Classes) {
			classInfo := c.chunk.Classes[classIndex]
			if _, ok := classInfo.Methods["__invoke"]; ok {
				return true
			}
			if classInfo.ParentIndex < 0 {
				return classInfo.ParentName != ""
			}
			classIndex = classInfo.ParentIndex
		}
		return false
	}
	if ifaceIndex, ok := c.interfaces[lower]; ok && ifaceIndex >= 0 && int(ifaceIndex) < len(c.chunk.Interfaces) {
		iface := c.chunk.Interfaces[ifaceIndex]
		if len(iface.Defaults["__invoke"]) > 0 {
			return true
		}
		for _, method := range iface.Methods {
			if strings.EqualFold(method.Name, "__invoke") {
				return true
			}
		}
		for _, parent := range iface.Parents {
			if c.staticTypeHasInvoke(parent, seen) {
				return true
			}
		}
		return false
	}
	return true
}

func (c *Compiler) staticFunctionParamAssignable(function FunctionInfo, target string, actual string) bool {
	if branches, ok := splitTopLevelTypeOp(target, '|'); ok {
		if actual == "int" && !c.strictNumerics && runtime.IntWidensToName(c.expandStaticAliases(target)) != "" {
			return true
		}
		for _, branch := range branches {
			if !intArmWidens(branch, actual) && c.staticFunctionParamAssignable(function, branch, actual) {
				return true
			}
		}
		return false
	}
	if branches, ok := splitTopLevelTypeOp(target, '&'); ok {
		for _, branch := range branches {
			if !c.staticFunctionParamAssignable(function, branch, actual) {
				return false
			}
		}
		return true
	}
	if functionTypeParameterSetOrNil(function)[strings.ToLower(strings.TrimPrefix(target, "?"))] {
		return true
	}
	return c.staticTypeAssignable(target, actual)
}

// intArmWidens marks a union arm only an int widening could fit; the whole union decides that.
func intArmWidens(arm, actual string) bool {
	return actual == "int" && runtime.IntWidensToName(arm) != ""
}

func (c *Compiler) staticFunctionReturnAssignable(function FunctionInfo, expected string) bool {
	// No return annotation: the result is dynamic and checked where it lands.
	if function.ReturnCheckType == "" {
		return true
	}
	// Async annotations describe the awaited value; the call itself produces a Task.
	if function.Async && !function.IsGenerator && c.staticTypeAssignable(expected, "Task") {
		return true
	}
	if functionTypeParameterSetOrNil(function)[strings.ToLower(strings.TrimPrefix(function.ReturnType, "?"))] {
		return true
	}
	return c.staticTypeAssignable(expected, function.ReturnType)
}

// staticallyResolveMethodCall returns the chunk-function index when
// the receiver's class is known statically and final, the named method
// resolves to a single non-decorated/non-async/non-generator
// overload, and no subclass overrides it.
func (c *Compiler) staticallyResolveMethodCall(selector *ast.SelectorExpression, args []ast.CallArgument) (int64, bool) {
	typeName := c.instanceStaticType(selector.Object)
	if typeName == "" {
		return 0, false
	}
	classIndex, ok := c.classes[strings.ToLower(typeName)]
	if !ok || !c.classShapeFinal(classIndex) {
		return 0, false
	}
	// An exported class may be subclassed and its method overridden by an unseen importing module, so devirtualizing its call is unsound.
	if c.exportedClasses[strings.ToLower(typeName)] {
		return 0, false
	}
	classInfo := c.chunk.Classes[classIndex]
	if len(classInfo.TypeParameters) > 0 {
		return 0, false
	}
	if len(classInfo.Decorators) > 0 {
		return 0, false
	}
	methodName := selector.Name.Value
	indices, ok := c.lookupMethod(classInfo, methodName)
	if !ok || len(indices) != 1 || len(classInfo.Methods[strings.ToLower(methodName)]) != 1 {
		return 0, false
	}
	if _, foreignParent := c.crossModuleBoundary(classInfo); foreignParent {
		return 0, false
	}
	if c.classHasSubclassOverriding(classIndex, methodName) {
		return 0, false
	}
	fnIndex := indices[0]
	if fnIndex < 0 || int(fnIndex) >= len(c.chunk.Functions) {
		return 0, false
	}
	fn := c.chunk.Functions[fnIndex]
	if fn.Async || fn.IsGenerator || len(fn.Decorators) > 0 || fn.Variadic {
		return 0, false
	}
	if len(args) != len(fn.ParamSlots)-1 {
		return 0, false
	}
	if decorators, hasDecorators := classInfo.MethodDecorators[strings.ToLower(methodName)]; hasDecorators && len(decorators) > 0 {
		return 0, false
	}
	return fnIndex, true
}

func isStringLiteral(expr ast.Expression) bool {
	_, ok := expr.(*ast.StringLiteral)
	return ok
}

// selfStringConstAppendAssignment detects `name = name + "literal"`
// where both reads of `name` refer to the same identifier and the
// right operand of `+` is a string literal. Returns the literal's
// raw value on a match.
func selfStringConstAppendAssignment(name string, value ast.Expression) (string, bool) {
	infix, ok := value.(*ast.InfixExpression)
	if !ok || infix.Operator != "+" {
		return "", false
	}
	leftIdent, ok := infix.Left.(*ast.Identifier)
	if !ok || !strings.EqualFold(leftIdent.Value, name) {
		return "", false
	}
	lit, ok := infix.Right.(*ast.StringLiteral)
	if !ok {
		return "", false
	}
	return lit.Value, true
}

func isPrimitiveTypeForTCE(paramType string) bool {
	switch strings.ToLower(paramType) {
	case "", "any", "int", "bool", "float", "string", "decimal":
		return true
	}
	// Trim a leading "?" nullable marker; the underlying type still
	// needs primitive scalar validation.
	if strings.HasPrefix(paramType, "?") {
		return isPrimitiveTypeForTCE(paramType[1:])
	}
	return false
}

func functionRequiresParamValidation(function FunctionInfo) bool {
	for _, typ := range function.ParamTypes {
		if typ == "" {
			continue
		}
		if typ == "any" {
			continue
		}
		return true
	}
	return false
}

func (c *Compiler) staticClassAssignable(target string, actual string) bool {
	classIndex, ok := c.classes[strings.ToLower(actual)]
	if !ok || c.namesOutsideType(actual) {
		return false
	}
	for {
		if classIndex < 0 || int(classIndex) >= len(c.chunk.Classes) {
			return false
		}
		classInfo := c.chunk.Classes[classIndex]
		if runtime.TypeNamesMatch(classInfo.Name, target) {
			return true
		}
		for _, iface := range classInfo.Implements {
			if c.staticInterfaceAssignable(target, iface) {
				return true
			}
		}
		if classInfo.ParentIndex < 0 {
			if classInfo.ParentName == "" {
				return false
			}
			// A parent from another module ends this chunk's chain; its ancestry is checked at runtime.
			return true
		}
		classIndex = classInfo.ParentIndex
	}
}

func (c *Compiler) staticCanonicalTypeName(name string) string {
	if c.typeAliasLookup != nil {
		name = typealias.ExpandString(name, c.typeAliasLookup)
	}
	if qual, ok := c.fromImports[name]; ok {
		return qual
	}
	return c.resolveQualifiedClassName(name)
}

func (c *Compiler) staticInterfaceAssignable(target string, actual string) bool {
	if runtime.TypeNamesMatch(target, actual) || runtime.TypeNamesMatch(c.staticCanonicalTypeName(target), c.staticCanonicalTypeName(actual)) {
		return true
	}
	ifaceIndex, ok := c.interfaces[strings.ToLower(actual)]
	if !ok || ifaceIndex < 0 || int(ifaceIndex) >= len(c.chunk.Interfaces) {
		// A foreign interface's parents are invisible here; the runtime check owns it.
		_, localClass := c.classes[strings.ToLower(target)]
		return !ok && strings.Contains(actual, ".") && (c.importsType(target) || !localClass && !isBuiltinType(target))
	}
	for _, parent := range c.chunk.Interfaces[ifaceIndex].Parents {
		if c.staticInterfaceAssignable(target, parent) {
			return true
		}
	}
	return false
}

func (c *Compiler) compileOrderedArguments(function FunctionInfo, args []ast.Expression, source []ast.CallArgument, paramOffset int, line int, column int) error {
	slots, err := c.compileOutOfOrderArguments(function, args, source, paramOffset, line, column)
	if err != nil {
		return err
	}
	for i, arg := range args {
		if arg == nil {
			defaultIndex := function.DefaultConstants[i+paramOffset]
			c.emitAt(OpConstant, line, column, defaultIndex)
			continue
		}
		if slots != nil {
			c.emitAt(OpGetLocal, line, column, slots[i])
			continue
		}
		if err := c.compileExpressionWithExpected(arg, argumentTypeHint(function, i+paramOffset)); err != nil {
			return err
		}
	}
	return nil
}

// compileOutOfOrderArguments evaluates named arguments written out of parameter order into temporaries, so they still run in source order. It returns nil slots when the order cannot be observed.
func (c *Compiler) compileOutOfOrderArguments(function FunctionInfo, args []ast.Expression, source []ast.CallArgument, paramOffset int, line int, column int) ([]int64, error) {
	order := make([]int, 0, len(source))
	sorted := true
	for _, arg := range source {
		position := slices.Index(args, arg.Value)
		if position < 0 {
			return nil, nil
		}
		sorted = sorted && (len(order) == 0 || order[len(order)-1] < position)
		order = append(order, position)
	}
	if sorted || !argumentsMayHaveEffects(c, source) {
		return nil, nil
	}
	c.pushScope()
	defer c.popScope()
	slots := make([]int64, len(args))
	for _, position := range order {
		if err := c.compileExpressionWithExpected(args[position], argumentTypeHint(function, position+paramOffset)); err != nil {
			return nil, err
		}
		slots[position] = c.defineLocal("argument#" + strconv.Itoa(position))
		c.emitAt(OpDefineLocal, line, column, slots[position])
	}
	return slots, nil
}

// argumentTypeHint is the declared type of the parameter at paramIndex, or "" when it says nothing about the argument.
func argumentTypeHint(function FunctionInfo, paramIndex int) string {
	if paramIndex >= len(function.ParamTypes) {
		if !function.Variadic || len(function.ParamTypes) == 0 {
			return ""
		}
		paramIndex = len(function.ParamTypes) - 1
	}
	if function.ParamTypes[paramIndex] == "any" {
		return ""
	}
	return eraseTypeParams(function.ParamTypes[paramIndex], function)
}

// eraseTypeParams widens unbound type parameters to any, so a hint like T never filters an argument's own overloads.
func eraseTypeParams(typ string, function FunctionInfo) string {
	if typ == "" || len(function.TypeParameters)+len(function.OuterTypeParameters) == 0 {
		return typ
	}
	params := functionTypeParameterSet(function)
	for _, name := range function.OuterTypeParameters {
		params[strings.ToLower(name)] = true
	}
	var out strings.Builder
	changed := false
	for i := 0; i < len(typ); {
		j := i
		for j < len(typ) && (typ[j] == '_' || typ[j] == '.' || unicode.IsLetter(rune(typ[j])) || unicode.IsDigit(rune(typ[j]))) {
			j++
		}
		if j == i {
			out.WriteByte(typ[i])
			i++
			continue
		}
		if word := typ[i:j]; params[strings.ToLower(word)] {
			out.WriteString("any")
			changed = true
		} else {
			out.WriteString(word)
		}
		i = j
	}
	if !changed {
		return typ
	}
	if erased := strings.TrimPrefix(out.String(), "?"); erased == "any" {
		return ""
	}
	return out.String()
}

// errorMessageArguments orders the arguments to an error class that takes only the optional message, accepting message: as its one name.
func errorMessageArguments(class string, args []ast.CallArgument) ([]ast.Expression, error) {
	ordered := make([]ast.Expression, 0, len(args))
	for _, arg := range args {
		if arg.Name != nil && !strings.EqualFold(arg.Name.Value, "message") {
			return nil, fmt.Errorf("%s has no parameter %s", class, arg.Name.Value)
		}
		ordered = append(ordered, arg.Value)
	}
	return ordered, nil
}

// chosenByName is the operand that keeps the overload the names of a call chose, since its values in parameter order can fit another.
func (c *Compiler) chosenByName(indices []int64, chosen int64, args []ast.CallArgument) []int64 {
	if chosen < 0 || len(indices) < 2 || positionalArguments(args) != nil {
		return nil
	}
	return []int64{chosen}
}

// typedNamedOverload reports a named call to an overloaded method with written type arguments, which are bound while running.
func (c *Compiler) typedNamedOverload(indices []int64, expr *ast.CallExpression) bool {
	return len(expr.TypeArguments) > 0 && len(indices) > 1 && positionalArguments(expr.Arguments) == nil
}

func positionalArguments(args []ast.CallArgument) []ast.Expression {
	ordered := make([]ast.Expression, 0, len(args))
	for _, arg := range args {
		if arg.Name != nil {
			return nil
		}
		ordered = append(ordered, arg.Value)
	}
	return ordered
}

func foldConstantBinary(op string, left, right ast.Expression) (runtime.Value, bool, error) {
	if lInt, ok := intLiteralValue(left); ok {
		if rInt, ok := intLiteralValue(right); ok {
			return foldIntInt(op, lInt, rInt)
		}
		if rFloat, ok := floatLiteralValue(right); ok {
			return foldFloatFloat(op, float64(lInt), rFloat)
		}
	}
	if lFloat, ok := floatLiteralValue(left); ok {
		if rFloat, ok := floatLiteralValue(right); ok {
			return foldFloatFloat(op, lFloat, rFloat)
		}
		if rInt, ok := intLiteralValue(right); ok {
			return foldFloatFloat(op, lFloat, float64(rInt))
		}
	}
	if lStr, ok := stringLiteralValue(left); ok {
		if rStr, ok := stringLiteralValue(right); ok {
			return foldStringString(op, lStr, rStr)
		}
	}
	if lBool, ok := boolLiteralValue(left); ok {
		if rBool, ok := boolLiteralValue(right); ok {
			return foldBoolBool(op, lBool, rBool)
		}
	}
	return nil, false, nil
}

func intLiteralValue(expr ast.Expression) (int64, bool) {
	lit, ok := expr.(*ast.IntegerLiteral)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(lit.Value, 0, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func floatLiteralValue(expr ast.Expression) (float64, bool) {
	lit, ok := expr.(*ast.FloatLiteral)
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(lit.Value, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

func stringLiteralValue(expr ast.Expression) (string, bool) {
	lit, ok := expr.(*ast.StringLiteral)
	if !ok || lit.Triple {
		return "", false
	}
	return lit.Value, true
}

func boolLiteralValue(expr ast.Expression) (bool, bool) {
	lit, ok := expr.(*ast.Literal)
	if !ok {
		return false, false
	}
	b, ok := lit.Value.(bool)
	if !ok {
		return false, false
	}
	return b, true
}

func foldIntInt(op string, l, r int64) (runtime.Value, bool, error) {
	switch op {
	case "+":
		return runtime.Int{Value: new(big.Int).Add(big.NewInt(l), big.NewInt(r))}, true, nil
	case "-":
		return runtime.Int{Value: new(big.Int).Sub(big.NewInt(l), big.NewInt(r))}, true, nil
	case "*":
		return runtime.Int{Value: new(big.Int).Mul(big.NewInt(l), big.NewInt(r))}, true, nil
	case "//":
		if r == 0 {
			// Defer to runtime so the throw stays catchable (eval parity).
			return nil, false, nil
		}
		if l == math.MinInt64 && r == -1 {
			return runtime.Int{Value: new(big.Int).Neg(big.NewInt(l))}, true, nil
		}
		// Floor semantics: Go's `/` truncates toward zero.
		q := l / r
		if (l^r) < 0 && q*r != l {
			q--
		}
		return runtime.NewInt64(q), true, nil
	case "%":
		if r == 0 {
			return nil, false, nil
		}
		// Floor semantics: sign of result follows divisor.
		m := l % r
		if m != 0 && (m^r) < 0 {
			m += r
		}
		return runtime.NewInt64(m), true, nil
	case "==":
		return runtime.Bool{Value: l == r}, true, nil
	case "!=":
		return runtime.Bool{Value: l != r}, true, nil
	case "<":
		return runtime.Bool{Value: l < r}, true, nil
	case "<=":
		return runtime.Bool{Value: l <= r}, true, nil
	case ">":
		return runtime.Bool{Value: l > r}, true, nil
	case ">=":
		return runtime.Bool{Value: l >= r}, true, nil
	}
	return nil, false, nil
}

func foldFloatFloat(op string, l, r float64) (runtime.Value, bool, error) {
	switch op {
	case "+":
		return runtime.Float{Value: l + r}, true, nil
	case "-":
		return runtime.Float{Value: l - r}, true, nil
	case "*":
		return runtime.Float{Value: l * r}, true, nil
	case "==":
		return runtime.Bool{Value: l == r}, true, nil
	case "!=":
		return runtime.Bool{Value: l != r}, true, nil
	case "<":
		return runtime.Bool{Value: l < r}, true, nil
	case "<=":
		return runtime.Bool{Value: l <= r}, true, nil
	case ">":
		return runtime.Bool{Value: l > r}, true, nil
	case ">=":
		return runtime.Bool{Value: l >= r}, true, nil
	}
	return nil, false, nil
}

func foldStringString(op string, l, r string) (runtime.Value, bool, error) {
	switch op {
	case "+":
		return runtime.String{Value: l + r}, true, nil
	case "==":
		return runtime.Bool{Value: l == r}, true, nil
	case "!=":
		return runtime.Bool{Value: l != r}, true, nil
	case "<":
		return runtime.Bool{Value: l < r}, true, nil
	case "<=":
		return runtime.Bool{Value: l <= r}, true, nil
	case ">":
		return runtime.Bool{Value: l > r}, true, nil
	case ">=":
		return runtime.Bool{Value: l >= r}, true, nil
	}
	return nil, false, nil
}

func foldBoolBool(op string, l, r bool) (runtime.Value, bool, error) {
	switch op {
	case "==":
		return runtime.Bool{Value: l == r}, true, nil
	case "!=":
		return runtime.Bool{Value: l != r}, true, nil
	}
	return nil, false, nil
}

func (c *Compiler) compileAssertCall(expr *ast.CallExpression) error {
	if len(expr.Arguments) < 1 || len(expr.Arguments) > 2 {
		return fmt.Errorf("assert expects (condition) or (condition, message)")
	}
	for _, arg := range expr.Arguments {
		if arg.Name != nil {
			return fmt.Errorf("assert does not accept named arguments")
		}
	}
	line, col := expr.Token.Line, expr.Token.Column
	if c.AssertionsDisabled {
		c.emitConstant(runtime.Null{}, line, col)
		return nil
	}
	cond := expr.Arguments[0].Value
	if err := c.compileExpression(cond); err != nil {
		return err
	}
	c.emitAt(OpCheckAssertBool, line, col)
	c.emitAt(OpNot, line, col)
	jumpEnd := c.emitJump(OpJumpIfFalse, line, col)
	if len(expr.Arguments) == 2 {
		if err := c.compileExpression(expr.Arguments[1].Value); err != nil {
			return err
		}
	} else {
		c.emitConstant(runtime.String{Value: "assertion failed: " + cond.String()}, line, col)
	}
	classIndex := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "AssertionError"})
	c.emitAt(OpMakeError, line, col, classIndex, 1)
	c.emitAt(OpThrow, line, col)
	c.patchJump(jumpEnd)
	c.emitConstant(runtime.Null{}, line, col)
	return nil
}

// compileConditionAndJumpIfFalse compiles cond and emits a jump that fires
// when cond is logically false. When cond is a typed-int infix comparison,
// emits a single fused OpJumpIfNot<Cmp>Int opcode (Phase 11) and returns its
// patch position. Otherwise emits the unfused [cond; OpJumpIfFalse] pair.
func (c *Compiler) compileConditionAndJumpIfFalse(cond ast.Expression, line, column int) (int, error) {
	if infix, ok := cond.(*ast.InfixExpression); ok {
		if slot, divisor, op, ok := c.tryFuseModZeroBranch(infix); ok {
			c.emitAt(op, line, column, -1, slot, divisor)
			return len(c.chunk.Instructions) - 1, nil
		}
		fusedOp, fused := fusedCompareJumpOpFor(infix.Operator)
		if fused {
			if slot, literal, ok := c.intLocalAndLiteral(infix.Left, infix.Right); ok {
				c.emitAt(OpJumpIfLocalCmpIntConst, line, column, -1, slot, literal, int64(fusedOp))
				return len(c.chunk.Instructions) - 1, nil
			}
			if slot, global, ok := c.intLocalAndGlobal(infix.Left, infix.Right); ok {
				c.emitAt(OpJumpIfLocalCmpIntGlobal, line, column, -1, slot, global, int64(fusedOp))
				return len(c.chunk.Instructions) - 1, nil
			}
		}
		if fused && c.staticIntExpr(infix.Left) && c.staticIntExpr(infix.Right) {
			if err := c.compileExpression(infix.Left); err != nil {
				return 0, err
			}
			if err := c.compileExpression(infix.Right); err != nil {
				return 0, err
			}
			return c.emitJump(fusedOp, line, column), nil
		}
	}
	if err := c.compileExpression(cond); err != nil {
		return 0, err
	}
	return c.emitJump(OpJumpIfFalse, line, column), nil
}

// tryFuseModZeroBranch matches `<local> % <const_int> == 0` (and !=, and the
// reversed `0 == <local>%<const>` form). On a match returns the local slot,
// divisor, and the matching fused opcode (NotZero opcode for `==`, Zero
// opcode for `!=`, because both jump when the body should be skipped).
func (c *Compiler) tryFuseModZeroBranch(infix *ast.InfixExpression) (int64, int64, Op, bool) {
	if infix.Operator != "==" && infix.Operator != "!=" {
		return 0, 0, 0, false
	}
	modExpr, zero := infix.Left, infix.Right
	if !isIntZeroLiteral(zero) {
		modExpr, zero = infix.Right, infix.Left
		if !isIntZeroLiteral(zero) {
			return 0, 0, 0, false
		}
	}
	mod, ok := modExpr.(*ast.InfixExpression)
	if !ok || mod.Operator != "%" {
		return 0, 0, 0, false
	}
	ident, ok := mod.Left.(*ast.Identifier)
	if !ok {
		return 0, 0, 0, false
	}
	b, found := c.resolveName(ident.Value)
	if !found || b.kind != "local" || b.typ != "int" {
		return 0, 0, 0, false
	}
	divLit, ok := mod.Right.(*ast.IntegerLiteral)
	if !ok {
		return 0, 0, 0, false
	}
	divisor, err := strconv.ParseInt(divLit.Value, 10, 64)
	if err != nil || divisor == 0 {
		return 0, 0, 0, false
	}
	op := OpJumpIfModNotZero
	if infix.Operator == "!=" {
		op = OpJumpIfModZero
	}
	return b.slot, divisor, op, true
}

func (c *Compiler) intLocalAndGlobal(left ast.Expression, right ast.Expression) (int64, int64, bool) {
	l, ok := left.(*ast.Identifier)
	if !ok {
		return 0, 0, false
	}
	r, ok := right.(*ast.Identifier)
	if !ok {
		return 0, 0, false
	}
	lb, found := c.resolveName(l.Value)
	if !found || lb.kind != "local" || lb.typ != "int" {
		return 0, 0, false
	}
	rb, found := c.resolveName(r.Value)
	if !found || rb.kind != "global" || rb.typ != "int" {
		return 0, 0, false
	}
	return lb.slot, rb.slot, true
}

func (c *Compiler) intLocalAndLiteral(left ast.Expression, right ast.Expression) (int64, int64, bool) {
	ident, ok := left.(*ast.Identifier)
	if !ok {
		return 0, 0, false
	}
	b, found := c.resolveName(ident.Value)
	if !found || b.kind != "local" || b.typ != "int" {
		return 0, 0, false
	}
	lit, ok := right.(*ast.IntegerLiteral)
	if !ok {
		return 0, 0, false
	}
	literal, err := strconv.ParseInt(lit.Value, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	return b.slot, literal, true
}

func isIntZeroLiteral(e ast.Expression) bool {
	lit, ok := e.(*ast.IntegerLiteral)
	if !ok {
		return false
	}
	v, err := strconv.ParseInt(lit.Value, 10, 64)
	return err == nil && v == 0
}

// fusedCompareJumpOpFor maps an infix comparison operator to the corresponding
// fused compare-and-skip-body opcode. Returns (op, true) on match.
func fusedCompareJumpOpFor(operator string) (Op, bool) {
	switch operator {
	case "<":
		return OpJumpIfNotLessInt, true
	case "<=":
		return OpJumpIfNotLessEqualInt, true
	case ">":
		return OpJumpIfNotGreaterInt, true
	case ">=":
		return OpJumpIfNotGreaterEqualInt, true
	case "==":
		return OpJumpIfNotEqualInt, true
	case "!=":
		return OpJumpIfEqualInt, true
	}
	return 0, false
}

// staticIntExpr reports whether expr is provably of static type "int" at
// compile time. Used to decide whether to emit type-specialized integer
// opcodes (OpAddInt, OpSubInt, etc.).
func (c *Compiler) staticIntExpr(expr ast.Expression) bool {
	switch e := expr.(type) {
	case *ast.IntegerLiteral:
		return true
	case *ast.Identifier:
		b, ok := c.resolveName(e.Value)
		return ok && b.typ == "int"
	case *ast.InfixExpression:
		switch e.Operator {
		case "+", "-", "*", "//", "%":
			return c.staticIntExpr(e.Left) && c.staticIntExpr(e.Right)
		}
	case *ast.PrefixExpression:
		if e.Operator == "-" {
			return c.staticIntExpr(e.Right)
		}
	case *ast.CallExpression:
		return c.callExprReturnsType(e, "int")
	case *ast.CastExpression:
		return strings.EqualFold(c.bytecodeTypeName(e.Type), "int")
	case *ast.SelectorExpression:
		return c.selectorReturnsType(e, "int")
	}
	return false
}

// selectorReturnsType reports whether `obj.field` resolves to a class
// field whose declared type matches `want`. Lets staticIntExpr (and
// friends) propagate int/string/bool through `this.fieldname` access
// inside methods of typed classes.
func (c *Compiler) selectorReturnsType(sel *ast.SelectorExpression, want string) bool {
	typeName := c.staticReceiverType(sel.Object)
	if typeName == "" {
		return false
	}
	classIndex, ok := c.classes[strings.ToLower(typeName)]
	if !ok {
		return false
	}
	classInfo := c.chunk.Classes[classIndex]
	for i, name := range classInfo.FieldNames {
		if strings.EqualFold(name, sel.Name.Value) {
			if i < len(classInfo.FieldTypes) {
				return strings.EqualFold(classInfo.FieldTypes[i], want)
			}
			return false
		}
	}
	return false
}

// staticReceiverType returns the class name of `expr` when it can be
// determined at compile time. Handles plain identifiers (via
// expressionStaticType) and the `this` keyword (via the enclosing
// class stack).
func (c *Compiler) staticReceiverType(expr ast.Expression) string {
	if ident, ok := expr.(*ast.Identifier); ok && strings.EqualFold(ident.Value, "this") {
		if len(c.classStack) == 0 {
			return ""
		}
		idx := c.classStack[len(c.classStack)-1]
		if idx < 0 || int(idx) >= len(c.chunk.Classes) {
			return ""
		}
		return c.chunk.Classes[idx].Name
	}
	return c.instanceStaticType(expr)
}

// instanceStaticType is the static type of a member access receiver, or "" when a type parameter hides the declaration of that name.
func (c *Compiler) instanceStaticType(expr ast.Expression) string {
	typeName := c.expressionStaticType(expr)
	if c.namesTypeParameter(typeName) {
		return ""
	}
	return typeName
}

// callExprReturnsType reports whether a call to `e` is provably of the
// given return type. Handles direct-name function calls and
// `this.method()` / `typedReceiver.method()` style method calls.
func (c *Compiler) callExprReturnsType(e *ast.CallExpression, want string) bool {
	if ident, ok := e.Callee.(*ast.Identifier); ok {
		indices, found := c.topLevelCallee(ident.Value)
		if !found {
			return false
		}
		for _, idx := range indices {
			if !returnsDeclaredType(c.chunk.Functions[idx]) || !strings.EqualFold(c.chunk.Functions[idx].ReturnType, want) {
				return false
			}
		}
		return true
	}
	if sel, ok := e.Callee.(*ast.SelectorExpression); ok {
		typeName := c.instanceStaticType(sel.Object)
		if typeName == "" {
			return false
		}
		classIndex, ok := c.classes[strings.ToLower(typeName)]
		if !ok {
			return false
		}
		classInfo := c.chunk.Classes[classIndex]
		indices, ok := classInfo.Methods[strings.ToLower(sel.Name.Value)]
		if !ok || len(indices) == 0 {
			return false
		}
		indices = c.mergedClassOverloads(classInfo, strings.ToLower(sel.Name.Value), indices, false)
		for _, idx := range indices {
			if idx < 0 || int(idx) >= len(c.chunk.Functions) {
				return false
			}
			if !returnsDeclaredType(c.chunk.Functions[idx]) || !strings.EqualFold(c.chunk.Functions[idx].ReturnType, want) {
				return false
			}
		}
		return true
	}
	return false
}

// topLevelCallee returns the overloads a call to name reaches, or false when a binding in scope shadows the function.
func (c *Compiler) topLevelCallee(name string) ([]int64, bool) {
	if _, shadowed := c.resolveName(name); shadowed {
		return nil, false
	}
	indices := c.funcs[strings.ToLower(name)]
	if len(indices) == 0 {
		return nil, false
	}
	for _, idx := range indices {
		if idx < 0 || int(idx) >= len(c.chunk.Functions) || c.chunk.Functions[idx].Name != name {
			return nil, false
		}
	}
	return indices, true
}

// returnsDeclaredType reports a callable whose call yields its declared return type rather than a Task, generator or decorator result.
func returnsDeclaredType(fn FunctionInfo) bool {
	return !fn.Async && !fn.IsGenerator && len(fn.Decorators) == 0
}

// staticStringExpr reports whether expr is provably of static type
// `string` at compile time. Used to decide whether to emit OpAddString
// for `string + string`, mirroring staticIntExpr for the int arith
// opcodes. Nested concatenations like `"a" + b + "c"` produce a static
// string when every leaf is statically typed.
func (c *Compiler) staticStringExpr(expr ast.Expression) bool {
	switch e := expr.(type) {
	case *ast.StringLiteral:
		return true
	case *ast.Identifier:
		b, ok := c.resolveName(e.Value)
		return ok && b.typ == "string"
	case *ast.InfixExpression:
		if e.Operator == "+" {
			return c.staticStringExpr(e.Left) && c.staticStringExpr(e.Right)
		}
	case *ast.CallExpression:
		return c.callExprReturnsType(e, "string")
	case *ast.SelectorExpression:
		return c.selectorReturnsType(e, "string")
	case *ast.CastExpression:
		return strings.EqualFold(c.bytecodeTypeName(e.Type), "string")
	}
	return false
}

func callSpreadIndex(args []ast.CallArgument) (int, bool) {
	for i, arg := range args {
		if arg.Spread {
			return i, true
		}
	}
	return -1, false
}

// compileSpreadCallArguments compiles every argument and returns one meta operand each (spread / positional / name index) so trailing and named args survive.
func (c *Compiler) compileSpreadCallArguments(args []ast.CallArgument, hints []string) ([]int64, error) {
	meta := make([]int64, 0, len(args))
	for i, arg := range args {
		hint := ""
		if hints != nil {
			hint = hints[i]
		}
		if err := c.compileExpressionWithExpected(arg.Value, hint); err != nil {
			return nil, err
		}
		switch {
		case arg.Spread:
			meta = append(meta, spreadArgMeta)
		case arg.Name != nil:
			idx := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: arg.Name.Value})
			meta = append(meta, idx)
		default:
			meta = append(meta, positionalArgMeta)
		}
	}
	return meta, nil
}

func listHasSpread(elements []ast.Expression) bool {
	for _, e := range elements {
		if _, ok := e.(*ast.SpreadExpression); ok {
			return true
		}
	}
	return false
}

// compileDictLiteralWithSpread builds the dict left to right: each run of plain entries is a dict merged in like a spread source.
func (c *Compiler) compileDictLiteralWithSpread(expr *ast.DictLiteral) error {
	line, column := expr.Token.Line, expr.Token.Column
	started := false
	run := 0
	flush := func() {
		if run == 0 && started {
			return
		}
		c.emitAt(OpBuildDict, line, column, int64(run))
		if started {
			c.emitAt(OpDictSpread, line, column)
		}
		started = true
		run = 0
	}
	for _, entry := range expr.Entries {
		if entry.Spread {
			flush()
			if err := c.compileExpression(entry.Value); err != nil {
				return err
			}
			c.emitAt(OpDictSpread, entry.SpreadLine(line), column)
			continue
		}
		if err := c.compileExpression(entry.Key); err != nil {
			return err
		}
		if err := c.compileExpression(entry.Value); err != nil {
			return err
		}
		run++
	}
	if run > 0 {
		flush()
	}
	return nil
}

func (c *Compiler) compileSetLiteralWithSpread(expr *ast.SetLiteral) error {
	line, column := expr.Token.Line, expr.Token.Column
	started := false
	run := 0
	flush := func() {
		if run == 0 && started {
			return
		}
		c.emitAt(OpBuildSet, line, column, int64(run))
		if started {
			c.emitAt(OpSetSpread, line, column)
		}
		started = true
		run = 0
	}
	for _, element := range expr.Elements {
		if spread, ok := element.(*ast.SpreadExpression); ok {
			flush()
			if err := c.compileExpression(spread.Value); err != nil {
				return err
			}
			c.emitAt(OpSetSpread, spread.Token.Line, spread.Token.Column)
			continue
		}
		if err := c.compileExpression(element); err != nil {
			return err
		}
		run++
	}
	if run > 0 {
		flush()
	}
	return nil
}

func (c *Compiler) selectFunctionCallSpread(name string) (int64, error) {
	indices := c.funcs[strings.ToLower(name)]
	if len(indices) == 0 {
		if c.namesLocalInterface(name) {
			return 0, fmt.Errorf("%s is not callable", name)
		}
		return 0, fmt.Errorf("unknown function %s", name)
	}
	if len(indices) > 1 {
		return 0, fmt.Errorf("cannot use spread with overloaded function %s", name)
	}
	return indices[0], nil
}

// compileParentCallArguments compiles parent-call arguments with the selected overload's parameter types when known.
func (c *Compiler) compileParentCallArguments(selected int64, args []ast.Expression, expr *ast.CallExpression) error {
	if selected >= 0 && int(selected) < len(c.chunk.Functions) {
		return c.compileOrderedArguments(c.parentBoundFunction(selected), args, expr.Arguments, 1, expr.Token.Line, expr.Token.Column)
	}
	for _, arg := range args {
		if err := c.compileExpression(arg); err != nil {
			return err
		}
	}
	return nil
}

// parentBoundFunction substitutes extends-clause type arguments into an ancestor method's parameter types.
func (c *Compiler) parentBoundFunction(selected int64) FunctionInfo {
	function := c.chunk.Functions[selected]
	if len(c.classStack) == 0 {
		return function
	}
	bindings := map[string]string{}
	for ci := c.classStack[len(c.classStack)-1]; ci >= 0 && int(ci) < len(c.chunk.Classes); {
		class := c.chunk.Classes[ci]
		parent := class.ParentIndex
		if parent < 0 || int(parent) >= len(c.chunk.Classes) {
			return function
		}
		next := map[string]string{}
		for i, param := range c.chunk.Classes[parent].TypeParameters {
			if i < len(class.ParentArguments) {
				arg := strings.TrimSpace(class.ParentArguments[i])
				if bound, ok := bindings[strings.ToLower(arg)]; ok {
					arg = bound
				}
				next[strings.ToLower(param)] = arg
			}
		}
		bindings = next
		if classOwnsFunction(c.chunk.Classes[parent], selected) {
			break
		}
		ci = parent
	}
	if len(bindings) == 0 {
		return function
	}
	types := append([]string(nil), function.ParamTypes...)
	for i, typ := range types {
		if bound, ok := bindings[strings.ToLower(typ)]; ok && !shadowsClassTypeParameter(function.TypeParameters, typ) {
			types[i] = bound
		}
	}
	function.ParamTypes = types
	return function
}

func classOwnsFunction(class ClassInfo, index int64) bool {
	for _, ctor := range class.ConstructorIndices {
		if ctor == index {
			return true
		}
	}
	for _, indices := range class.Methods {
		for _, candidate := range indices {
			if candidate == index {
				return true
			}
		}
	}
	return false
}

// methodLiteralHints types int-literal method args when every reachable override agrees on float or decimal.
func (c *Compiler) methodLiteralHints(selector *ast.SelectorExpression, args []ast.CallArgument) []string {
	hints := make([]string, len(args))
	hasLiteral := false
	for _, arg := range args {
		if arg.Name != nil || arg.Spread {
			return hints
		}
		hasLiteral = hasLiteral || ast.HasIntegerLiteralResult(arg.Value)
	}
	if !hasLiteral {
		return hints
	}
	typeName := c.instanceStaticType(selector.Object)
	classIndex, ok := c.classes[strings.ToLower(typeName)]
	if !ok || typeName == "" || c.exportedClasses[strings.ToLower(typeName)] || !c.classShapeFinal(classIndex) {
		return hints
	}
	method := strings.ToLower(selector.Name.Value)
	if _, foreignParent := c.crossModuleBoundary(c.chunk.Classes[classIndex]); foreignParent {
		return hints
	}
	candidates, _ := c.lookupMethod(c.chunk.Classes[classIndex], method)
	candidates = append([]int64(nil), candidates...)
	for i := range c.chunk.Classes {
		for ancestor := c.chunk.Classes[i].ParentIndex; ancestor >= 0 && int(ancestor) < len(c.chunk.Classes); ancestor = c.chunk.Classes[ancestor].ParentIndex {
			if ancestor == classIndex {
				if c.exportedClasses[strings.ToLower(c.chunk.Classes[i].Name)] {
					return make([]string, len(args))
				}
				candidates = append(candidates, c.chunk.Classes[i].Methods[method]...)
				break
			}
		}
	}
	for i, arg := range args {
		if !ast.HasIntegerLiteralResult(arg.Value) {
			continue
		}
		agreed := ""
		for _, index := range candidates {
			fn := &c.chunk.Functions[index]
			min, max, variadic := bytecodeFunctionArityRange(fn, 1)
			if variadic {
				agreed = ""
				break
			}
			if len(args) < min || len(args) > max {
				continue
			}
			typ := ast.IntegerLiteralTarget(parsedBindingRef(c.expandRecordedTypeAlias(fn.ParamTypes[i+1])))
			if (typ != "float" && typ != "decimal") || (agreed != "" && agreed != typ) {
				agreed = ""
				break
			}
			agreed = typ
		}
		hints[i] = agreed
	}
	return hints
}

// compileParentConstructorByName calls a parent constructor whose spread or named arguments are bound while running.
func (c *Compiler) compileParentConstructorByName(expr *ast.CallExpression) error {
	resolved, ok := c.resolveName("this")
	if !ok {
		return fmt.Errorf("parent constructor is only available inside instance methods")
	}
	if resolved.kind == "local" {
		c.emitAt(OpGetLocal, expr.Token.Line, expr.Token.Column, resolved.slot)
	} else {
		c.emitAt(OpGetGlobal, expr.Token.Line, expr.Token.Column, resolved.slot)
	}
	meta, err := c.compileSpreadCallArguments(expr.Arguments, c.parentArgumentHints("", expr.Arguments))
	if err != nil {
		return err
	}
	c.emitPlantIntLiteralArgs(expr, true)
	operands := append([]int64{c.classStack[len(c.classStack)-1], int64(len(expr.Arguments))}, meta...)
	c.emitAt(OpCallParentConstructor, expr.Token.Line, expr.Token.Column, operands...)
	return nil
}

// compileParentMethodSpread emits parent.method() with a spread argument, whose values and overload are known only at run time.
func (c *Compiler) compileParentMethodSpread(expr *ast.CallExpression, name string) error {
	if err := c.compileExpression(&ast.Identifier{Token: expr.Token, Value: "this"}); err != nil {
		return err
	}
	meta, err := c.compileSpreadCallArguments(expr.Arguments, c.parentArgumentHints(name, expr.Arguments))
	if err != nil {
		return err
	}
	operands := append([]int64{c.classStack[len(c.classStack)-1], c.addConstant(runtime.String{Value: name}), int64(len(expr.Arguments))}, meta...)
	c.emitPlantCallTypeArgs(expr)
	c.emitPlantSpreadLiterals(expr)
	c.emitAt(OpCallParentMethodNamed, expr.Token.Line, expr.Token.Column, operands...)
	return nil
}

// compileCrossModuleParentNamed emits a named parent call (nameIndex -1 for the constructor) whose arguments the parent's home chunk binds at run time.
func (c *Compiler) compileCrossModuleParentNamed(expr *ast.CallExpression, nameIndex int64) error {
	resolved, ok := c.resolveName("this")
	if !ok {
		return fmt.Errorf("parent call is only available inside instance methods")
	}
	if resolved.kind == "local" {
		c.emitAt(OpGetLocal, expr.Token.Line, expr.Token.Column, resolved.slot)
	} else {
		c.emitAt(OpGetGlobal, expr.Token.Line, expr.Token.Column, resolved.slot)
	}
	operands := []int64{c.classStack[len(c.classStack)-1]}
	op := OpCallParentConstructorNamed
	if nameIndex >= 0 {
		op = OpCallParentMethodNamed
		operands = append(operands, nameIndex)
	}
	operands = append(operands, int64(len(expr.Arguments)))
	for _, arg := range expr.Arguments {
		if err := c.compileExpression(arg.Value); err != nil {
			return err
		}
		argNameIndex := int64(-1)
		if arg.Name != nil {
			argNameIndex = c.addConstant(runtime.String{Value: arg.Name.Value})
		}
		operands = append(operands, argNameIndex)
	}
	if nameIndex >= 0 {
		c.emitPlantCallTypeArgs(expr)
	}
	c.emitPlantIntLiteralArgs(expr, true)
	c.emitAt(op, expr.Token.Line, expr.Token.Column, operands...)
	return nil
}

// emitPlantSpreadLiterals stages the integer literals of a call with written-out spreads, at their positions once the spreads expand.
func (c *Compiler) emitPlantSpreadLiterals(expr *ast.CallExpression) {
	operands := []int64{0}
	for i, literal := range ast.SpreadIntegerLiterals(expr.Arguments) {
		if literal {
			operands = append(operands, int64(i))
		}
	}
	if operands[0] = int64(len(operands) - 1); operands[0] > 0 {
		c.emitAt(OpPlantIntLiteralArgs, expr.Token.Line, expr.Token.Column, operands...)
	}
}

// emitPlantIntLiteralArgs stages a method call's integer-literal argument positions for runtime overload selection.
func (c *Compiler) emitPlantIntLiteralArgs(expr *ast.CallExpression, allowNamed bool) {
	operands := []int64{0}
	var marks []int64
	for i, arg := range expr.Arguments {
		if (arg.Name != nil && !allowNamed) || arg.Spread {
			return
		}
		if ast.IsIntegerLiteral(arg.Value) {
			operands = append(operands, int64(i))
		} else if slot, ok := c.literalMarks[arg.Value]; ok {
			marks = append(marks, int64(i), slot)
		}
	}
	if len(operands) == 1 && len(marks) == 0 {
		return
	}
	operands[0] = int64(len(operands) - 1)
	if len(marks) > 0 {
		c.emitAt(OpPlantBranchLiteralArgs, expr.Token.Line, expr.Token.Column, append(operands, marks...)...)
		return
	}
	c.emitAt(OpPlantIntLiteralArgs, expr.Token.Line, expr.Token.Column, operands...)
}

func isAmbiguousOverload(err error) bool {
	return IsParityError(err) && strings.HasPrefix(err.Error(), "ambiguous overload for ")
}

// compileSpreadConstruction constructs a class whose constructor is selected from the evaluated arguments.
func (c *Compiler) compileSpreadConstruction(expr *ast.CallExpression, classIndex int64) error {
	meta, err := c.compileSpreadCallArguments(expr.Arguments, c.sharedArgumentHints(c.chunk.Classes[classIndex].ConstructorIndices, expr.Arguments, 1))
	if err != nil {
		return err
	}
	operands := append([]int64{classIndex, int64(len(expr.Arguments))}, meta...)
	c.emitPlantCallTypeBindings(expr, c.chunk.Classes[classIndex].TypeParameters)
	c.emitPlantIntLiteralArgs(expr, true)
	c.emitAt(OpConstructClassSpread, expr.Token.Line, expr.Token.Column, operands...)
	return nil
}

// compileOverloadedSpreadCall invokes an overload set as a value with spread arguments; the VM picks the overload once the spread is expanded.
func (c *Compiler) compileOverloadedSpreadCall(indices []int64, expr *ast.CallExpression) error {
	c.emitMakeOverloaded(indices, expr)
	meta, err := c.compileSpreadCallArguments(expr.Arguments, c.sharedArgumentHints(indices, expr.Arguments, 0))
	if err != nil {
		return err
	}
	operands := append([]int64{c.addConstant(runtime.String{Value: "__invoke"}), int64(len(expr.Arguments))}, meta...)
	c.emitPlantCallTypeArgs(expr)
	c.emitAt(OpMethodCallSpread, expr.Token.Line, expr.Token.Column, operands...)
	return nil
}

// emitMakeOverloaded pushes the overloads that may answer expr, marked as the callee of that one call.
func (c *Compiler) emitMakeOverloaded(indices []int64, expr *ast.CallExpression) {
	c.emitAt(OpMakeOverloaded, expr.Token.Line, expr.Token.Column, append(slices.Clone(indices), -1)...)
}

// compileRuntimeOverloadedCall invokes an overload set as a value so the VM picks the overload from the runtime arguments.
func (c *Compiler) compileRuntimeOverloadedCall(indices []int64, expr *ast.CallExpression) error {
	c.emitMakeOverloaded(indices, expr)
	hints := c.sharedArgumentHints(indices, expr.Arguments, 0)
	nameIndex := c.addConstant(runtime.String{Value: "__invoke"})
	operands, named := []int64{nameIndex, int64(len(expr.Arguments))}, false
	for i, arg := range expr.Arguments {
		if err := c.compileExpressionWithExpected(arg.Value, hints[i]); err != nil {
			return err
		}
		argName := int64(-1)
		if arg.Name != nil {
			argName, named = c.addConstant(runtime.String{Value: arg.Name.Value}), true
		}
		operands = append(operands, argName)
	}
	c.emitPlantCallTypeArgs(expr)
	c.emitPlantIntLiteralArgs(expr, named)
	if named {
		c.emitAt(OpMethodCallNamed, expr.Token.Line, expr.Token.Column, operands...)
		return nil
	}
	c.emitAt(OpMethodCall, expr.Token.Line, expr.Token.Column, operands[:2]...)
	return nil
}

// namedCallToInheritedStatic reports a named-argument call that binds at run time: to an undeclared static (a __callStatic hook must reject the names) or to one inherited from another module.
func (c *Compiler) namedCallToInheritedStatic(classIndex int64, name string, args []ast.CallArgument, typed bool) bool {
	named := false
	for _, arg := range args {
		if arg.Name != nil {
			named = true
			break
		}
	}
	if !named {
		return false
	}
	indices, own := c.lookupStaticMethod(c.chunk.Classes[classIndex], name)
	if !own {
		return true
	}
	if _, spread := callSpreadIndex(args); spread {
		return false
	}
	picked, _, err := c.selectFunctionIndicesCall(name, indices, args, 0)
	if c.methodArgumentsDecide(indices, picked, err, args, 0) {
		return true
	}
	if typed && len(indices) > 1 && err == nil {
		return true
	}
	top := c.chunk.Classes[classIndex]
	for top.ParentIndex >= 0 && int(top.ParentIndex) < len(c.chunk.Classes) {
		top = c.chunk.Classes[top.ParentIndex]
	}
	return strings.Contains(top.ParentName, ".")
}

// Omitted bounds use concrete defaults so explicit null operands stay invalid.
func (c *Compiler) compileRangeOperands(expr *ast.RangeExpression) error {
	for i, part := range []ast.Expression{expr.Start, expr.End, expr.Step} {
		if part == nil {
			var value runtime.Value = runtime.Null{}
			if i == 0 {
				value = runtime.SmallInt{Value: 0}
			} else if i == 2 {
				value = runtime.SmallInt{Value: 1}
			}
			c.emitConstant(value, expr.Token.Line, expr.Token.Column)
		} else if err := c.compileExpression(part); err != nil {
			return err
		}
	}
	return nil
}

// fusablePrimReceiver reports a single-instruction slot receiver followed only by side-effect-free single-load arguments, so dropping the receiver load shifts no jump target.
func (c *Compiler) fusablePrimReceiver(receiverStart, argsStart, argc int) (Op, int64, bool) {
	if argsStart != receiverStart+1 || len(c.chunk.Instructions)-argsStart != argc {
		return 0, 0, false
	}
	for _, arg := range c.chunk.Instructions[argsStart:] {
		switch arg.Op {
		case OpConstant, OpGetLocal, OpGetGlobal:
		default:
			return 0, 0, false
		}
	}
	receiver := c.chunk.Instructions[receiverStart]
	switch receiver.Op {
	case OpGetGlobal:
		return OpPrimMethodGlobal, receiver.Operands[0], true
	case OpGetLocal:
		return OpPrimMethodLocal, receiver.Operands[0], true
	}
	return 0, 0, false
}

// emitEnumValue loads a same-module enum through its global so a use before the declaration runs fails as on the evaluator.
func (c *Compiler) emitEnumValue(enumConstIndex int64, line, column int) {
	if enumDef, ok := c.chunk.Constants[enumConstIndex].(*runtime.EnumDef); ok {
		c.emitAt(OpGetGlobal, line, column, c.globalSlot(enumDef.Name))
		return
	}
	c.emitAt(OpConstant, line, column, enumConstIndex)
}

// withoutNullable returns a copy of a nullable non-operator ref without its `?`.
func withoutNullable(ref *ast.TypeRef) (*ast.TypeRef, bool) {
	if ref == nil || !ref.Nullable || ref.Operator != "" {
		return ref, false
	}
	plain := *ref
	plain.Nullable = false
	return &plain, true
}

// emitInstanceofTarget emits the instanceof check of the value on the stack against typeName; match type patterns share it.
func (c *Compiler) emitInstanceofTarget(typeName string, rightType *ast.TypeRef, line, col int) {
	// The `?` is applied by the VM ahead of alias expansion, which drops it from a nullable union.
	rightType, nullable := withoutNullable(rightType)
	if rightType != nil {
		typeName = rightType.String()
		if resolved := c.resolveTypeRef(rightType); resolved.String() != rightType.String() {
			var resolvedNullable bool
			rightType, resolvedNullable = withoutNullable(resolved)
			nullable = nullable || resolvedNullable
			typeName = rightType.String()
		}
	}
	localName := ""
	if target, ok := c.instanceofExactTarget(rightType); ok {
		typeName = target
		if module, name, _ := parseExactInstanceofTarget(target); module == "" {
			localName = name
		}
	}
	if nullable {
		typeName = "?" + typeName
	}
	paramRef := rightType
	if paramRef == nil {
		paramRef = &ast.TypeRef{Name: typeName}
	}
	classParams := c.castClassTypeParams(paramRef)
	if localName != "" && classParams == "" {
		nullableFlag := int64(0)
		if nullable {
			nullableFlag = 1
		}
		c.emitAt(OpInstanceOfLocal, line, col, c.addConstant(runtime.String{Value: typeName}), c.addConstant(runtime.String{Value: localName}), nullableFlag)
		return
	}
	c.emitConstant(runtime.String{Value: typeName}, line, col)
	if classParams != "" {
		c.emitAt(OpInstanceOf, line, col, c.addConstant(runtime.String{Value: classParams}))
		return
	}
	c.emitAt(OpInstanceOf, line, col)
}

// signatureStaticallyAssignable rejects only static types that can never be callable; the runtime compares signatures.
func (c *Compiler) signatureStaticallyAssignable(sig *ast.TypeRef, actual string) bool {
	if actual == "null" {
		return sig.Nullable
	}
	bare := strings.TrimPrefix(actual, "?")
	if runtime.IsSignatureTypeString(bare) || isCallableTypeName(bare) {
		return true
	}
	return c.staticTypeHasInvoke(bare, map[string]bool{})
}

// aliasTypeTarget names the type a same-module alias of a class or plain type stands for.
func (c *Compiler) aliasTypeTarget(ident *ast.Identifier) (ast.Expression, bool) {
	alias, ok := c.typeAliases[strings.ToLower(ident.Value)]
	if !ok {
		return nil, false
	}
	return typealias.NameExpression(alias, ident.Token)
}

// fromImportedBuiltinAlias names the built-in type a from-imported alias stands for; it has no runtime value to take .type of.
func (c *Compiler) fromImportedBuiltinAlias(name string) (string, bool) {
	if _, imported := c.chunk.FromImports[name]; !imported || c.typeAliasLookup == nil {
		return "", false
	}
	if resolved, ok := c.resolveName(name); ok && resolved.kind != "global" {
		return "", false
	}
	expanded := typealias.ExpandString(name, c.typeAliasLookup)
	if expanded == name || !runtime.IsBuiltinTypeName(expanded) {
		return "", false
	}
	return strings.ToLower(expanded), true
}

// compileCompositeAliasType compiles .type of an alias of a composite type.
func (c *Compiler) compileCompositeAliasType(expr *ast.SelectorExpression, ident *ast.Identifier) bool {
	target, ok := c.expandedAliasTarget(ident.Value)
	if !ok {
		return false
	}
	if _, plain := typealias.NameExpression(target, ident.Token); plain {
		return false
	}
	line, col := expr.Token.Line, expr.Token.Column
	c.emitCompositeAliasType(ident.Token.Literal, target, line, col)
	return true
}

// expandedAliasTarget is the target of a same-module or from-imported alias with imported aliases expanded.
func (c *Compiler) expandedAliasTarget(name string) (*ast.TypeRef, bool) {
	resolved, bound := c.resolveName(name)
	if _, imported := c.chunk.FromImports[name]; imported {
		if c.typeAliasLookup == nil || (bound && resolved.kind != "global") {
			return nil, false
		}
		expanded := typealias.ExpandString(name, c.typeAliasLookup)
		if expanded == name {
			return nil, false
		}
		ref, err := parser.ParseTypeRef(expanded)
		return ref, err == nil
	}
	alias, ok := c.typeAliases[strings.ToLower(name)]
	if !ok || bound {
		return nil, false
	}
	if c.typeAliasLookup == nil {
		return alias, true
	}
	return typealias.Expand(alias, c.typeAliasLookup), true
}

// namesUnresolvedDeclaration reports whether a name with no binding still names something, as the identifier path accepts it.
func (c *Compiler) namesUnresolvedDeclaration(name string) bool {
	lower := strings.ToLower(name)
	if index, ok := c.classes[lower]; ok && int(index) < len(c.chunk.Classes) && c.chunk.Classes[index].Name == name {
		return true
	}
	if c.namesFunctionDeclaration(name) {
		return true
	}
	if index, ok := c.interfaces[lower]; ok && int(index) < len(c.chunk.Interfaces) && c.chunk.Interfaces[index].Name == name {
		return true
	}
	return runtime.IsBuiltinErrorClass(name) || runtime.IsBuiltinTypeName(strings.ToLower(name))
}

func (c *Compiler) namesEnum(enumConstIndex int64, name string) bool {
	enumDef, ok := c.chunk.Constants[enumConstIndex].(*runtime.EnumDef)
	return ok && enumDef.Name == name
}

func (c *Compiler) namesFunctionDeclaration(name string) bool {
	indices := c.funcs[strings.ToLower(name)]
	return len(indices) > 0 && int(indices[0]) < len(c.chunk.Functions) && c.chunk.Functions[indices[0]].Name == name
}

// moduleMember splits mod.Name where mod is an unshadowed import alias.
func (c *Compiler) moduleMember(expr ast.Expression) (*ast.Identifier, string, bool) {
	selector, ok := expr.(*ast.SelectorExpression)
	if !ok || selector.Optional || selector.Name == nil {
		return nil, "", false
	}
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok {
		return nil, "", false
	}
	if _, imported := c.moduleAliases[ident.Value]; !imported {
		return nil, "", false
	}
	if resolved, bound := c.resolveName(ident.Value); bound && (resolved.kind != "global" || !c.sourceModuleAliases[ident.Value]) {
		return nil, "", false
	}
	return ident, selector.Name.Value, true
}

// namesImportedType reports whether object spells an imported type rather than reading a variable.
func (c *Compiler) namesImportedType(object ast.Expression) bool {
	if ident, ok := object.(*ast.Identifier); ok {
		_, imported := c.chunk.FromImports[ident.Value]
		resolved, bound := c.resolveName(ident.Value)
		return imported && bound && resolved.kind == "global"
	}
	_, _, ok := c.moduleMember(object)
	return ok
}

// compileModuleAliasType compiles .type of mod.Alias for an exported alias that has no runtime value.
func (c *Compiler) compileModuleAliasType(expr *ast.SelectorExpression) bool {
	ident, member, ok := c.moduleMember(expr.Object)
	if !ok || c.typeAliasLookup == nil {
		return false
	}
	written := ident.Value + "." + member
	expanded := typealias.ExpandString(written, c.typeAliasLookup)
	if expanded == written {
		return false
	}
	target, err := parser.ParseTypeRef(expanded)
	if err != nil {
		return false
	}
	line, col := expr.Token.Line, expr.Token.Column
	if _, plain := typealias.NameExpression(target, ident.Token); plain {
		if !runtime.IsBuiltinTypeName(target.Name) {
			return false
		}
		c.emitConstant(runtime.Type{Name: strings.ToLower(target.Name)}, line, col)
		return true
	}
	c.emitCompositeAliasType(written, target, line, col)
	return true
}

// emitCompositeAliasType gives what T.type of the same binding gives: the class of a bound generic class, else a TypeError.
func (c *Compiler) emitCompositeAliasType(alias string, target *ast.TypeRef, line, col int) {
	if kind, className, _ := runtime.ClassifyTypeParamBinding(target); kind == runtime.TypeParamBindingClass {
		c.emitConstant(runtime.Type{Name: className[strings.LastIndexByte(className, '.')+1:]}, line, col)
		return
	}
	c.emitConstant(runtime.String{Value: runtime.TypeAliasNotClassError(alias, target.String()).Error()}, line, col)
	c.emitAt(OpMakeError, line, col, c.addConstant(runtime.String{Value: "TypeError"}), 1)
	c.emitAt(OpThrow, line, col)
	c.emitConstant(runtime.Null{}, line, col)
}

// namesBuiltinType reports whether object is a built-in type name written directly, whose statics it reaches.
func (c *Compiler) namesBuiltinType(object ast.Expression) bool {
	ident, ok := object.(*ast.Identifier)
	if !ok || !runtime.IsBuiltinTypeName(strings.ToLower(ident.Value)) {
		return false
	}
	_, bound := c.resolveName(ident.Value)
	return !bound
}
