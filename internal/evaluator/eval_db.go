package evaluator

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"geblang/pkg/dburl"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

func (e *Evaluator) dbConnectionObject(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if err := e.ensureBuiltinTypes(); err != nil {
		return nil, err
	}
	return e.instantiateClass(e.dbConnectionClass, args)
}

func (e *Evaluator) dbOpen(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	driverName, dsn, args, err := dbConnectionSpec(call, args)
	if err != nil {
		return nil, err
	}
	if driverName == "sqlite" {
		dsn, err = e.sqliteDSNWithOptions(call, dsn, args)
		if err != nil {
			return nil, err
		}
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, dburl.ScrubError(err, dsn)
	}
	if err := dbPing(db, driverName); err != nil {
		_ = db.Close()
		return nil, dburl.ScrubError(err, dsn)
	}
	pinned := driverName == "sqlite" && dburl.SQLiteIsPerConnection(dsn)
	if err := dbApplyPoolOptions(call, db, args, pinned); err != nil {
		_ = db.Close()
		return nil, err
	}
	e.dbMu.Lock()
	defer e.dbMu.Unlock()
	hid := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.dbs)[hid] = newDBPool(db, driverName)
	ensureMap(&e.dbDrivers)[hid] = driverName
	if pinned {
		ensureMap(&e.dbPinned)[hid] = true
	}
	return native.DBConnectionHandle.Value(hid), nil
}

// dbPinSingleConnection keeps a per-connection sqlite database alive: closing its only connection would discard the data.
func dbPinSingleConnection(db *sql.DB) {
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)
}

// dbPing retries a busy first sqlite open: the WAL switch needs a lock that busy_timeout does not wait for.
func dbPing(db *sql.DB, driverName string) error {
	deadline := time.Now().Add(5 * time.Second)
	for wait := 5 * time.Millisecond; ; wait = min(wait*2, 200*time.Millisecond) {
		err := db.Ping()
		var coded interface{ Code() int }
		if err == nil || driverName != "sqlite" || !errors.As(err, &coded) || coded.Code()&0xff != 5 || time.Now().After(deadline) {
			return err
		}
		time.Sleep(wait)
	}
}

func (e *Evaluator) dbExec(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("%s expects at least two arguments", call.Callee.String())
	}
	db, err := e.dbHandle(args[0])
	if err != nil {
		return nil, err
	}
	driver, err := e.dbDriverFromValue(args[0])
	if err != nil {
		return nil, err
	}
	query, sqlArgs, err := dbStandardQueryAndArgs(call, driver, args[1:])
	if err != nil {
		return nil, err
	}
	if err := e.dbPoolCheck(call, db.DB); err != nil {
		return nil, err
	}
	ev := dbCaptureStart("exec", args[1], args[2:])
	result, err := db.Exec(query, sqlArgs...)
	dbCaptureExec(ev, result, err)
	if err != nil {
		return nil, err
	}
	rows, _ := result.RowsAffected()
	lastID, _ := result.LastInsertId()
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "rowsAffected", runtime.NewInt64(rows))
	putDict(entries, "lastInsertId", runtime.NewInt64(lastID))
	return runtime.DictFromEntries(entries, nil), nil
}

func (e *Evaluator) dbExecStandard(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("%s expects database handle and query", call.Callee.String())
	}
	db, err := e.dbHandle(args[0])
	if err != nil {
		return nil, err
	}
	driver, err := e.dbDriverFromValue(args[0])
	if err != nil {
		return nil, err
	}
	query, sqlArgs, err := dbStandardQueryAndArgs(call, driver, args[1:])
	if err != nil {
		return nil, err
	}
	if err := e.dbPoolCheck(call, db.DB); err != nil {
		return nil, err
	}
	ev := dbCaptureStart("exec", args[1], args[2:])
	result, err := db.Exec(query, sqlArgs...)
	dbCaptureExec(ev, result, err)
	if err != nil {
		return nil, err
	}
	rows, _ := result.RowsAffected()
	lastID, _ := result.LastInsertId()
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "rowsAffected", runtime.NewInt64(rows))
	putDict(entries, "lastInsertId", runtime.NewInt64(lastID))
	return runtime.DictFromEntries(entries, nil), nil
}

func (e *Evaluator) dbQuery(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("%s expects at least two arguments", call.Callee.String())
	}
	db, err := e.dbHandle(args[0])
	if err != nil {
		return nil, err
	}
	driver, err := e.dbDriverFromValue(args[0])
	if err != nil {
		return nil, err
	}
	query, sqlArgs, err := dbStandardQueryAndArgs(call, driver, args[1:])
	if err != nil {
		return nil, err
	}
	if err := e.dbPoolCheck(call, db.DB); err != nil {
		return nil, err
	}
	ev := dbCaptureStart("query", args[1], args[2:])
	rows, err := db.Query(query, sqlArgs...)
	if err != nil {
		ev.Finish(err)
		return nil, err
	}
	return dbCaptureRowsToRuntime(ev, rows)
}

func (e *Evaluator) dbQueryRows(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("%s expects at least two arguments", call.Callee.String())
	}
	db, err := e.dbHandle(args[0])
	if err != nil {
		return nil, err
	}
	driver, err := e.dbDriverFromValue(args[0])
	if err != nil {
		return nil, err
	}
	query, sqlArgs, err := dbStandardQueryAndArgs(call, driver, args[1:])
	if err != nil {
		return nil, err
	}
	if err := e.dbPoolCheck(call, db.DB); err != nil {
		return nil, err
	}
	ev := dbCaptureStart("query", args[1], args[2:])
	rows, err := db.Query(query, sqlArgs...)
	ev.Finish(err)
	if err != nil {
		return nil, err
	}
	return e.registerDBRows(rows, ev)
}

