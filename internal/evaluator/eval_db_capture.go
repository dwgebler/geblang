package evaluator

import (
	"database/sql"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

func dbCaptureStart(op string, query runtime.Value, params []runtime.Value) *native.CaptureEvent {
	ev := native.StartCapturedCall(native.CaptureDB)
	if ev != nil {
		text, _ := query.(runtime.String)
		ev.SetQuery(op, text.Value, params)
	}
	return ev
}

func dbCaptureExec(ev *native.CaptureEvent, result sql.Result, err error) {
	if ev == nil {
		return
	}
	if err == nil {
		if n, rowsErr := result.RowsAffected(); rowsErr == nil {
			ev.SetRows(n)
		}
	}
	ev.Finish(err)
}

func dbCaptureRowsToRuntime(ev *native.CaptureEvent, rows *sql.Rows) (runtime.Value, error) {
	value, err := sqlRowsToRuntime(rows)
	if ev == nil {
		return value, err
	}
	if list, ok := value.(*runtime.List); ok && err == nil {
		ev.SetRows(int64(len(list.Elements)))
	}
	ev.Finish(err)
	return value, err
}
