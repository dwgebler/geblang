package bytecode

import (
	"strconv"

	"geblang/internal/ast"
	"geblang/internal/native"
)

// compileDeferStatement compiles the deferred call exactly as a direct call and stops it before its call instruction: the operands are evaluated here, and only that instruction waits for the frame to exit.
func (c *Compiler) compileDeferStatement(stmt *ast.SimpleStatement) error {
	call, ok := stmt.Value.(*ast.CallExpression)
	if !ok {
		return parityErrorf("bytecode compiler only supports deferring calls, not %T; use --disable-vm to run with the tree-walking evaluator", stmt.Value)
	}
	if c.callRunsDuringArguments(call) {
		call = deferThroughFunction(call, func(name string) bool { _, bound := c.resolveName(name); return bound })
	}
	line, column := stmt.Token.Line, stmt.Token.Column
	c.recordCallee(line, column, call.Callee)
	outer := c.deferredCall
	c.deferredCall = call
	err := c.compileExpressionWithExpected(call, "")
	c.deferredCall = outer
	if err != nil {
		return err
	}
	instructions := c.chunk.Instructions
	end := len(instructions)
	at := end - 1
	for at >= 0 && (instructions[at].Op == OpConstant || instructions[at].Op == OpSetTypeBindings) {
		at--
	}
	operands, ok := callOperandCount(instructions[at])
	if !ok {
		return parityErrorf("bytecode compiler does not support deferring %s; use --disable-vm to run with the tree-walking evaluator", call.Callee.String())
	}
	tail := append([]Instruction(nil), instructions[at:]...)
	for i := range tail {
		tail[i].Line, tail[i].Column = int32(line), clampColumn(column)
	}
	c.chunk.Instructions = instructions[:at]
	c.emitAt(OpDeferCall, line, column, int64(operands), -1)
	c.chunk.Instructions = append(c.chunk.Instructions, tail...)
	c.emitAt(OpDeferEnd, line, column)
	if selector, ok := call.Callee.(*ast.SelectorExpression); ok && selector.Optional && !selector.Parenthesized {
		// A null receiver lands here with the null still on the stack.
		c.retargetOptionalCall(at, end)
		c.emitAt(OpPop, line, column)
	}
	c.chunk.Instructions[at].Operands[1] = int64(len(c.chunk.Instructions))
	return nil
}

// retargetOptionalCall moves the receiver's null jump from the end of the direct call to the end of the deferred one.
func (c *Compiler) retargetOptionalCall(from, end int) {
	for i := from - 1; i >= 0; i-- {
		instruction := &c.chunk.Instructions[i]
		if instruction.Op == OpOptionalChain && instruction.Operands[0] == int64(end) {
			instruction.Operands[0] = int64(len(c.chunk.Instructions))
			return
		}
	}
}

// callRunsDuringArguments reports a call compiled without a single call instruction to stop at.
func (c *Compiler) callRunsDuringArguments(call *ast.CallExpression) bool {
	if ident, ok := call.Callee.(*ast.Identifier); ok {
		return ident.Value == "assert" || ident.Value == "dir"
	}
	module, name, ok := selectorName(call.Callee)
	if !ok || call.Callee.(*ast.SelectorExpression).Parenthesized {
		return false
	}
	if _, bound := c.resolveName(module); bound {
		return false
	}
	canonical := c.canonicalModule(module)
	return canonical == "reflect" || native.IsPureBuiltinModule(canonical) && !native.IsKnownBuiltinMember(canonical, name)
}

// deferThroughFunction rewrites f(args) as func(params) { f(params); }(args), so the arguments are evaluated apart from the call; names that are not variables stay in place.
func deferThroughFunction(call *ast.CallExpression, isVariable func(string) bool) *ast.CallExpression {
	inner, outer := *call, *call
	inner.Arguments = append([]ast.CallArgument(nil), call.Arguments...)
	outer.Arguments = nil
	fn := &ast.FunctionLiteral{Token: call.Token, Inline: true}
	for i, arg := range call.Arguments {
		if ident, ok := arg.Value.(*ast.Identifier); ok && !isVariable(ident.Value) {
			continue
		}
		param := &ast.Identifier{Token: call.Token, Value: "deferred#" + strconv.Itoa(i)}
		fn.Parameters = append(fn.Parameters, ast.Parameter{Name: param})
		inner.Arguments[i].Value = param
		outer.Arguments = append(outer.Arguments, ast.CallArgument{Value: arg.Value})
	}
	fn.Body = &ast.BlockStatement{Token: call.Token, Statements: []ast.Statement{&ast.ExpressionStatement{Token: call.Token, Expression: &inner}}}
	outer.Callee = fn
	return &outer
}

// callOperandCount is how many stack values a call instruction consumes.
func callOperandCount(instruction Instruction) (int, bool) {
	operand := func(i, extra int) (int, bool) { return int(instruction.Operands[i]) + extra, true }
	switch instruction.Op {
	case OpPrintln, OpPrint, OpExit, OpTypeOf, OpDump:
		return 1, true
	case OpRange, OpZRange:
		return operand(0, 0)
	case OpCall, OpCallSpread, OpConstructClass, OpConstructClassSpread, OpNativeCall, OpNativeCallNamed, OpNativeCallSpread, OpMakeError:
		return operand(1, 0)
	case OpCallStaticMethod, OpCallStaticMethodSpread:
		return operand(2, 0)
	case OpMethodCall, OpMethodCallNamed, OpMethodCallSpread, OpPrimMethod, OpCallResolvedMethod, OpCallImported, OpCallImportedStatic, OpCallParentConstructor, OpCallParentConstructorNamed:
		return operand(1, 1)
	case OpCallParentMethod, OpCallParentMethodNamed:
		return operand(2, 1)
	}
	return 0, false
}