func (e *Evaluator) dbBegin(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 3 {
		return nil, fmt.Errorf("%s expects database handle, optional timeoutMs and transaction options", call.Callee.String())
	}
	driver, err := e.dbDriverFromValue(args[0])
	if err != nil {
		return nil, err
	}
	db, err := e.dbHandle(args[0])
	if err != nil {
		return nil, err
	}
	var options *sql.TxOptions
	if len(args) == 3 {
		config, ok := args[2].(runtime.Dict)
		if !ok {
			return nil, native.OptionValueError("%s transaction options must be a dictionary", call.Callee.String())
		}
		level := sql.LevelDefault
		if value, exists := dictField(config, "isolation"); exists {
			name, ok := value.(runtime.String)
			if !ok {
				return nil, fmt.Errorf("%s isolation must be a string", call.Callee.String())
			}
			switch name.Value {
			case "default":
			case "readCommitted":
				level = sql.LevelReadCommitted
			case "repeatableRead":
				level = sql.LevelRepeatableRead
			case "serializable":
				level = sql.LevelSerializable
			default:
				return nil, fmt.Errorf("%s unknown isolation level %q", call.Callee.String(), name.Value)
			}
		}
		options = &sql.TxOptions{Isolation: level}
	}
	ctx := context.Background()
	var cancel context.CancelFunc
	if len(args) >= 2 {
		if _, noTimeout := args[1].(runtime.Null); !noTimeout {
			ctx, cancel, err = dbTimeoutContext(args[1])
			if err != nil {
				return nil, err
			}
		}
	}
	if cancel == nil {
		if err := e.dbPoolCheck(call, db.DB); err != nil {
			return nil, err
		}
	}
	tx, err := db.BeginTx(ctx, options)
	if err != nil {
		if cancel != nil {
			cancel()
		}
		return nil, err
	}
	owner := e.dbTxOwnerOf(call)
	e.dbMu.Lock()
	defer e.dbMu.Unlock()
	hid := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.txs)[hid] = &dbTxHandle{tx: tx, driver: driver, cancel: cancel, ctx: ctx, db: db.DB, owner: owner}
	return native.DBTransactionHandle.Value(hid), nil
}

func (e *Evaluator) dbTxExec(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("%s expects at least two arguments", call.Callee.String())
	}
	tx, err := e.txHandle(args[0])
	if err != nil {
		return nil, err
	}
	query, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s query must be string", call.Callee.String())
	}
	sqlArgs, err := dbArgs(tx.driver, args[2:])
	if err != nil {
		return nil, err
	}
	ev := dbCaptureStart("exec", query, args[2:])
	result, err := tx.tx.ExecContext(tx.ctx, query.Value, sqlArgs...)
	dbCaptureExec(ev, result, err)
	if err != nil {
		return nil, err
	}
	rows, _ := result.RowsAffected()
	lastID, _ := result.LastInsertId()
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "rowsAffected", runtime.NewInt64(rows))
	putDict(entries, "lastInsertId", runtime.NewInt64(lastID))
	return runtime.DictFromEntries(entries, nil), nil
}

func (e *Evaluator) dbTxExecStandard(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("%s expects transaction handle and query", call.Callee.String())
	}
	tx, err := e.txHandle(args[0])
	if err != nil {
		return nil, err
	}
	query, sqlArgs, err := dbStandardQueryAndArgs(call, tx.driver, args[1:])
	if err != nil {
		return nil, err
	}
	ev := dbCaptureStart("exec", args[1], args[2:])
	result, err := tx.tx.ExecContext(tx.ctx, query, sqlArgs...)
	dbCaptureExec(ev, result, err)
	if err != nil {
		return nil, err
	}
	rows, _ := result.RowsAffected()
	lastID, _ := result.LastInsertId()
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "rowsAffected", runtime.NewInt64(rows))
	putDict(entries, "lastInsertId", runtime.NewInt64(lastID))
	return runtime.DictFromEntries(entries, nil), nil
}

func (e *Evaluator) dbTxQuery(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("%s expects at least two arguments", call.Callee.String())
	}
	tx, err := e.txHandle(args[0])
	if err != nil {
		return nil, err
	}
	query, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s query must be string", call.Callee.String())
	}
	sqlArgs, err := dbArgs(tx.driver, args[2:])
	if err != nil {
		return nil, err
	}
	ev := dbCaptureStart("query", query, args[2:])
	rows, err := tx.tx.QueryContext(tx.ctx, query.Value, sqlArgs...)
	if err != nil {
		ev.Finish(err)
		return nil, err
	}
	return dbCaptureRowsToRuntime(ev, rows)
}

func (e *Evaluator) dbTxQueryRows(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("%s expects at least two arguments", call.Callee.String())
	}
	tx, err := e.txHandle(args[0])
	if err != nil {
		return nil, err
	}
	query, sqlArgs, err := dbStandardQueryAndArgs(call, tx.driver, args[1:])
	if err != nil {
		return nil, err
	}
	ev := dbCaptureStart("query", args[1], args[2:])
	rows, err := tx.tx.QueryContext(tx.ctx, query, sqlArgs...)
	ev.Finish(err)
	if err != nil {
		return nil, err
	}
	return e.registerDBRows(rows, ev)
}

func (e *Evaluator) dbCommit(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	tx, err := e.takeTxHandle(args[0])
	if err != nil {
		return nil, err
	}
	if tx.cancel != nil {
		defer tx.cancel()
	}
	return runtime.Null{}, tx.tx.Commit()
}

func (e *Evaluator) dbRollback(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	tx, err := e.takeTxHandle(args[0])
	if err != nil {
		return nil, err
	}
	if tx.cancel != nil {
		defer tx.cancel()
	}
	return runtime.Null{}, tx.tx.Rollback()
}

func (e *Evaluator) dbPrepare(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects exactly two arguments", call.Callee.String())
	}
	db, err := e.dbHandle(args[0])
	if err != nil {
		return nil, err
	}
	driver, err := e.dbDriverFromValue(args[0])
	if err != nil {
		return nil, err
	}
	query, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s query must be string", call.Callee.String())
	}
	preparedQuery, paramNames, err := dbNormalizeQuery(query.Value, driver)
	if err != nil {
		return nil, err
	}
	if err := e.dbPoolCheck(call, db.DB); err != nil {
		return nil, err
	}
	stmt, err := db.Prepare(preparedQuery)
	if err != nil {
		return nil, err
	}
	e.dbMu.Lock()
	defer e.dbMu.Unlock()
	hid := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.stmts)[hid] = &dbStmtHandle{db: db.DB, stmt: stmt, driver: driver, paramNames: paramNames, sql: query.Value}
	return native.DBStatementHandle.Value(hid), nil
}

func (e *Evaluator) dbStmtExec(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 {
		return nil, fmt.Errorf("%s expects at least one argument", call.Callee.String())
	}
	stmt, err := e.stmtHandle(args[0])
	if err != nil {
		return nil, err
	}
	sqlArgs, err := dbArgs(stmt.driver, args[1:])
	if err != nil {
		return nil, err
	}
	if err := e.dbPoolCheck(call, stmt.db); err != nil {
		return nil, err
	}
	ev := dbCaptureStart("exec", runtime.String{Value: stmt.sql}, args[1:])
	result, err := stmt.stmt.Exec(sqlArgs...)
	dbCaptureExec(ev, result, err)
	if err != nil {
		return nil, err
	}
	rows, _ := result.RowsAffected()
	lastID, _ := result.LastInsertId()
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "rowsAffected", runtime.NewInt64(rows))
	putDict(entries, "lastInsertId", runtime.NewInt64(lastID))
	return runtime.DictFromEntries(entries, nil), nil
}

