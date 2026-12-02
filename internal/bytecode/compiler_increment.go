package bytecode

import (
	"fmt"

	"geblang/internal/ast"
	"geblang/internal/token"
)

func (c *Compiler) compileIncrement(operand ast.Expression, operator string, prefix bool, tok token.Token) error {
	line, column := tok.Line, tok.Column
	if ident, ok := operand.(*ast.Identifier); ok {
		resolved, found := c.resolveName(ident.Value)
		if !found {
			return fmt.Errorf("unknown bytecode name %s", ident.Value)
		}
		if resolved.typ == "int" {
			c.emitIntSlotIncrement(resolved, operator, line, column)
			if prefix {
				c.emitAt(OpPop, line, column)
				if resolved.kind == "local" {
					c.emitAt(OpGetLocal, line, column, resolved.slot)
				} else {
					c.emitAt(OpGetGlobal, line, column, resolved.slot)
				}
			}
			return nil
		}
	}
	lowering, err := ast.LowerIncrement(operand, operator, tok)
	if err != nil {
		return err
	}
	c.pushScope()
	defer c.popScope()
	for _, temp := range lowering.Temps {
		if err := c.compileExpression(temp.Value); err != nil {
			return err
		}
		c.emitAt(OpDefineLocal, line, column, c.defineLocal(temp.Name))
	}
	if err := c.compileAssignmentExpression(lowering.Assign); err != nil {
		return err
	}
	if !prefix {
		old, _ := c.resolveName(lowering.Old)
		c.emitAt(OpPop, line, column)
		c.emitAt(OpGetLocal, line, column, old.slot)
	}
	return nil
}

// emitIntSlotIncrement leaves the slot's previous value on the stack.
func (c *Compiler) emitIntSlotIncrement(resolved binding, operator string, line, column int) {
	local := resolved.kind == "local"
	switch {
	case operator == "++" && local:
		c.emitAt(OpIncLocalInt, line, column, resolved.slot)
	case operator == "++":
		c.emitAt(OpIncGlobalInt, line, column, resolved.slot)
	case local:
		c.emitAt(OpDecLocalInt, line, column, resolved.slot)
	default:
		c.emitAt(OpDecGlobalInt, line, column, resolved.slot)
	}
}
