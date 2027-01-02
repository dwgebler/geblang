package evaluator

import (
	"context"
	"database/sql"
	"fmt"
	goruntime "runtime"
	"weak"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// dbRowsKind tags a Rows value's handle. Its NativeObject payload owns the
// *dbRowsHandle (rows, cancel and any all/get/first cache), so the handle is
// freed with the last Rows value that refers to it instead of staying in a
// per-evaluator registry for the life of the process.
const dbRowsKind = "DBRows"

// dbRowsCleanup closes the rows of a handle that was dropped while still
// open. It holds what the cleanup needs without referring to the handle.
type dbRowsCleanup struct {
	owner  *Evaluator
	id     int64
	rows   *sql.Rows
	cancel context.CancelFunc
}

func releaseAbandonedDBRows(c dbRowsCleanup) {
	_ = c.rows.Close()
	if c.cancel != nil {
		c.cancel()
	}
	c.owner.forgetDBRows(c.id)
}

// forgetDBRows drops a handle's entry from the shutdown sweep's registry.
func (e *Evaluator) forgetDBRows(id int64) {
	e.dbMu.Lock()
	delete(e.dbRows, id)
	e.releaseHandle(id)
	e.dbMu.Unlock()
}

func (e *Evaluator) dbObjectClasses(env *runtime.Environment) []*runtime.Class {
	rowsClass := &runtime.Class{
		Name:    "Rows",
		Module:  "db",
		Fields:  []runtime.Field{{Name: "handle"}},
		Methods: map[string][]runtime.Function{},
		Env:     env.MarkShared(),
	}
	rowsClass.Methods["next"] = []runtime.Function{callerMethod("next", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.next expects no arguments")
		}
		if h, err := e.dbRowsHandle(this); err == nil {
			h.streaming = true
		}
		return e.dbRowsNext(this)
	})}
	rowsClass.Methods["row"] = []runtime.Function{callerMethod("row", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.row expects no arguments")
		}
		h, err := e.dbRowsHandle(this)
		if err != nil {
			return nil, err
		}
		if h.current == nil {
			return runtime.Null{}, nil
		}
		return e.dbRowsOut(e.callerFrom(caller), this, h.current)
	})}
	rowsClass.Methods["columns"] = []runtime.Function{callerMethod("columns", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.columns expects no arguments")
		}
		h, err := e.dbRowsHandle(this)
		if err != nil {
			return nil, err
		}
		columns := make([]runtime.Value, 0, len(h.columns))
		for _, column := range h.columns {
			columns = append(columns, runtime.String{Value: column})
		}
		return &runtime.List{Elements: columns}, nil
	})}
	rowsClass.Methods["close"] = []runtime.Function{callerMethod("close", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.close expects no arguments")
		}
		return e.dbRowsClose(this)
	})}
	rowsClass.Methods["all"] = []runtime.Function{callerMethod("all", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.all expects no arguments")
		}
		rows, err := e.dbRowsAll(this)
		if err != nil {
			return nil, err
		}
		return e.dbRowsOutList(e.callerFrom(caller), this, rows)
	})}
	rowsClass.Methods["length"] = []runtime.Function{callerMethod("length", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.length expects no arguments")
		}
		rows, err := e.dbRowsAll(this)
		if err != nil {
			return nil, err
		}
		list := rows.(*runtime.List)
		return runtime.SmallInt{Value: int64(len(list.Elements))}, nil
	})}
	rowsClass.Methods["isempty"] = []runtime.Function{callerMethod("isEmpty", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.isEmpty expects no arguments")
		}
		first, err := e.dbRowsFirst(this)
		if err != nil {
			return nil, err
		}
		_, empty := first.(runtime.Null)
		return runtime.Bool{Value: empty}, nil
	})}
	rowsClass.Methods["get"] = []runtime.Function{callerMethod("get", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Rows.get expects index")
		}
		index, err := rawInt64(args[0], "index")
		if err != nil {
			return nil, err
		}
		row, err := e.dbRowsGet(this, index)
		if err != nil {
			return nil, err
		}
		return e.dbRowsOut(e.callerFrom(caller), this, row)
	})}
	rowsClass.Methods["first"] = []runtime.Function{callerMethod("first", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.first expects no arguments")
		}
		row, err := e.dbRowsFirst(this)
		if err != nil {
			return nil, err
		}
		return e.dbRowsOut(e.callerFrom(caller), this, row)
	})}
	rowsClass.Methods["tolist"] = []runtime.Function{callerMethod("toList", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.toList expects no arguments")
		}
		rows, err := e.dbRowsAll(this)
		if err != nil {
			return nil, err
		}
		return e.dbRowsOutList(e.callerFrom(caller), this, rows)
	})}
	rowsClass.Methods["as"] = []runtime.Function{callerMethod("as", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbRowsAs(e.callerFrom(caller), "Rows.as", this, args)
	})}
	rowsClass.Methods["mapto"] = []runtime.Function{callerMethod("mapTo", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		view, err := e.dbRowsAs(e.callerFrom(caller), "Rows.mapTo", this, args)
		if err != nil {
			return nil, err
		}
		rows, err := e.dbRowsAll(view)
		if err != nil {
			return nil, err
		}
		return e.dbRowsOutList(e.callerFrom(caller), view, rows)
	})}
	rowsClass.Methods["__iter"] = []runtime.Function{callerMethod("__iter", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return this, nil
	})}
	rowsClass.Methods["__done"] = []runtime.Function{callerMethod("__done", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		h, err := e.dbRowsHandle(this)
		if err != nil {
			return nil, err
		}
		h.streaming = true
		ok, err := dbRowsPrefetch(h)
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: !ok}, nil
	})}
	rowsClass.Methods["__next"] = []runtime.Function{callerMethod("__next", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		h, err := e.dbRowsHandle(this)
		if err != nil {
			return nil, err
		}
		h.streaming = true
		ok, err := dbRowsAdvance(h)
		if err != nil {
			return nil, err
		}
		if !ok {
			return runtime.Null{}, nil
		}
		return e.dbRowsOut(e.callerFrom(caller), this, h.current)
	})}

	transactionClass := &runtime.Class{
		Name:         "Transaction",
		Module:       "db",
		OpensCursors: true,
		Fields:       []runtime.Field{{Name: "handle"}, {Name: "_connection"}},
		Methods:      map[string][]runtime.Function{},
		Env:          env.MarkShared(),
	}
	transactionClass.Methods["exec"] = []runtime.Function{callerMethod("exec", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbTxExecStandard(syntheticCallFrom(caller, "db.Transaction.exec"), append([]runtime.Value{this.Field("handle")}, args...))
	})}
	transactionClass.Methods["query"] = []runtime.Function{callerMethod("query", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbTxQueryRows(syntheticCallFrom(caller, "db.Transaction.query"), append([]runtime.Value{this.Field("handle")}, args...))
	})}
	transactionClass.Methods["queryone"] = []runtime.Function{callerMethod("queryOne", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		class, rest := splitQueryOneClass(args)
		rows, err := e.dbTxQueryRows(syntheticCallFrom(caller, "db.Transaction.queryOne"), append([]runtime.Value{this.Field("handle")}, rest...))
		if err != nil {
			return nil, err
		}
		return e.dbQueryOneRows(e.callerFrom(caller), "Transaction.queryOne", rows, class)
	})}
	transactionClass.Methods["commit"] = []runtime.Function{callerMethod("commit", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Transaction.commit expects no arguments")
		}
		return e.dbCommit(syntheticCallFrom(caller, "db.Transaction.commit"), []runtime.Value{this.Field("handle")})
	})}
	transactionClass.Methods["rollback"] = []runtime.Function{callerMethod("rollback", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Transaction.rollback expects no arguments")
		}
		return e.dbRollback(syntheticCallFrom(caller, "db.Transaction.rollback"), []runtime.Value{this.Field("handle")})
	})}

	statementClass := &runtime.Class{
		Name:         "Statement",
		Module:       "db",
		OpensCursors: true,
		Fields:       []runtime.Field{{Name: "handle"}},
		Methods:      map[string][]runtime.Function{},
		Env:          env.MarkShared(),
	}
	statementClass.Methods["exec"] = []runtime.Function{callerMethod("exec", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbStmtExecStandard(syntheticCallFrom(caller, "db.Statement.exec"), append([]runtime.Value{this.Field("handle")}, args...))
	})}
	statementClass.Methods["query"] = []runtime.Function{callerMethod("query", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbStmtQueryRows(syntheticCallFrom(caller, "db.Statement.query"), append([]runtime.Value{this.Field("handle")}, args...))
	})}
	statementClass.Methods["queryone"] = []runtime.Function{callerMethod("queryOne", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		class, rest := splitQueryOneClass(args)
		rows, err := e.dbStmtQueryRows(syntheticCallFrom(caller, "db.Statement.queryOne"), append([]runtime.Value{this.Field("handle")}, rest...))
		if err != nil {
			return nil, err
		}
		return e.dbQueryOneRows(e.callerFrom(caller), "Statement.queryOne", rows, class)
	})}
	statementClass.Methods["close"] = []runtime.Function{callerMethod("close", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Statement.close expects no arguments")
		}
		return e.dbStmtClose(syntheticCallFrom(caller, "db.Statement.close"), []runtime.Value{this.Field("handle")})
	})}

	connectionClass := &runtime.Class{
		Name:         "Connection",
		Module:       "db",
		OpensCursors: true,
		Fields:       []runtime.Field{{Name: "handle"}},
		Methods:      map[string][]runtime.Function{},
		Constructors: []runtime.Function{{Name: "Connection", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			handle, err := e.dbOpen(syntheticCall("db.Connection"), args)
			if err != nil {
				return nil, err
			}
			this.SetField("handle", handle)
			return runtime.Null{}, nil
		}}},
		Env: env.MarkShared(),
	}
	connectionClass.Methods["driver"] = []runtime.Function{callerMethod("driver", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Connection.driver expects no arguments")
		}
		return e.dbDriverNameOf(this.Field("handle"))
	})}
	connectionClass.Methods["exec"] = []runtime.Function{callerMethod("exec", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbExecStandard(syntheticCallFrom(caller, "db.Connection.exec"), append([]runtime.Value{this.Field("handle")}, args...))
	})}
	connectionClass.Methods["query"] = []runtime.Function{callerMethod("query", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbQueryRows(syntheticCallFrom(caller, "db.Connection.query"), append([]runtime.Value{this.Field("handle")}, args...))
	})}
	connectionClass.Methods["queryone"] = []runtime.Function{callerMethod("queryOne", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		class, rest := splitQueryOneClass(args)
		rows, err := e.dbQueryRows(syntheticCallFrom(caller, "db.Connection.queryOne"), append([]runtime.Value{this.Field("handle")}, rest...))
		if err != nil {
			return nil, err
		}
		return e.dbQueryOneRows(e.callerFrom(caller), "Connection.queryOne", rows, class)
	})}
	connectionClass.Methods["execwithtimeout"] = []runtime.Function{callerMethod("execWithTimeout", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbTimedOperation(this.Field("handle"), args, false)
	})}
	connectionClass.Methods["querywithtimeout"] = []runtime.Function{callerMethod("queryWithTimeout", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbTimedOperation(this.Field("handle"), args, true)
	})}

	connectionClass.Methods["begin"] = []runtime.Function{callerMethod("begin", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) > 2 {
			return nil, fmt.Errorf("Connection.begin expects optional timeoutMs and transaction options")
		}
		handle, err := e.dbBegin(syntheticCallFrom(caller, "db.Connection.begin"), append([]runtime.Value{this.Field("handle")}, args...))
		if err != nil {
			return nil, err
		}
		return runtime.NewInstance(transactionClass, map[string]runtime.Value{"handle": handle, "_connection": this}), nil
	})}
	connectionClass.Methods["prepare"] = []runtime.Function{callerMethod("prepare", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		handle, err := e.dbPrepare(syntheticCallFrom(caller, "db.Connection.prepare"), append([]runtime.Value{this.Field("handle")}, args...))
		if err != nil {
			return nil, err
		}
		return runtime.NewInstance(statementClass, map[string]runtime.Value{"handle": handle}), nil
	})}
	connectionClass.Methods["configure"] = []runtime.Function{callerMethod("configure", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbConfigure(syntheticCallFrom(caller, "db.Connection.configure"), append([]runtime.Value{this.Field("handle")}, args...))
	})}
	connectionClass.Methods["stats"] = []runtime.Function{callerMethod("stats", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Connection.stats expects no arguments")
		}
		return e.dbStats(syntheticCallFrom(caller, "db.Connection.stats"), []runtime.Value{this.Field("handle")})
	})}
	connectionClass.Methods["optimize"] = []runtime.Function{callerMethod("optimize", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Connection.optimize expects no arguments")
		}
		return e.dbOptimize(syntheticCallFrom(caller, "db.Connection.optimize"), []runtime.Value{this.Field("handle")})
	})}
	connectionClass.Methods["migrate"] = []runtime.Function{callerMethod("migrate", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbMigrate(syntheticCallFrom(caller, "db.Connection.migrate"), append([]runtime.Value{this.Field("handle")}, args...))
	})}
	connectionClass.Methods["close"] = []runtime.Function{callerMethod("close", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Connection.close expects no arguments")
		}
		return e.dbClose(syntheticCallFrom(caller, "db.Connection.close"), []runtime.Value{this.Field("handle")})
	})}

	return []*runtime.Class{connectionClass, transactionClass, statementClass, rowsClass}
}