func (e *Evaluator) dbStmtExecStandard(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 {
		return nil, fmt.Errorf("%s expects statement handle", call.Callee.String())
	}
	stmt, err := e.stmtHandle(args[0])
	if err != nil {
		return nil, err
	}
	sqlArgs, err := dbPreparedArgs(stmt.driver, args[1:], stmt.paramNames)
	if err != nil {
		return nil, err
	}
	if err := e.dbPoolCheck(call, stmt.db); err != nil {
		return nil, err
	}
	ev := dbCaptureStart("exec", runtime.String{Value: stmt.sql}, args[1:])
	result, err := stmt.stmt.Exec(sqlArgs...)
	dbCaptureExec(ev, result, err)
	if err != nil {
		return nil, err
	}
	rows, _ := result.RowsAffected()
	lastID, _ := result.LastInsertId()
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "rowsAffected", runtime.NewInt64(rows))
	putDict(entries, "lastInsertId", runtime.NewInt64(lastID))
	return runtime.DictFromEntries(entries, nil), nil
}

func (e *Evaluator) dbStmtQuery(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 {
		return nil, fmt.Errorf("%s expects at least one argument", call.Callee.String())
	}
	stmt, err := e.stmtHandle(args[0])
	if err != nil {
		return nil, err
	}
	sqlArgs, err := dbArgs(stmt.driver, args[1:])
	if err != nil {
		return nil, err
	}
	if err := e.dbPoolCheck(call, stmt.db); err != nil {
		return nil, err
	}
	ev := dbCaptureStart("query", runtime.String{Value: stmt.sql}, args[1:])
	rows, err := stmt.stmt.Query(sqlArgs...)
	if err != nil {
		ev.Finish(err)
		return nil, err
	}
	return dbCaptureRowsToRuntime(ev, rows)
}

func (e *Evaluator) dbStmtQueryRows(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 {
		return nil, fmt.Errorf("%s expects at least one argument", call.Callee.String())
	}
	stmt, err := e.stmtHandle(args[0])
	if err != nil {
		return nil, err
	}
	sqlArgs, err := dbPreparedArgs(stmt.driver, args[1:], stmt.paramNames)
	if err != nil {
		return nil, err
	}
	if err := e.dbPoolCheck(call, stmt.db); err != nil {
		return nil, err
	}
	ev := dbCaptureStart("query", runtime.String{Value: stmt.sql}, args[1:])
	rows, err := stmt.stmt.Query(sqlArgs...)
	ev.Finish(err)
	if err != nil {
		return nil, err
	}
	return e.registerDBRows(rows, ev)
}

func (e *Evaluator) dbStmtClose(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	stmt, err := e.takeStmtHandle(args[0])
	if err != nil {
		return nil, err
	}
	return runtime.Null{}, stmt.stmt.Close()
}

// dbApplyPoolOptions applies pool tuning from the connect-time options
// dict (previously only db.configure applied them, so the dict form
// silently ignored maxOpenConns and churned connections at Go's
// 2-idle default). Bare connections default to 8 idle conns; setting
// maxOpenConns without maxIdleConns aligns idle to open.
func dbApplyPoolOptions(call *ast.CallExpression, db *sql.DB, args []runtime.Value, pinned bool) error {
	var options runtime.Dict
	hasOptions := false
	if len(args) == 1 {
		if d, ok := args[0].(runtime.Dict); ok {
			options = d
			hasOptions = true
		}
	}
	maxOpen, hasMaxOpen := 0, false
	maxIdle, hasMaxIdle := 0, false
	if hasOptions {
		if value, ok := dictField(options, "maxOpenConns"); ok {
			n, err := intOption(call, value, "maxOpenConns")
			if err != nil {
				return err
			}
			maxOpen, hasMaxOpen = n, true
		}
		if value, ok := dictField(options, "maxIdleConns"); ok {
			n, err := intOption(call, value, "maxIdleConns")
			if err != nil {
				return err
			}
			maxIdle, hasMaxIdle = n, true
		}
		if value, ok := dictField(options, "connMaxLifetimeMs"); ok {
			n, err := intOption(call, value, "connMaxLifetimeMs")
			if err != nil {
				return err
			}
			if !pinned {
				db.SetConnMaxLifetime(time.Duration(n) * time.Millisecond)
			}
		}
		if value, ok := dictField(options, "connMaxIdleTimeMs"); ok {
			n, err := intOption(call, value, "connMaxIdleTimeMs")
			if err != nil {
				return err
			}
			if !pinned {
				db.SetConnMaxIdleTime(time.Duration(n) * time.Millisecond)
			}
		}
	}
	switch {
	case pinned:
		dbPinSingleConnection(db)
	case hasMaxOpen && hasMaxIdle:
		db.SetMaxOpenConns(maxOpen)
		db.SetMaxIdleConns(maxIdle)
	case hasMaxOpen:
		db.SetMaxOpenConns(maxOpen)
		db.SetMaxIdleConns(maxOpen)
	case hasMaxIdle:
		db.SetMaxIdleConns(maxIdle)
	default:
		db.SetMaxIdleConns(8)
	}
	return nil
}

func (e *Evaluator) dbConfigure(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects database handle and options", call.Callee.String())
	}
	db, err := e.dbHandle(args[0])
	if err != nil {
		return nil, err
	}
	handle, err := dbHandleID(args[0], native.DBConnectionHandle)
	if err != nil {
		return nil, err
	}
	pinned := e.dbIsPinned(handle)
	options, ok := args[1].(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("%s options must be dict", call.Callee.String())
	}
	if value, ok := dictField(options, "maxOpenConns"); ok {
		n, err := intOption(call, value, "maxOpenConns")
		if err != nil {
			return nil, err
		}
		if !pinned {
			db.SetMaxOpenConns(n)
		}
	}
	if value, ok := dictField(options, "maxIdleConns"); ok {
		n, err := intOption(call, value, "maxIdleConns")
		if err != nil {
			return nil, err
		}
		if !pinned {
			db.SetMaxIdleConns(n)
		}
	}
	if value, ok := dictField(options, "connMaxLifetimeMs"); ok {
		n, err := intOption(call, value, "connMaxLifetimeMs")
		if err != nil {
			return nil, err
		}
		if !pinned {
			db.SetConnMaxLifetime(time.Duration(n) * time.Millisecond)
		}
	}
	if value, ok := dictField(options, "connMaxIdleTimeMs"); ok {
		n, err := intOption(call, value, "connMaxIdleTimeMs")
		if err != nil {
			return nil, err
		}
		if !pinned {
			db.SetConnMaxIdleTime(time.Duration(n) * time.Millisecond)
		}
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) dbIsPinned(handle int64) bool {
	e.dbMu.Lock()
	defer e.dbMu.Unlock()
	return e.dbPinned[handle]
}

