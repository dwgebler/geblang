package evaluator

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func openTestPool(t *testing.T) *dbPool {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "test.db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	pool := newDBPool(db, "sqlite")
	mustExec(t, pool, "CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT)")
	mustExec(t, pool, "INSERT INTO items VALUES (1, 'one'), (2, 'two')")
	return pool
}

func mustExec(t *testing.T, pool *dbPool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func readRow(pool *dbPool, query string, args ...any) (string, error) {
	rows, err := pool.Query(query, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return "", err
	}
	values := make([]any, len(columns))
	targets := make([]any, len(columns))
	for i := range values {
		targets[i] = &values[i]
	}
	if !rows.Next() {
		return fmt.Sprint(columns), rows.Err()
	}
	if err := rows.Scan(targets...); err != nil {
		return "", err
	}
	return fmt.Sprint(columns) + fmt.Sprint(values), rows.Err()
}

func TestDBPool_SimilarSQL_EachRunsItsOwnText(t *testing.T) {
	pool := openTestPool(t)
	queries := map[string]string{
		"SELECT name FROM items WHERE id = 1":          "[name][one]",
		"SELECT name FROM items WHERE id = 2":          "[name][two]",
		"SELECT name FROM items WHERE id = 2 ":         "[name][two]",
		"SELECT NAME FROM items WHERE id = 1":          "[name][one]",
		"SELECT name AS n FROM items WHERE id = 1":     "[n][one]",
		"SELECT name FROM items WHERE id = 1 -- again": "[name][one]",
		"SELECT 'A'": "['A'][A]",
		"SELECT 'a'": "['a'][a]",
	}

	for round := range 5 {
		for query, want := range queries {
			got, err := readRow(pool, query)

			if plain, plainErr := readRow(newDBPool(pool.DB, "plain"), query); plainErr != nil || plain != want {
				t.Fatalf("%s without reuse: %s, %v, want %s", query, plain, plainErr, want)
			}
			if err != nil || got != want {
				t.Fatalf("round %d, %s: got %s, %v, want %s", round, query, got, err, want)
			}
		}
	}
}

func TestDBPool_SchemaChanges_RepeatedSQLSeesTheNewTable(t *testing.T) {
	pool := openTestPool(t)
	const query = "SELECT * FROM items ORDER BY id"
	check := func(want string) {
		t.Helper()
		for range 4 {
			if got, err := readRow(pool, query); err != nil || got != want {
				t.Fatalf("got %s, %v, want %s", got, err, want)
			}
		}
	}

	check("[id name][1 one]")
	mustExec(t, pool, "ALTER TABLE items ADD COLUMN size INTEGER DEFAULT 7")
	check("[id name size][1 one 7]")
	mustExec(t, pool, "DROP TABLE items")
	if got, err := readRow(pool, query); err == nil {
		t.Fatalf("a dropped table returned %s", got)
	}
	mustExec(t, pool, "CREATE TABLE items (title TEXT, id INTEGER)")
	mustExec(t, pool, "INSERT INTO items VALUES ('new', 9)")
	check("[title id][new 9]")
}

func TestDBPool_ForeignKeysSwitchedOn_RepeatedInsertIsChecked(t *testing.T) {
	pool := openTestPool(t)
	pool.SetMaxOpenConns(1)
	mustExec(t, pool, "CREATE TABLE parts (item INTEGER REFERENCES items(id))")
	const insert = "INSERT INTO parts VALUES (?)"
	for range 3 {
		mustExec(t, pool, insert, 99)
	}

	mustExec(t, pool, "PRAGMA foreign_keys = ON")
	_, err := pool.Exec(insert, 99)

	if err == nil {
		t.Fatal("an insert prepared before the switch broke a foreign key")
	}
}

func TestDBPool_ArgumentsChange_NothingIsLeftFromTheLastCall(t *testing.T) {
	pool := openTestPool(t)
	const query = "SELECT ?1, name FROM items WHERE id = ?2"

	for i := range 6 {
		id := i%2 + 1
		got, err := readRow(pool, query, i, id)
		if want := fmt.Sprintf("[?1 name][%d %s]", i, []string{"one", "two"}[id-1]); err != nil || got != want {
			t.Fatalf("got %s, %v, want %s", got, err, want)
		}
	}
	_, plain := pool.DB.Query(query, 1)
	_, kept := pool.Query(query, 1)
	if plain == nil || kept == nil || plain.Error() != kept.Error() {
		t.Fatalf("missing argument: %v, want %v", kept, plain)
	}
	if got, err := readRow(pool, query, 5, 1); err != nil || got != "[?1 name][5 one]" {
		t.Fatalf("after the error: %s, %v", got, err)
	}
}

func TestDBPool_OpenRowsOfTheSameSQL_DoNotDisturbEachOther(t *testing.T) {
	pool := openTestPool(t)
	const query = "SELECT id FROM items ORDER BY id"
	for range 3 {
		if _, err := readRow(pool, query); err != nil {
			t.Fatal(err)
		}
	}
	first, err := pool.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	first.Next()

	got, err := readRow(pool, query)
	var id int
	more := first.Next()
	scanned := first.Scan(&id)

	if err != nil || got != "[id][1]" || !more || scanned != nil || id != 2 {
		t.Fatalf("second query %s, %v; first then read %d, %v, %v", got, err, id, more, scanned)
	}
}

func TestDBPool_ManyStatements_KeepsALimitedNumber(t *testing.T) {
	pool := openTestPool(t)

	for i := range 3 * maxKeptStatements {
		query := fmt.Sprintf("SELECT %d", i)
		for range 3 {
			if got, err := readRow(pool, query); err != nil || got != fmt.Sprintf("[%d][%d]", i, i) {
				t.Fatalf("%s: %s, %v", query, got, err)
			}
		}
	}

	if n := len(pool.statements.kept); n != maxKeptStatements {
		t.Fatalf("kept %d statements, want %d", n, maxKeptStatements)
	}
}

func TestDBPool_ConcurrentUseAndEviction_EveryQueryGetsItsAnswer(t *testing.T) {
	pool := openTestPool(t)
	var wait sync.WaitGroup

	for worker := range 8 {
		wait.Go(func() {
			for i := range 400 {
				n := (i*7 + worker) % (maxKeptStatements + 20)
				if got, err := readRow(pool, fmt.Sprintf("SELECT %d, ?", n), i); err != nil || got != fmt.Sprintf("[%d ?][%d %d]", n, n, i) {
					t.Errorf("SELECT %d: %s, %v", n, got, err)
					return
				}
			}
		})
	}

	wait.Wait()
}

func TestDBPool_TimedOutQuery_TheStatementWorksAfterwards(t *testing.T) {
	pool := openTestPool(t)
	const query = "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?) SELECT count(*) FROM n"
	for range 3 {
		if _, err := readRow(pool, query, 10); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	rows, err := pool.QueryContext(ctx, query, 1_000_000_000)
	if err == nil {
		rows.Next()
		err = rows.Err()
		_ = rows.Close()
	}
	got, after := readRow(pool, query, 10)

	if err == nil || after != nil || got != "[count(*)][10]" {
		t.Fatalf("timeout %v; afterwards %s, %v", err, got, after)
	}
}

func TestKeepableSQL_OnlyPlainReadsAndWrites(t *testing.T) {
	for query, want := range map[string]bool{
		"select 1": true, "\n\tINSERT INTO t VALUES (1)": true, "WITH x AS (SELECT 1) SELECT * FROM x": true, "REPLACE INTO t VALUES (1)": true,
		"PRAGMA user_version": false, "CREATE TABLE t (a)": false, "BEGIN": false, "EXPLAIN SELECT 1": false, "VACUUM": false, "": false, "SELECTED x": false,
	} {
		if got := keepableSQL(query); got != want {
			t.Errorf("%q: got %v", query, got)
		}
	}
}

func TestDBPool_LockedDatabase_RepeatedQueryWaitsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locked.db")
	open := func() *dbPool {
		db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(1500)")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return newDBPool(db, "sqlite")
	}
	holder, pool := open(), open()
	holder.SetMaxOpenConns(1)
	mustExec(t, holder, "CREATE TABLE items (id INTEGER)")
	mustExec(t, holder, "BEGIN EXCLUSIVE")
	const query = "SELECT id FROM items"
	elapsed := func(run func() error) time.Duration {
		start := time.Now()
		if err := run(); err == nil {
			t.Fatal("a locked database answered")
		}
		return time.Since(start)
	}

	first := elapsed(func() error { _, err := readRow(pool, query); return err })
	repeated := elapsed(func() error { _, err := readRow(pool, query); return err })

	if repeated > first+time.Second {
		t.Fatalf("the repeated query waited %v, the first %v", repeated, first)
	}
}