func (e *Evaluator) registerDBRows(rows *sql.Rows, ev *native.CaptureEvent) (runtime.Value, error) {
	return e.registerDBRowsContext(e.scope, rows, nil, ev)
}

func (e *Evaluator) registerDBRowsContext(owner *Evaluator, rows *sql.Rows, cancel context.CancelFunc, ev *native.CaptureEvent) (runtime.Value, error) {
	columns, err := rows.Columns()
	if err != nil {
		ev.SetError(err)
		_ = rows.Close()
		if cancel != nil {
			cancel()
		}
		return nil, err
	}
	class := e.dbRowsClass
	if class == nil && e.parent != nil {
		class = e.parent.dbRowsClass
	}
	if class == nil {
		_ = rows.Close()
		if cancel != nil {
			cancel()
		}
		return nil, fmt.Errorf("Rows class is not initialized")
	}
	h := &dbRowsHandle{owner: e, rows: rows, cancel: cancel, columns: columns, kinds: sqlColumnKinds(rows), capture: ev}
	e.dbMu.Lock()
	h.id = e.newHandleIDFor(owner)
	ensureMap(&e.dbRows)[h.id] = weak.Make(h)
	e.dbMu.Unlock()
	goruntime.AddCleanup(h, releaseAbandonedDBRows, dbRowsCleanup{owner: e, id: h.id, rows: rows, cancel: cancel})
	return runtime.NewInstance(class, map[string]runtime.Value{"handle": runtime.NativeObject{Kind: dbRowsKind, ID: h.id, Payload: h}}), nil
}