func (e *Evaluator) dbOptimize(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	handle, err := dbHandleID(args[0], native.DBConnectionHandle)
	if err != nil {
		return nil, err
	}
	driver, err := e.dbDriver(handle)
	if err != nil {
		return nil, err
	}
	if driver != "sqlite" {
		return nil, fmt.Errorf("optimize is only supported for sqlite connections")
	}
	db, err := e.dbHandle(args[0])
	if err != nil {
		return nil, err
	}
	if err := e.dbPoolCheck(call, db.DB); err != nil {
		return nil, err
	}
	if _, err := db.Exec("PRAGMA optimize"); err != nil {
		return nil, err
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) dbStats(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	db, err := e.dbHandle(args[0])
	if err != nil {
		return nil, err
	}
	stats := db.Stats()
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "maxOpenConnections", runtime.NewInt64(int64(stats.MaxOpenConnections)))
	putDict(entries, "openConnections", runtime.NewInt64(int64(stats.OpenConnections)))
	putDict(entries, "inUse", runtime.NewInt64(int64(stats.InUse)))
	putDict(entries, "idle", runtime.NewInt64(int64(stats.Idle)))
	putDict(entries, "waitCount", runtime.NewInt64(stats.WaitCount))
	putDict(entries, "waitDurationMs", runtime.NewInt64(stats.WaitDuration.Milliseconds()))
	putDict(entries, "maxIdleClosed", runtime.NewInt64(stats.MaxIdleClosed))
	putDict(entries, "maxIdleTimeClosed", runtime.NewInt64(stats.MaxIdleTimeClosed))
	putDict(entries, "maxLifetimeClosed", runtime.NewInt64(stats.MaxLifetimeClosed))
	return runtime.DictFromEntries(entries, nil), nil
}

func (e *Evaluator) dbMigrate(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects database handle and migrations", call.Callee.String())
	}
	handle, err := dbHandleID(args[0], native.DBConnectionHandle)
	if err != nil {
		return nil, err
	}
	db, err := e.dbHandle(args[0])
	if err != nil {
		return nil, err
	}
	driver, err := e.dbDriver(handle)
	if err != nil {
		return nil, err
	}
	idPlaceholder := dbPlaceholder(driver, 1)
	appliedAtPlaceholder := dbPlaceholder(driver, 2)
	migrations, ok := args[1].(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s migrations must be list<dict>", call.Callee.String())
	}
	if err := e.dbPoolCheck(call, db.DB); err != nil {
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`create table if not exists geblang_migrations (id text primary key, applied_at text not null)`); err != nil {
		return nil, err
	}
	applied := []runtime.Value{}
	skipped := []runtime.Value{}
	for _, migration := range migrations.Elements {
		dict, ok := migration.(runtime.Dict)
		if !ok {
			return nil, fmt.Errorf("%s each migration must be dict", call.Callee.String())
		}
		id, ok := dictStringField(dict, "id")
		if !ok || id == "" {
			return nil, fmt.Errorf("%s migration.id must be non-empty string", call.Callee.String())
		}
		sqlText, ok := dictStringField(dict, "sql")
		if !ok || strings.TrimSpace(sqlText) == "" {
			return nil, fmt.Errorf("%s migration.sql must be non-empty string", call.Callee.String())
		}
		var existing string
		err := tx.QueryRow(`select id from geblang_migrations where id = `+idPlaceholder, id).Scan(&existing)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if err == nil {
			skipped = append(skipped, runtime.String{Value: id})
			continue
		}
		if _, err := tx.Exec(sqlText); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`insert into geblang_migrations (id, applied_at) values (`+idPlaceholder+`, `+appliedAtPlaceholder+`)`, id, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return nil, err
		}
		applied = append(applied, runtime.String{Value: id})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "applied", &runtime.List{Elements: applied})
	putDict(entries, "skipped", &runtime.List{Elements: skipped})
	return runtime.DictFromEntries(entries, nil), nil
}

func intOption(call *ast.CallExpression, value runtime.Value, name string) (int, error) {
	n, err := int64Argument(call, value, name)
	if err != nil {
		return 0, err
	}
	if n < 0 || n > int64(^uint(0)>>1) {
		return 0, native.OptionValueError("%s %s out of range", call.Callee.String(), name)
	}
	return int(n), nil
}

func sqlRowsToRuntime(rows *sql.Rows) (runtime.Value, error) {
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	kinds := sqlColumnKinds(rows)
	out := []runtime.Value{}
	for rows.Next() {
		row, err := scanSQLRow(rows, columns, kinds)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &runtime.List{Elements: out}, nil
}

type sqlColumnKind int

const (
	sqlColumnText sqlColumnKind = iota
	sqlColumnBytes
	sqlColumnDecimal
	sqlColumnInstant
	sqlColumnBool
)

// sqlColumnKinds classifies columns by declared type; drivers scan many types (MySQL text, decimals, dates) as []byte.
func sqlColumnKinds(rows *sql.Rows) []sqlColumnKind {
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil
	}
	out := make([]sqlColumnKind, len(types))
	for i, t := range types {
		name := strings.ToUpper(t.DatabaseTypeName())
		if paren := strings.IndexByte(name, '('); paren >= 0 {
			name = strings.TrimSpace(name[:paren])
		}
		switch {
		case strings.Contains(name, "BLOB"), strings.Contains(name, "BINARY"), name == "BYTEA":
			out[i] = sqlColumnBytes
		case name == "NUMERIC", name == "DECIMAL":
			out[i] = sqlColumnDecimal
		case name == "DATE", name == "DATETIME", name == "TIMESTAMP", name == "TIMESTAMPTZ":
			out[i] = sqlColumnInstant
		case name == "BOOLEAN", name == "BOOL":
			out[i] = sqlColumnBool
		}
	}
	return out
}

