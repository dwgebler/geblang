package evaluator

import (
	"testing"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

func TestDBConnectionSpecFromURL(t *testing.T) {
	call := syntheticCall("db.connect")
	for _, tc := range []struct {
		args   []runtime.Value
		driver string
		dsn    string
	}{
		{[]runtime.Value{runtime.String{Value: "mysql://app:p%40ss@db:3306/shop?maxOpenConns=4"}}, "mysql", "app:p@ss@tcp(db:3306)/shop?parseTime=true"},
		{[]runtime.Value{runtime.String{Value: "postgresql://app:secret@db/shop?sslmode=require&maxIdleConns=1"}}, "pgx", "postgresql://app:secret@db/shop?sslmode=require"},
		{[]runtime.Value{runtime.String{Value: "postgres"}, runtime.String{Value: "postgres://db/shop"}}, "pgx", "postgres://db/shop"},
		{[]runtime.Value{runtime.String{Value: "postgresql"}, runtime.String{Value: "host=db"}}, "pgx", "host=db"},
	} {
		driver, dsn, _, err := dbConnectionSpec(call, tc.args)
		if err != nil || driver != tc.driver || dsn != tc.dsn {
			t.Fatalf("dbConnectionSpec(%v) = %q, %q, %v; want %q, %q", tc.args, driver, dsn, err, tc.driver, tc.dsn)
		}
	}
}

func TestDBConnectionSpecDictKeyWinsOverURL(t *testing.T) {
	options := runtime.NewDict()
	for key, value := range map[string]runtime.Value{
		"url":          runtime.String{Value: "postgres://db/shop?maxOpenConns=9&connMaxIdleTimeMs=5"},
		"driver":       runtime.String{Value: "postgresql"},
		"maxOpenConns": runtime.NewInt64(3),
	} {
		k := runtime.String{Value: key}
		options.PutEntry(native.DictKey(k), runtime.DictEntry{Key: k, Value: value})
	}
	driver, dsn, args, err := dbConnectionSpec(syntheticCall("db.Connection"), []runtime.Value{options})
	if err != nil || driver != "pgx" || dsn != "postgres://db/shop" {
		t.Fatalf("got %q, %q, %v", driver, dsn, err)
	}
	merged := args[0].(runtime.Dict)
	if v, _ := dictField(merged, "maxOpenConns"); v.Inspect() != "3" {
		t.Fatalf("maxOpenConns = %v, want dict value 3", v)
	}
	if v, _ := dictField(merged, "connMaxIdleTimeMs"); v == nil || v.Inspect() != "5" {
		t.Fatalf("connMaxIdleTimeMs = %v, want URL value 5", v)
	}
}
