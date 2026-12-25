package evaluator

import (
	"database/sql"
	"fmt"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// dbTxOwner is the execution context a transaction belongs to: a server entry or the program, and the async task within it.
type dbTxOwner struct {
	entry any
	task  *runtime.Task
}

func (e *Evaluator) dbTxOwnerOf(call *ast.CallExpression) dbTxOwner {
	return dbTxOwner{entry: e.callerOf(call).entry(), task: runtime.OwningTask()}
}

// dbPoolCheck fails an untimed pool call whose only possible connections are held by the caller's own open transactions.
func (e *Evaluator) dbPoolCheck(call *ast.CallExpression, db *sql.DB) error {
	stats := db.Stats()
	max := stats.MaxOpenConnections
	if max <= 0 || stats.InUse < max {
		return nil
	}
	owner := e.dbTxOwnerOf(call)
	held := 0
	e.dbMu.Lock()
	for _, tx := range e.txs {
		// A transaction with a deadline frees its connection when the deadline passes.
		if _, expires := tx.ctx.Deadline(); tx.db == db && tx.owner == owner && !expires {
			held++
		}
	}
	e.dbMu.Unlock()
	if held < max {
		return nil
	}
	holders := "the pool's only connection is held by an open transaction"
	if max > 1 {
		holders = fmt.Sprintf("all %d pool connections are held by open transactions", max)
	}
	return fmt.Errorf("%s would wait forever: %s of this task (maxOpenConns %d); run it through the transaction, or commit or roll back first", call.Callee.String(), holders, max)
}