// sqlKindValue converts a scanned value by column kind, leaving it as scanned when it does not fit the kind.
func sqlKindValue(raw any, kind sqlColumnKind) any {
	switch kind {
	case sqlColumnBytes:
		if s, ok := raw.(string); ok {
			return []byte(s)
		}
		return raw
	case sqlColumnDecimal:
		if text, ok := sqlText(raw); ok {
			if rat, ok := new(big.Rat).SetString(text); ok {
				return runtime.Decimal{Value: rat}
			}
			return text
		}
	case sqlColumnInstant:
		if text, ok := sqlText(raw); ok {
			for _, layout := range []string{"2006-01-02 15:04:05.999999999", "2006-01-02"} {
				if t, err := time.ParseInLocation(layout, text, time.UTC); err == nil {
					return t
				}
			}
			return text
		}
	case sqlColumnBool:
		if n, ok := raw.(int64); ok && (n == 0 || n == 1) {
			return n == 1
		}
	}
	if b, ok := raw.([]byte); ok && kind != sqlColumnBytes {
		return string(b)
	}
	return raw
}

func sqlText(raw any) (string, bool) {
	switch v := raw.(type) {
	case string:
		return v, true
	case []byte:
		return string(v), true
	}
	return "", false
}

func scanSQLRow(rows *sql.Rows, columns []string, kinds []sqlColumnKind) (runtime.Value, error) {
	raw := make([]any, len(columns))
	dest := make([]any, len(columns))
	for i := range raw {
		dest[i] = &raw[i]
	}
	if err := rows.Scan(dest...); err != nil {
		return nil, err
	}
	row := runtime.NewDictHint(len(columns))
	for i, column := range columns {
		kind := sqlColumnText
		if i < len(kinds) {
			kind = kinds[i]
		}
		if converted, ok := sqlKindValue(raw[i], kind).(runtime.Value); ok {
			putDictV(row, column, converted)
			continue
		}
		value, err := sqlValueToRuntime(sqlKindValue(raw[i], kind))
		if err != nil {
			return nil, err
		}
		putDictV(row, column, value)
	}
	return row, nil
}

func (e *Evaluator) dbClose(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	handle, err := dbHandleID(args[0], native.DBConnectionHandle)
	if err != nil {
		return nil, err
	}
	e.dbMu.Lock()
	db, ok := e.dbs[handle]
	if ok {
		delete(e.dbs, handle)
		e.releaseHandle(handle)
		delete(e.dbDrivers, handle)
		delete(e.dbPinned, handle)
	}
	e.dbMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown database handle %d", handle)
	}
	return runtime.Null{}, db.Close()
}

func (e *Evaluator) dbHandle(value runtime.Value) (*dbPool, error) {
	handle, err := dbHandleID(value, native.DBConnectionHandle)
	if err != nil {
		return nil, err
	}
	e.dbMu.Lock()
	db, ok := e.dbs[handle]
	e.dbMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown database handle %d", handle)
	}
	return db, nil
}

func (e *Evaluator) dbDriver(handle int64) (string, error) {
	e.dbMu.Lock()
	driver, ok := e.dbDrivers[handle]
	e.dbMu.Unlock()
	if !ok {
		return "", fmt.Errorf("unknown database handle %d", handle)
	}
	return driver, nil
}

func (e *Evaluator) dbDriverName(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a connection", call.Callee.String())
	}
	return e.dbDriverNameOf(args[0])
}

// dbDriverNameOf reports sqlite, postgres or mysql for a connection handle or Connection.
func (e *Evaluator) dbDriverNameOf(value runtime.Value) (runtime.Value, error) {
	driver, err := e.dbDriverFromValue(value)
	if err != nil {
		return nil, err
	}
	if driver == "pgx" {
		driver = "postgres"
	}
	return runtime.String{Value: driver}, nil
}

func (e *Evaluator) dbDriverFromValue(value runtime.Value) (string, error) {
	handle, err := dbHandleID(value, native.DBConnectionHandle)
	if err != nil {
		return "", err
	}
	return e.dbDriver(handle)
}

func (e *Evaluator) txHandle(value runtime.Value) (*dbTxHandle, error) {
	handle, err := dbHandleID(value, native.DBTransactionHandle)
	if err != nil {
		return nil, err
	}
	e.dbMu.Lock()
	tx, ok := e.txs[handle]
	e.dbMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown transaction handle %d", handle)
	}
	return tx, nil
}

func (e *Evaluator) takeTxHandle(value runtime.Value) (*dbTxHandle, error) {
	handle, err := dbHandleID(value, native.DBTransactionHandle)
	if err != nil {
		return nil, err
	}
	e.dbMu.Lock()
	tx, ok := e.txs[handle]
	if ok {
		delete(e.txs, handle)
		e.releaseHandle(handle)
	}
	e.dbMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown transaction handle %d", handle)
	}
	return tx, nil
}

func (e *Evaluator) stmtHandle(value runtime.Value) (*dbStmtHandle, error) {
	handle, err := dbHandleID(value, native.DBStatementHandle)
	if err != nil {
		return nil, err
	}
	e.dbMu.Lock()
	stmt, ok := e.stmts[handle]
	e.dbMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown statement handle %d", handle)
	}
	return stmt, nil
}

func (e *Evaluator) takeStmtHandle(value runtime.Value) (*dbStmtHandle, error) {
	handle, err := dbHandleID(value, native.DBStatementHandle)
	if err != nil {
		return nil, err
	}
	e.dbMu.Lock()
	stmt, ok := e.stmts[handle]
	if ok {
		delete(e.stmts, handle)
		e.releaseHandle(handle)
	}
	e.dbMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown statement handle %d", handle)
	}
	return stmt, nil
}

// sqliteDSNWithOptions turns the sqlite tuning options into `_pragma=` DSN params.
func (e *Evaluator) sqliteDSNWithOptions(call *ast.CallExpression, dsn string, args []runtime.Value) (string, error) {
	var opts dburl.Options
	if len(args) == 1 {
		if d, ok := args[0].(runtime.Dict); ok {
			opts = dictDBOptions(d)
		}
	}
	out, err := dburl.SQLiteDSN(dsn, opts)
	if err != nil {
		return "", fmt.Errorf("%s %v", call.Callee.String(), err)
	}
	return out, nil
}

type dictDBOptions runtime.Dict

func (d dictDBOptions) Int(name string) (int64, bool, error) {
	value, ok := dictField(runtime.Dict(d), name)
	if !ok {
		return 0, false, nil
	}
	n, err := rawInt64(value, name)
	if err != nil {
		return 0, true, err
	}
	if n < 0 || n > int64(^uint(0)>>1) {
		return 0, true, fmt.Errorf("%s out of range", name)
	}
	return n, true, nil
}

func (d dictDBOptions) Bool(name string) (bool, bool) {
	return dictBoolField(runtime.Dict(d), name)
}

func (d dictDBOptions) String(name string) (string, bool) {
	return dictStringField(runtime.Dict(d), name)
}

