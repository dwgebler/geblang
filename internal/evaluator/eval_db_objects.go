package evaluator

import (
	"context"
	"database/sql"
	"fmt"
	goruntime "runtime"
	"weak"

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
	rowsClass.Methods["next"] = []runtime.Function{{Name: "next", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.next expects no arguments")
		}
		if h, err := e.dbRowsHandle(this); err == nil {
			h.streaming = true
		}
		return e.dbRowsNext(this)
	}}}
	rowsClass.Methods["row"] = []runtime.Function{{Name: "row", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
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
		return e.dbRowsOut(this, h.current)
	}}}
	rowsClass.Methods["columns"] = []runtime.Function{{Name: "columns", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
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
	}}}
	rowsClass.Methods["close"] = []runtime.Function{{Name: "close", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.close expects no arguments")
		}
		return e.dbRowsClose(this)
	}}}
	rowsClass.Methods["all"] = []runtime.Function{{Name: "all", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.all expects no arguments")
		}
		rows, err := e.dbRowsAll(this)
		if err != nil {
			return nil, err
		}
		return e.dbRowsOutList(this, rows)
	}}}
	rowsClass.Methods["length"] = []runtime.Function{{Name: "length", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.length expects no arguments")
		}
		rows, err := e.dbRowsAll(this)
		if err != nil {
			return nil, err
		}
		list := rows.(*runtime.List)
		return runtime.SmallInt{Value: int64(len(list.Elements))}, nil
	}}}
	rowsClass.Methods["isempty"] = []runtime.Function{{Name: "isEmpty", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.isEmpty expects no arguments")
		}
		first, err := e.dbRowsFirst(this)
		if err != nil {
			return nil, err
		}
		_, empty := first.(runtime.Null)
		return runtime.Bool{Value: empty}, nil
	}}}
	rowsClass.Methods["get"] = []runtime.Function{{Name: "get", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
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
		return e.dbRowsOut(this, row)
	}}}
	rowsClass.Methods["first"] = []runtime.Function{{Name: "first", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.first expects no arguments")
		}
		row, err := e.dbRowsFirst(this)
		if err != nil {
			return nil, err
		}
		return e.dbRowsOut(this, row)
	}}}
	rowsClass.Methods["tolist"] = []runtime.Function{{Name: "toList", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Rows.toList expects no arguments")
		}
		rows, err := e.dbRowsAll(this)
		if err != nil {
			return nil, err
		}
		return e.dbRowsOutList(this, rows)
	}}}
	rowsClass.Methods["as"] = []runtime.Function{{Name: "as", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbRowsAs("Rows.as", this, args)
	}}}
	rowsClass.Methods["mapto"] = []runtime.Function{{Name: "mapTo", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		view, err := e.dbRowsAs("Rows.mapTo", this, args)
		if err != nil {
			return nil, err
		}
		rows, err := e.dbRowsAll(view)
		if err != nil {
			return nil, err
		}
		return e.dbRowsOutList(view, rows)
	}}}
	rowsClass.Methods["__iter"] = []runtime.Function{{Name: "__iter", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return this, nil
	}}}
	rowsClass.Methods["__done"] = []runtime.Function{{Name: "__done", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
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
	}}}
	rowsClass.Methods["__next"] = []runtime.Function{{Name: "__next", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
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
		return e.dbRowsOut(this, h.current)
	}}}

	transactionClass := &runtime.Class{
		Name:    "Transaction",
		Module:  "db",
		Fields:  []runtime.Field{{Name: "handle"}, {Name: "_connection"}},
		Methods: map[string][]runtime.Function{},
		Env:     env.MarkShared(),
	}
	transactionClass.Methods["exec"] = []runtime.Function{{Name: "exec", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbTxExecStandard(syntheticCall("db.Transaction.exec"), append([]runtime.Value{this.Field("handle")}, args...))
	}}}
	transactionClass.Methods["query"] = []runtime.Function{{Name: "query", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbTxQueryRows(syntheticCall("db.Transaction.query"), append([]runtime.Value{this.Field("handle")}, args...))
	}}}
	transactionClass.Methods["queryone"] = []runtime.Function{{Name: "queryOne", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		class, rest := splitQueryOneClass(args)
		rows, err := e.dbTxQueryRows(syntheticCall("db.Transaction.queryOne"), append([]runtime.Value{this.Field("handle")}, rest...))
		if err != nil {
			return nil, err
		}
		return e.dbQueryOneRows("Transaction.queryOne", rows, class)
	}}}
	transactionClass.Methods["commit"] = []runtime.Function{{Name: "commit", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Transaction.commit expects no arguments")
		}
		return e.dbCommit(syntheticCall("db.Transaction.commit"), []runtime.Value{this.Field("handle")})
	}}}
	transactionClass.Methods["rollback"] = []runtime.Function{{Name: "rollback", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Transaction.rollback expects no arguments")
		}
		return e.dbRollback(syntheticCall("db.Transaction.rollback"), []runtime.Value{this.Field("handle")})
	}}}

	statementClass := &runtime.Class{
		Name:    "Statement",
		Module:  "db",
		Fields:  []runtime.Field{{Name: "handle"}},
		Methods: map[string][]runtime.Function{},
		Env:     env.MarkShared(),
	}
	statementClass.Methods["exec"] = []runtime.Function{{Name: "exec", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbStmtExecStandard(syntheticCall("db.Statement.exec"), append([]runtime.Value{this.Field("handle")}, args...))
	}}}
	statementClass.Methods["query"] = []runtime.Function{{Name: "query", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbStmtQueryRows(syntheticCall("db.Statement.query"), append([]runtime.Value{this.Field("handle")}, args...))
	}}}
	statementClass.Methods["queryone"] = []runtime.Function{{Name: "queryOne", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		class, rest := splitQueryOneClass(args)
		rows, err := e.dbStmtQueryRows(syntheticCall("db.Statement.queryOne"), append([]runtime.Value{this.Field("handle")}, rest...))
		if err != nil {
			return nil, err
		}
		return e.dbQueryOneRows("Statement.queryOne", rows, class)
	}}}
	statementClass.Methods["close"] = []runtime.Function{{Name: "close", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Statement.close expects no arguments")
		}
		return e.dbStmtClose(syntheticCall("db.Statement.close"), []runtime.Value{this.Field("handle")})
	}}}

	connectionClass := &runtime.Class{
		Name:    "Connection",
		Module:  "db",
		Fields:  []runtime.Field{{Name: "handle"}},
		Methods: map[string][]runtime.Function{},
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
	connectionClass.Methods["driver"] = []runtime.Function{{Name: "driver", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Connection.driver expects no arguments")
		}
		return e.dbDriverNameOf(this.Field("handle"))
	}}}
	connectionClass.Methods["exec"] = []runtime.Function{{Name: "exec", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbExecStandard(syntheticCall("db.Connection.exec"), append([]runtime.Value{this.Field("handle")}, args...))
	}}}
	connectionClass.Methods["query"] = []runtime.Function{{Name: "query", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbQueryRows(syntheticCall("db.Connection.query"), append([]runtime.Value{this.Field("handle")}, args...))
	}}}
	connectionClass.Methods["queryone"] = []runtime.Function{{Name: "queryOne", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		class, rest := splitQueryOneClass(args)
		rows, err := e.dbQueryRows(syntheticCall("db.Connection.queryOne"), append([]runtime.Value{this.Field("handle")}, rest...))
		if err != nil {
			return nil, err
		}
		return e.dbQueryOneRows("Connection.queryOne", rows, class)
	}}}
	connectionClass.Methods["execwithtimeout"] = []runtime.Function{{Name: "execWithTimeout", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbTimedOperation(this.Field("handle"), args, false)
	}}}
	connectionClass.Methods["querywithtimeout"] = []runtime.Function{{Name: "queryWithTimeout", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbTimedOperation(this.Field("handle"), args, true)
	}}}

	connectionClass.Methods["begin"] = []runtime.Function{{Name: "begin", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) > 2 {
			return nil, fmt.Errorf("Connection.begin expects optional timeoutMs and transaction options")
		}
		handle, err := e.dbBegin(syntheticCall("db.Connection.begin"), append([]runtime.Value{this.Field("handle")}, args...))
		if err != nil {
			return nil, err
		}
		return runtime.NewInstance(transactionClass, map[string]runtime.Value{"handle": handle, "_connection": this}), nil
	}}}
	connectionClass.Methods["prepare"] = []runtime.Function{{Name: "prepare", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		handle, err := e.dbPrepare(syntheticCall("db.Connection.prepare"), append([]runtime.Value{this.Field("handle")}, args...))
		if err != nil {
			return nil, err
		}
		return runtime.NewInstance(statementClass, map[string]runtime.Value{"handle": handle}), nil
	}}}
	connectionClass.Methods["configure"] = []runtime.Function{{Name: "configure", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbConfigure(syntheticCall("db.Connection.configure"), append([]runtime.Value{this.Field("handle")}, args...))
	}}}
	connectionClass.Methods["stats"] = []runtime.Function{{Name: "stats", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Connection.stats expects no arguments")
		}
		return e.dbStats(syntheticCall("db.Connection.stats"), []runtime.Value{this.Field("handle")})
	}}}
	connectionClass.Methods["optimize"] = []runtime.Function{{Name: "optimize", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Connection.optimize expects no arguments")
		}
		return e.dbOptimize(syntheticCall("db.Connection.optimize"), []runtime.Value{this.Field("handle")})
	}}}
	connectionClass.Methods["migrate"] = []runtime.Function{{Name: "migrate", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return e.dbMigrate(syntheticCall("db.Connection.migrate"), append([]runtime.Value{this.Field("handle")}, args...))
	}}}
	connectionClass.Methods["close"] = []runtime.Function{{Name: "close", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Connection.close expects no arguments")
		}
		return e.dbClose(syntheticCall("db.Connection.close"), []runtime.Value{this.Field("handle")})
	}}}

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
	if rows.closed {
		return runtime.Null{}, nil
	}
	rows.closed = true
	if rows.cancel != nil {
		defer rows.cancel()
	}
	rows.exhausted = true
	rows.owner.forgetDBRows(rows.id)
	rows.capture.SetRows(rows.fetched)
	return runtime.Null{}, rows.rows.Close()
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
