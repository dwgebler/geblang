package dburl

import "testing"

func TestSqliteDSNWithDefaults(t *testing.T) {
	const p = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	cases := map[string]string{
		":memory:":                         ":memory:",
		"/data/app.db":                     "file:/data/app.db?" + p,
		"app.db?mode=ro":                   "file:app.db?mode=ro&" + p,
		"file:app.db":                      "file:app.db?" + p,
		"file:app.db?cache=shared":         "file:app.db?cache=shared&" + p,
		"app.db?_pragma=busy_timeout(100)": "app.db?_pragma=busy_timeout(100)",
	}
	for in, want := range cases {
		if got := sqliteDSNWithDefaults(in); got != want {
			t.Errorf("dsn %q: got %q want %q", in, got, want)
		}
	}
}

func TestSQLiteDSNAppliesOptions(t *testing.T) {
	cases := []struct {
		dsn  string
		opts Options
		want string
		err  string
	}{
		{"/data/app.db", nil, "file:/data/app.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)", ""},
		{"/data/app.db", MapOptions{}, "file:/data/app.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)", ""},
		{
			"/data/app.db", MapOptions{"busyTimeoutMs": int64(250), "wal": false, "synchronous": "full", "foreignKeys": true, "cacheSizeKb": int64(2048), "mmapSizeMb": int64(2), "tempStoreMemory": true, "txLock": "IMMEDIATE"},
			"file:/data/app.db?_pragma=busy_timeout(250)&_pragma=synchronous(FULL)&_pragma=foreign_keys(ON)&_pragma=cache_size(-2048)&_pragma=mmap_size(2097152)&_pragma=temp_store(MEMORY)&_txlock=immediate", "",
		},
		{"//data/my#1%.db", MapOptions{"foreignKeys": true}, "file:/data/my%231%25.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)", ""},
		{"app.db?_pragma=busy_timeout(1)", MapOptions{"foreignKeys": true}, "file:app.db?_pragma=busy_timeout(1)&_pragma=foreign_keys(ON)", ""},
		{":memory:", MapOptions{"foreignKeys": true}, ":memory:", ""},
		{"app.db", MapOptions{"synchronous": "sometimes"}, "", "synchronous must be OFF, NORMAL, FULL, or EXTRA"},
		{"app.db", MapOptions{"txLock": "later"}, "", "txLock must be deferred, immediate, or exclusive"},
		{"app.db", MapOptions{"busyTimeoutMs": int64(-1)}, "", "busyTimeoutMs out of range"},
	}
	for _, tc := range cases {
		got, err := SQLiteDSN(tc.dsn, tc.opts)
		if tc.err != "" {
			if err == nil || err.Error() != tc.err {
				t.Errorf("SQLiteDSN(%q) error = %v, want %q", tc.dsn, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("SQLiteDSN(%q) = %q, %v; want %q", tc.dsn, got, err, tc.want)
		}
	}
}