// dbHandleID also unwraps the class API objects, which carry their handle in a handle field.
func dbHandleID(value runtime.Value, kind native.HandleKind) (int64, error) {
	if inst, ok := value.(*runtime.Instance); ok {
		if h, ok := inst.GetField("handle"); ok {
			return kind.ID(h)
		}
	}
	return kind.ID(value)
}

// dbConnectionSpec returns the SQL driver, its DSN and the args whose options dict drives sqlite and pool tuning.
func dbConnectionSpec(call *ast.CallExpression, args []runtime.Value) (string, string, []runtime.Value, error) {
	name := call.Callee.String()
	if len(args) == 1 {
		if raw, ok := args[0].(runtime.String); ok {
			spec, err := dburl.Parse(raw.Value)
			if err != nil {
				return "", "", nil, dbURLError(name, err)
			}
			return dburl.SQLDriverName(spec.Driver), spec.DSN, []runtime.Value{dbURLOptions(spec.Options, runtime.NewDict())}, nil
		}
		options, ok := args[0].(runtime.Dict)
		if !ok {
			return "", "", nil, fmt.Errorf("%s expects a database URL, an options dict, or driver and connection string", name)
		}
		if raw, ok := dictStringField(options, "url"); ok && dburl.HasScheme(raw) {
			return dbURLDictSpec(name, raw, options)
		}
		driver, ok := dictStringField(options, "driver")
		if !ok || driver == "" {
			return "", "", nil, fmt.Errorf("%s options.driver must be a non-empty string", name)
		}
		driverName, err := dbDriverName(driver)
		if err != nil {
			return "", "", nil, err
		}
		if dsn, ok := firstDictStringField(options, "dsn", "connectionString", "url"); ok {
			return driverName, dsn, args, nil
		}
		dsn, err := dbBuildDSN(driver, options)
		if err != nil {
			return "", "", nil, fmt.Errorf("%s %v", name, err)
		}
		return driverName, dsn, args, nil
	}
	if len(args) != 2 {
		return "", "", nil, fmt.Errorf("%s expects a database URL, an options dict, or driver and connection string", name)
	}
	driver, ok := args[0].(runtime.String)
	if !ok {
		return "", "", nil, fmt.Errorf("%s driver must be string", name)
	}
	dsn, ok := args[1].(runtime.String)
	if !ok {
		return "", "", nil, fmt.Errorf("%s connection string must be string", name)
	}
	driverName, err := dbDriverName(driver.Value)
	if err != nil {
		return "", "", nil, err
	}
	return driverName, dsn.Value, args, nil
}

func dbURLDictSpec(name, raw string, options runtime.Dict) (string, string, []runtime.Value, error) {
	if _, ok := firstDictStringField(options, "dsn", "connectionString"); ok {
		return "", "", nil, runtime.ClassifiedError{Class: "ValueError", Message: name + " options.url with a scheme cannot be combined with options.dsn or options.connectionString"}
	}
	spec, err := dburl.Parse(raw)
	if err != nil {
		return "", "", nil, dbURLError(name, err)
	}
	driverName := dburl.SQLDriverName(spec.Driver)
	if value, ok := dictField(options, "driver"); ok {
		driver, isString := value.(runtime.String)
		if !isString || driver.Value == "" {
			return "", "", nil, fmt.Errorf("%s options.driver must be a non-empty string", name)
		}
		named, err := dbDriverName(driver.Value)
		if err != nil {
			return "", "", nil, err
		}
		if named != driverName {
			return "", "", nil, runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%s options.driver %q does not match the %s database URL", name, driver.Value, spec.Driver)}
		}
	}
	return driverName, spec.DSN, []runtime.Value{dbURLOptions(spec.Options, options)}, nil
}

// dbURLOptions merges URL query options under the options dict, so a dict key wins.
func dbURLOptions(urlOptions map[string]any, options runtime.Dict) runtime.Dict {
	merged := runtime.NewDict()
	keys := make([]string, 0, len(urlOptions))
	for key := range urlOptions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		var value runtime.Value
		switch v := urlOptions[key].(type) {
		case int64:
			value = runtime.NewInt64(v)
		case bool:
			value = runtime.Bool{Value: v}
		case string:
			value = runtime.String{Value: v}
		}
		k := runtime.String{Value: key}
		merged.PutEntry(native.DictKey(k), runtime.DictEntry{Key: k, Value: value})
	}
	options.ForEachEntry(func(key string, entry runtime.DictEntry) bool {
		merged.PutEntry(key, entry)
		return true
	})
	return merged
}

func dbURLError(name string, err error) error {
	return runtime.ClassifiedError{Class: "ValueError", Message: name + " " + err.Error()}
}

func dbDriverName(name string) (string, error) {
	switch name {
	case "sqlite":
		return "sqlite", nil
	case "postgres", "postgresql":
		return "pgx", nil
	case "mysql":
		return "mysql", nil
	default:
		return "", fmt.Errorf("unsupported database driver %q", name)
	}
}

func dbBuildDSN(driver string, options runtime.Dict) (string, error) {
	if driver == "postgresql" {
		driver = "postgres"
	}
	switch driver {
	case "sqlite":
		if path, ok := firstDictStringField(options, "path", "file", "database", "dbname"); ok && path != "" {
			return path, nil
		}
		if memory, ok := dictBoolField(options, "memory"); ok && memory {
			return ":memory:", nil
		}
		return "", fmt.Errorf("sqlite options require path or memory")
	case "postgres":
		host, _ := dictStringField(options, "host")
		if host == "" {
			host = "localhost"
		}
		port := int64(5432)
		if value, ok := dictField(options, "port"); ok {
			n, err := runtimeInt64(value, "port")
			if err != nil {
				return "", err
			}
			port = n
		}
		database, _ := firstDictStringField(options, "database", "dbname")
		user, _ := dictStringField(options, "user")
		password, _ := dictStringField(options, "password")
		sslmode, _ := dictStringField(options, "sslmode")
		if sslmode == "" {
			sslmode = "prefer"
		}
		parts := []string{"host=" + pgDSNValue(host), fmt.Sprintf("port=%d", port)}
		if user != "" {
			parts = append(parts, "user="+pgDSNValue(user))
		}
		if password != "" {
			parts = append(parts, "password="+pgDSNValue(password))
		}
		if database != "" {
			parts = append(parts, "dbname="+pgDSNValue(database))
		}
		parts = append(parts, "sslmode="+pgDSNValue(sslmode))
		return strings.Join(parts, " "), nil
	case "mysql":
		cfg := mysql.NewConfig()
		cfg.User, _ = dictStringField(options, "user")
		cfg.Passwd, _ = dictStringField(options, "password")
		cfg.DBName, _ = firstDictStringField(options, "database", "dbname")
		host, _ := dictStringField(options, "host")
		socket, _ := dictStringField(options, "socket")
		if socket != "" {
			cfg.Net = "unix"
			cfg.Addr = socket
		} else {
			if host == "" {
				host = "127.0.0.1"
			}
			port := int64(3306)
			if value, ok := dictField(options, "port"); ok {
				n, err := runtimeInt64(value, "port")
				if err != nil {
					return "", err
				}
				port = n
			}
			cfg.Net = "tcp"
			cfg.Addr = fmt.Sprintf("%s:%d", host, port)
		}
		cfg.ParseTime = true
		if parseTime, ok := dictBoolField(options, "parseTime"); ok {
			cfg.ParseTime = parseTime
		}
		if charset, ok := dictStringField(options, "charset"); ok && charset != "" {
			if err := cfg.Apply(mysql.Charset(charset, "")); err != nil {
				return "", err
			}
		}
		if loc, ok := dictStringField(options, "loc"); ok && loc != "" {
			location, err := time.LoadLocation(loc)
			if err != nil {
				return "", fmt.Errorf("invalid loc %q: %v", loc, err)
			}
			cfg.Loc = location
		}
		return cfg.FormatDSN(), nil
	default:
		return "", fmt.Errorf("unsupported database driver %q", driver)
	}
}