func (e *Evaluator) dbRowsHandle(instance *runtime.Instance) (*dbRowsHandle, error) {
	obj, ok := instance.Field("handle").(runtime.NativeObject)
	if !ok || obj.Kind != dbRowsKind {
		return nil, fmt.Errorf("Rows has invalid backing handle")
	}
	if view, ok := obj.Payload.(*dbMappedRows); ok && view.handle != nil {
		return view.handle, nil
	}
	rows, ok := obj.Payload.(*dbRowsHandle)
	if !ok || rows == nil {
		return nil, fmt.Errorf("Rows has invalid backing handle")
	}
	return rows, nil
}

func (e *Evaluator) dbRowsClose(instance *runtime.Instance) (runtime.Value, error) {
	rows, err := e.dbRowsHandle(instance)
	if err != nil {
		return nil, err
	}
	return runtime.Null{}, rows.close()
}

func (rows *dbRowsHandle) close() error {
	if rows.closed {
		return nil
	}
	rows.closed = true
	if rows.cancel != nil {
		defer rows.cancel()
	}
	rows.exhausted = true
	rows.owner.forgetDBRows(rows.id)
	rows.capture.SetRows(rows.fetched)
	return rows.rows.Close()
}

// ReleaseCursor closes the rows at the end of the loop that opened them; the loop no longer wants them, so a driver error is dropped.
func (rows *dbRowsHandle) ReleaseCursor() { _ = rows.close() }

