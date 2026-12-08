package dburl

import "testing"

func TestSqliteDSNWithDefaults(t *testing.T) {
	const p = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	cases := map[string]string{
		":memory:":                         ":memory:",
		"file::memory:?cache=shared":       "file::memory:?cache=shared",
		"file:m?mode=memory":               "file:m?mode=memory",
		"":                                 "",
		"m?mode=memory":                    "file:m?mode=memory",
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
		{":memory:", MapOptions{"foreignKeys": true}, "file::memory:?_pragma=foreign_keys(ON)", ""},
		{":memory:", MapOptions{}, ":memory:", ""},
		{":memory:", MapOptions{"busyTimeoutMs": int64(10), "wal": true, "synchronous": "full", "mmapSizeMb": int64(2)}, ":memory:", ""},
		{":memory:", MapOptions{"txLock": "immediate"}, "file::memory:?_txlock=immediate", ""},
		{
			"file::memory:?cache=shared", MapOptions{"foreignKeys": true, "cacheSizeKb": int64(64), "tempStoreMemory": true, "txLock": "immediate", "wal": true},
			"file::memory:?cache=shared&_pragma=foreign_keys(ON)&_pragma=cache_size(-64)&_pragma=temp_store(MEMORY)&_txlock=immediate", "",
		},
		{"file:m?mode=memory", MapOptions{"foreignKeys": true}, "file:m?mode=memory&_pragma=foreign_keys(ON)", ""},
		{"m?mode=memory&cache=shared", MapOptions{"foreignKeys": true}, "file:m?mode=memory&cache=shared&_pragma=foreign_keys(ON)", ""},
		{"", MapOptions{"foreignKeys": true}, "file:?_pragma=foreign_keys(ON)", ""},
		{"", nil, "", ""},
		{"file::memory:", nil, "file::memory:", ""},
		{"m?mode=memory", MapOptions{}, "file:m?mode=memory", ""},
		{"m?mode=memory", nil, "file:m?mode=memory", ""},
		{":memory:", MapOptions{"synchronous": "sometimes"}, "", "synchronous must be OFF, NORMAL, FULL, or EXTRA"},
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

func TestSQLitePerConnectionClassification(t *testing.T) {
	cases := []struct {
		dsn                    string
		privateMemory, perConn bool
	}{
		{":memory:", true, true},
		{"file::memory:", true, true},
		{"file::memory:?cache=private", true, true},
		{"file:db1?mode=memory", true, true},
		{"db1?mode=memory", true, true},
		{"file:db1?mode=memory&cache=private", true, true},
		{"file:db1?mode=memory&cache=shared&cache=private", true, true},
		{"file::memory:?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", true, true},
		{"", false, true},
		{"file:", false, true},
		{"file:?cache=shared", false, true},
		{"file::memory:?cache=shared", false, false},
		{":memory:?cache=shared", false, false},
		{"file:db1?mode=memory&cache=shared", false, false},
		{"file:db1?cache=private&cache=shared&mode=memory", false, false},
		{"file:/data/x?vfs=memdb", false, false},
		{"/data/app.db", false, false},
		{"file:/data/app.db?mode=rwc", false, false},
		{"data/:memory:.db", false, false},
		{"file:app.db?cache=shared", false, false},
	}
	for _, tc := range cases {
		if got := SQLiteIsPrivateMemory(tc.dsn); got != tc.privateMemory {
			t.Errorf("SQLiteIsPrivateMemory(%q) = %v, want %v", tc.dsn, got, tc.privateMemory)
		}
		if got := SQLiteIsPerConnection(tc.dsn); got != tc.perConn {
			t.Errorf("SQLiteIsPerConnection(%q) = %v, want %v", tc.dsn, got, tc.perConn)
		}
	}
}