func pgDSNValue(value string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(value) + "'"
}

func dbPlaceholder(driver string, index int) string {
	if driver == "pgx" {
		return fmt.Sprintf("$%d", index)
	}
	return "?"
}

func dbStandardQueryAndArgs(call *ast.CallExpression, driver string, args []runtime.Value) (string, []any, error) {
	if len(args) < 1 {
		return "", nil, fmt.Errorf("%s expects query", call.Callee.String())
	}
	query, ok := args[0].(runtime.String)
	if !ok {
		return "", nil, fmt.Errorf("%s query must be string", call.Callee.String())
	}
	normalized, paramNames, err := dbNormalizeQuery(query.Value, driver)
	if err != nil {
		return "", nil, err
	}
	sqlArgs, err := dbBindArgs(driver, args[1:], paramNames)
	if err != nil {
		return "", nil, fmt.Errorf("%s %v", call.Callee.String(), err)
	}
	return normalized, sqlArgs, nil
}

func dbNormalizeQuery(query, driver string) (string, []string, error) {
	var out strings.Builder
	names := []string{}
	index := 1
	for i := 0; i < len(query); {
		ch := query[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			escapes := (driver == "mysql" && ch != '`') || (driver == "pgx" && ch == '\'' && isPostgresEscapeStringPrefix(query, i))
			i = copyQuotedSQL(&out, query, i, ch, escapes)
			continue
		}
		if ch == '-' && i+1 < len(query) && query[i+1] == '-' || ch == '#' && driver == "mysql" {
			i = copySQLUntilNewline(&out, query, i)
			continue
		}
		if ch == '/' && i+1 < len(query) && query[i+1] == '*' {
			i = copySQLBlockComment(&out, query, i)
			continue
		}
		if ch == '$' && driver == "pgx" && (i == 0 || !isSQLIdentifierByte(query[i-1])) {
			if next, ok := copyDollarQuotedSQL(&out, query, i); ok {
				i = next
				continue
			}
		}
		if ch == ':' && i+1 < len(query) && query[i+1] == ':' {
			out.WriteString("::")
			i += 2
			continue
		}
		if ch == '?' && i+1 < len(query) && query[i+1] == '?' {
			out.WriteByte('?')
			i += 2
			continue
		}
		if ch == '?' {
			out.WriteString(dbPlaceholder(driver, index))
			index++
			i++
			continue
		}
		if ch == ':' && i+1 < len(query) && isDBParamStart(query[i+1]) {
			j := i + 2
			for j < len(query) && isDBParamPart(query[j]) {
				j++
			}
			names = append(names, query[i+1:j])
			out.WriteString(dbPlaceholder(driver, index))
			index++
			i = j
			continue
		}
		out.WriteByte(ch)
		i++
	}
	return out.String(), names, nil
}

// copyQuotedSQL copies a quoted literal; backslash escapes apply only where the dialect has them.
func copyQuotedSQL(out *strings.Builder, query string, start int, quote byte, escapes bool) int {
	out.WriteByte(query[start])
	for i := start + 1; i < len(query); i++ {
		out.WriteByte(query[i])
		if query[i] == quote {
			if i+1 < len(query) && query[i+1] == quote {
				i++
				out.WriteByte(query[i])
				continue
			}
			return i + 1
		}
		if escapes && query[i] == '\\' && i+1 < len(query) {
			i++
			out.WriteByte(query[i])
		}
	}
	return len(query)
}

// copyDollarQuotedSQL copies a PostgreSQL $tag$...$tag$ string; ok is false when start opens no tag.
func copyDollarQuotedSQL(out *strings.Builder, query string, start int) (int, bool) {
	j := start + 1
	if j < len(query) && isDBParamStart(query[j]) {
		for j < len(query) && isDBParamPart(query[j]) {
			j++
		}
	}
	if j >= len(query) || query[j] != '$' {
		return start, false
	}
	tag := query[start : j+1]
	closing := strings.Index(query[j+1:], tag)
	if closing < 0 {
		return start, false
	}
	end := j + 1 + closing + len(tag)
	out.WriteString(query[start:end])
	return end, true
}

func copySQLUntilNewline(out *strings.Builder, query string, start int) int {
	for i := start; i < len(query); i++ {
		out.WriteByte(query[i])
		if query[i] == '\n' {
			return i + 1
		}
	}
	return len(query)
}

func copySQLBlockComment(out *strings.Builder, query string, start int) int {
	out.WriteString("/*")
	for i := start + 2; i < len(query); i++ {
		out.WriteByte(query[i])
		if query[i] == '*' && i+1 < len(query) && query[i+1] == '/' {
			out.WriteByte('/')
			return i + 2
		}
	}
	return len(query)
}

// isPostgresEscapeStringPrefix reports whether the quote at i opens E'...', with E a standalone token.
func isPostgresEscapeStringPrefix(query string, i int) bool {
	if i == 0 || (query[i-1] != 'E' && query[i-1] != 'e') {
		return false
	}
	return i == 1 || !isSQLIdentifierByte(query[i-2])
}

func isSQLIdentifierByte(ch byte) bool {
	return isDBParamPart(ch) || ch == '$' || ch >= 0x80
}