func (view *dbMappedRows) ReleaseCursor() { view.handle.ReleaseCursor() }

// noteCursorCall records the call that opened a cursor.
func (e *Evaluator) noteCursorCall(value runtime.Value, call *ast.CallExpression) {
	if instance, ok := value.(*runtime.Instance); ok && runtime.LoopCursorOf(instance) != nil {
		if rows, err := e.dbRowsHandle(instance); err == nil {
			rows.openedBy = call
		}
	}
}

// loopCursor returns the cursor of a loop whose source is the call that opened it; nil when something else may hold it.
func (e *Evaluator) loopCursor(iterable ast.Expression, iter *runtime.Instance) runtime.LoopCursor {
	call := ast.CursorCall(iterable)
	if call == nil {
		return nil
	}
	rows, err := e.dbRowsHandle(iter)
	if err != nil || rows.openedBy != call {
		return nil
	}
	return rows
}

func (e *Evaluator) dbRowsNext(instance *runtime.Instance) (runtime.Value, error) {
	rows, err := e.dbRowsHandle(instance)
	if err != nil {
		return nil, err
	}
	ok, err := dbRowsAdvance(rows)
	if err != nil {
		return nil, err
	}
	return runtime.Bool{Value: ok}, nil
}

// dbRowsAdvance moves the cursor one row (honouring a prefetched row from
// the iterator protocol) and stores it as current.
func dbRowsAdvance(rows *dbRowsHandle) (bool, error) {
	if rows.prefetched != nil {
		rows.current = rows.prefetched
		rows.prefetched = nil
		if rows.caching {
			rows.cache = append(rows.cache, rows.current)
		}
		return true, nil
	}
	if rows.closed || rows.exhausted {
		rows.current = nil
		return false, nil
	}
	if !rows.rows.Next() {
		if rows.cancel != nil {
			defer rows.cancel()
		}
		rows.current = nil
		rows.exhausted = true
		rows.closed = true
		rows.owner.forgetDBRows(rows.id)
		rows.capture.SetRows(rows.fetched)
		if err := rows.rows.Err(); err != nil {
			rows.capture.SetError(err)
			_ = rows.rows.Close()
			return false, err
		}
		if err := rows.rows.Close(); err != nil {
			rows.capture.SetError(err)
			return false, err
		}
		return false, nil
	}
	row, err := scanSQLRow(rows.rows, rows.columns, rows.kinds)
	if err != nil {
		rows.current = nil
		rows.exhausted = true
		rows.closed = true
		rows.owner.forgetDBRows(rows.id)
		rows.capture.SetRows(rows.fetched)
		rows.capture.SetError(err)
		_ = rows.rows.Close()
		if rows.cancel != nil {
			rows.cancel()
		}
		return false, err
	}
	rows.fetched++
	rows.current = row
	if rows.caching {
		rows.cache = append(rows.cache, row)
	}
	return true, nil
}

