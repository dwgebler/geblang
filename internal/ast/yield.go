package ast

// BlockContainsYield reports whether block yields outside any nested function, which makes its function a generator.
func BlockContainsYield(block *BlockStatement) bool {
	return blockContains(block, func(stmt Statement) bool {
		_, ok := stmt.(*YieldStatement)
		return ok
	})
}

// BlockContainsDefer reports whether block registers a deferred call outside any nested function.
func BlockContainsDefer(block *BlockStatement) bool {
	return blockContains(block, func(stmt Statement) bool {
		s, ok := stmt.(*SimpleStatement)
		return ok && s.Kind == "defer"
	})
}

func blockContains(block *BlockStatement, match func(Statement) bool) bool {
	if block == nil {
		return false
	}
	for _, stmt := range block.Statements {
		if statementContains(stmt, match) {
			return true
		}
	}
	return false
}

func statementContains(stmt Statement, match func(Statement) bool) bool {
	if match(stmt) {
		return true
	}
	switch s := stmt.(type) {
	case *IfStatement:
		if blockContains(s.Consequence, match) || blockContains(s.Alternative, match) {
			return true
		}
		for _, elseif := range s.ElseIfs {
			if blockContains(elseif.Body, match) {
				return true
			}
		}
	case *WhileStatement:
		return blockContains(s.Body, match)
	case *ForStatement:
		return blockContains(s.Body, match)
	case *WithStatement:
		return blockContains(s.Body, match)
	case *TryStatement:
		if blockContains(s.Body, match) || blockContains(s.Finally, match) {
			return true
		}
		for _, catch := range s.Catches {
			if blockContains(catch.Body, match) {
				return true
			}
		}
	case *MatchStatement:
		for _, c := range s.Cases {
			if blockContains(c.Body, match) {
				return true
			}
		}
	case *SelectStatement:
		if blockContains(s.Default, match) {
			return true
		}
		for _, c := range s.Cases {
			if blockContains(c.Body, match) {
				return true
			}
		}
	}
	return false
}