func isDBParamStart(ch byte) bool {
	return ch == '_' || (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z')
}

func isDBParamPart(ch byte) bool {
	return isDBParamStart(ch) || (ch >= '0' && ch <= '9')
}

func dbBindArgs(driver string, values []runtime.Value, paramNames []string) ([]any, error) {
	if len(values) == 1 {
		switch value := values[0].(type) {
		case *runtime.List:
			return dbArgs(driver, value.Elements)
		case runtime.Dict:
			if len(paramNames) == 0 {
				return nil, fmt.Errorf("named parameter dict requires :name placeholders")
			}
			return dbNamedArgs(driver, value, paramNames)
		}
	}
	return dbArgs(driver, values)
}

func dbPreparedArgs(driver string, values []runtime.Value, paramNames []string) ([]any, error) {
	return dbBindArgs(driver, values, paramNames)
}

func dbNamedArgs(driver string, dict runtime.Dict, names []string) ([]any, error) {
	args := make([]any, 0, len(names))
	for _, name := range names {
		value, ok := dictField(dict, name)
		if !ok {
			return nil, fmt.Errorf("missing named database parameter %q", name)
		}
		arg, err := dbArgFor(driver, value)
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
	}
	return args, nil
}

func dbArgs(driver string, values []runtime.Value) ([]any, error) {
	args := make([]any, 0, len(values))
	for _, value := range values {
		arg, err := dbArgFor(driver, value)
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
	}
	return args, nil
}

// dbArgFor converts a parameter, binding a list as a PostgreSQL array.
func dbArgFor(driver string, value runtime.Value) (any, error) {
	list, isList := value.(*runtime.List)
	if !isList {
		return dbArg(value)
	}
	if driver != "pgx" {
		return nil, fmt.Errorf("a list parameter needs PostgreSQL; with %s, write one placeholder per element (for example IN (?, ?, ?))", dbDriverDisplayName(driver))
	}
	return dbArrayArg(list)
}

// dbArrayArg converts a list whose elements share one scalar kind into the matching Go slice.
func dbArrayArg(list *runtime.List) (any, error) {
	kind := ""
	for _, element := range list.Elements {
		var elementKind string
		switch element.(type) {
		case runtime.SmallInt, runtime.Int:
			elementKind = "int"
		case runtime.String:
			elementKind = "string"
		case runtime.Float:
			elementKind = "float"
		case runtime.Decimal:
			elementKind = "decimal"
		case runtime.Bool:
			elementKind = "bool"
		default:
			return nil, fmt.Errorf("database list parameters hold ints, strings, floats, decimals or bools; got %s", element.TypeName())
		}
		if kind != "" && kind != elementKind {
			return nil, fmt.Errorf("database list parameter mixes %s and %s elements", kind, elementKind)
		}
		kind = elementKind
	}
	switch kind {
	case "int":
		out := make([]int64, len(list.Elements))
		for i, element := range list.Elements {
			value, err := dbArg(element)
			if err != nil {
				return nil, err
			}
			out[i] = value.(int64)
		}
		return out, nil
	case "float":
		out := make([]float64, len(list.Elements))
		for i, element := range list.Elements {
			out[i] = element.(runtime.Float).Value
		}
		return out, nil
	case "bool":
		out := make([]bool, len(list.Elements))
		for i, element := range list.Elements {
			out[i] = element.(runtime.Bool).Value
		}
		return out, nil
	}
	out := make([]string, len(list.Elements))
	for i, element := range list.Elements {
		value, err := dbArg(element)
		if err != nil {
			return nil, err
		}
		out[i] = value.(string)
	}
	return out, nil
}

const dbRepeatingDecimalPlaces = 20

// dbDecimalText renders a terminating decimal exactly; a repeating one is rounded to dbRepeatingDecimalPlaces.
func dbDecimalText(r *big.Rat) string {
	denom := new(big.Int).Set(r.Denom())
	twos := int(denom.TrailingZeroBits())
	denom.Rsh(denom, uint(twos))
	five := big.NewInt(5)
	fives := 0
	quotient, remainder := new(big.Int), new(big.Int)
	for {
		quotient.QuoRem(denom, five, remainder)
		if remainder.Sign() != 0 {
			break
		}
		denom.Set(quotient)
		fives++
	}
	if denom.Cmp(big.NewInt(1)) != 0 {
		return r.FloatString(dbRepeatingDecimalPlaces)
	}
	return r.FloatString(max(twos, fives))
}

func dbArg(value runtime.Value) (any, error) {
	switch value := value.(type) {
	case runtime.Null:
		return nil, nil
	case runtime.Bool:
		return value.Value, nil
	case runtime.SmallInt:
		return value.Value, nil
	case runtime.Int:
		if !value.Value.IsInt64() {
			return nil, fmt.Errorf("database int argument is out of int64 range")
		}
		return value.Value.Int64(), nil
	case runtime.Decimal:
		return dbDecimalText(value.Value), nil
	case runtime.Float:
		return value.Value, nil
	case runtime.String:
		return value.Value, nil
	case runtime.Bytes:
		return value.Value, nil
	case runtime.DateTimeInstant:
		return time.Unix(value.Unix, value.Nanos).UTC(), nil
	default:
		return nil, fmt.Errorf("unsupported database argument type %s", value.TypeName())
	}
}

func sqlValueToRuntime(value any) (runtime.Value, error) {
	switch value := value.(type) {
	case nil:
		return runtime.Null{}, nil
	case bool:
		return runtime.Bool{Value: value}, nil
	case int64:
		return runtime.NewInt64(value), nil
	case int:
		return runtime.NewInt64(int64(value)), nil
	case int32:
		return runtime.NewInt64(int64(value)), nil
	case int16:
		return runtime.NewInt64(int64(value)), nil
	case int8:
		return runtime.NewInt64(int64(value)), nil
	case uint64:
		return runtime.Int{Value: new(big.Int).SetUint64(value)}, nil
	case uint:
		return runtime.Int{Value: new(big.Int).SetUint64(uint64(value))}, nil
	case uint32:
		return runtime.NewInt64(int64(value)), nil
	case uint16:
		return runtime.NewInt64(int64(value)), nil
	case uint8:
		return runtime.NewInt64(int64(value)), nil
	case float64:
		return runtime.Float{Value: value}, nil
	case float32:
		return runtime.Float{Value: float64(value)}, nil
	case string:
		return runtime.String{Value: value}, nil
	case []byte:
		return runtime.Bytes{Value: value}, nil
	case time.Time:
		return native.InstantFromTime(value), nil
	default:
		return nil, fmt.Errorf("unsupported database value type %T", value)
	}
}

func dbDriverDisplayName(driver string) string {
	switch driver {
	case "mysql":
		return "MySQL"
	case "sqlite":
		return "SQLite"
	}
	return driver
}