// dbRowsPrefetch peeks one row ahead for the for-in protocol's __done.
func dbRowsPrefetch(rows *dbRowsHandle) (bool, error) {
	if rows.prefetched != nil {
		return true, nil
	}
	saved := rows.current
	ok, err := dbRowsAdvance(rows)
	if err != nil {
		return false, err
	}
	if ok {
		// Advance cached it already when caching; stash without re-caching.
		rows.prefetched = rows.current
		if rows.caching && len(rows.cache) > 0 {
			rows.cache = rows.cache[:len(rows.cache)-1]
		}
	}
	rows.current = saved
	return ok, nil
}

func (e *Evaluator) dbRowsAll(instance *runtime.Instance) (runtime.Value, error) {
	rows, err := e.dbRowsHandle(instance)
	if err != nil {
		return nil, err
	}
	rows.caching = true
	for !rows.closed && !rows.exhausted {
		next, err := e.dbRowsNext(instance)
		if err != nil {
			return nil, err
		}
		ok, _ := next.(runtime.Bool)
		if !ok.Value {
			break
		}
	}
	out := append([]runtime.Value(nil), rows.cache...)
	return &runtime.List{Elements: out}, nil
}

func (e *Evaluator) dbRowsFirst(instance *runtime.Instance) (runtime.Value, error) {
	return e.dbRowsGet(instance, 0)
}

func (e *Evaluator) dbRowsGet(instance *runtime.Instance, index int64) (runtime.Value, error) {
	if index < 0 {
		return runtime.Null{}, nil
	}
	rows, err := e.dbRowsHandle(instance)
	if err != nil {
		return nil, err
	}
	rows.caching = true
	reached := int64(len(rows.cache)) > index
	for (!rows.streaming || int64(len(rows.cache)) <= index) && !rows.closed && !rows.exhausted {
		next, err := e.dbRowsNext(instance)
		if err != nil {
			return nil, err
		}
		ok, _ := next.(runtime.Bool)
		if !ok.Value {
			break
		}
	}
	if index >= int64(len(rows.cache)) {
		return runtime.Null{}, nil
	}
	if !reached {
		rows.current = rows.cache[int(index)]
	}
	return rows.cache[int(index)], nil
}
