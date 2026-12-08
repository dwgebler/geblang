package dburl

import (
	"fmt"
	"strings"
)

// Options supplies sqlite tuning and pool options by name; errors carry no caller prefix.
type Options interface {
	Int(name string) (int64, bool, error)
	Bool(name string) (bool, bool)
	String(name string) (string, bool)
}

// MapOptions adapts the Options parsed from a URL query.
type MapOptions map[string]any

func (m MapOptions) Int(name string) (int64, bool, error) {
	value, ok := m[name]
	if !ok {
		return 0, false, nil
	}
	n, isInt := value.(int64)
	if !isInt {
		return 0, true, fmt.Errorf("%s must be int", name)
	}
	if n < 0 || n > int64(^uint(0)>>1) {
		return 0, true, fmt.Errorf("%s out of range", name)
	}
	return n, true, nil
}

func (m MapOptions) Bool(name string) (bool, bool) {
	b, ok := m[name].(bool)
	return b, ok
}

func (m MapOptions) String(name string) (string, bool) {
	s, ok := m[name].(string)
	return s, ok
}

// PoolOptionNames lists the connection-pool options accepted by every driver.
var PoolOptionNames = []string{"maxOpenConns", "maxIdleConns", "connMaxLifetimeMs", "connMaxIdleTimeMs"}

// SQLiteDSN builds the sqlite driver DSN for a path or DSN; nil opts gives the file defaults only.
func SQLiteDSN(dsn string, opts Options) (string, error) {
	memory := sqliteIsMemoryOrTemp(dsn)
	if opts == nil {
		return sqliteDSNWithDefaults(dsn), nil
	}
	pragmas := []string{}
	busyMs := int64(5000)
	if n, ok, err := opts.Int("busyTimeoutMs"); err != nil {
		return "", err
	} else if ok {
		busyMs = n
	}
	sync := "NORMAL"
	if s, ok := opts.String("synchronous"); ok {
		sync = strings.ToUpper(s)
	}
	switch sync {
	case "OFF", "NORMAL", "FULL", "EXTRA":
	default:
		return "", fmt.Errorf("synchronous must be OFF, NORMAL, FULL, or EXTRA")
	}
	// Memory and temporary databases have no file to lock, journal, sync or map.
	if !memory && !strings.Contains(dsn, "busy_timeout") && !strings.Contains(dsn, "_pragma") {
		pragmas = append(pragmas, fmt.Sprintf("busy_timeout(%d)", busyMs))
		// File databases default to WAL + synchronous(NORMAL); wal:false opts out, an explicit synchronous overrides.
		wal := true
		if b, ok := opts.Bool("wal"); ok {
			wal = b
		}
		if wal {
			pragmas = append(pragmas, "journal_mode(WAL)")
		}
		pragmas = append(pragmas, "synchronous("+sync+")")
	}
	if b, ok := opts.Bool("foreignKeys"); ok && b {
		pragmas = append(pragmas, "foreign_keys(ON)")
	}
	if n, ok, err := opts.Int("cacheSizeKb"); err != nil {
		return "", err
	} else if ok {
		pragmas = append(pragmas, fmt.Sprintf("cache_size(-%d)", n))
	}
	if n, ok, err := opts.Int("mmapSizeMb"); err != nil {
		return "", err
	} else if ok && !memory {
		pragmas = append(pragmas, fmt.Sprintf("mmap_size(%d)", n*1024*1024))
	}
	if b, ok := opts.Bool("tempStoreMemory"); ok && b {
		pragmas = append(pragmas, "temp_store(MEMORY)")
	}
	txLock := ""
	if v, ok := opts.String("txLock"); ok {
		txLock = strings.ToLower(v)
		switch txLock {
		case "deferred", "immediate", "exclusive":
		default:
			return "", fmt.Errorf("txLock must be deferred, immediate, or exclusive")
		}
	}
	if len(pragmas) == 0 && txLock == "" {
		return sqliteDSNWithDefaults(dsn), nil
	}
	if len(pragmas) == 0 {
		dsn = sqliteDSNWithDefaults(dsn)
	}
	out := sqliteFileURI(dsn)
	sep := "?"
	if strings.Contains(out, "?") {
		sep = "&"
	}
	for _, p := range pragmas {
		out += sep + "_pragma=" + p
		sep = "&"
	}
	if txLock != "" {
		// immediate takes the write lock at BEGIN (waiting on busy_timeout) instead of at the first write.
		out += sep + "_txlock=" + txLock
	}
	return out, nil
}

// sqliteDSNWithDefaults gives a file DSN WAL, synchronous NORMAL and a 5s busy_timeout unless it sets its own pragmas.
func sqliteDSNWithDefaults(dsn string) string {
	if dsn == ":memory:" || dsn == "" {
		return dsn
	}
	if sqliteIsMemoryOrTemp(dsn) {
		// A plain path's query reaches SQLite only in URI form.
		return sqliteFileURI(dsn)
	}
	if strings.Contains(dsn, "busy_timeout") || strings.Contains(dsn, "_pragma") {
		return dsn
	}
	const pragma = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	out := sqliteFileURI(dsn)
	if strings.Contains(out, "?") {
		return out + "&" + pragma
	}
	return out + "?" + pragma
}

// sqliteFileURI makes a plain path a file: URI that still names that file, so pragma params can follow it.
func sqliteFileURI(dsn string) string {
	if strings.HasPrefix(dsn, "file:") {
		return dsn
	}
	path, query, hasQuery := strings.Cut(dsn, "?")
	if strings.HasPrefix(path, "//") {
		path = "/" + strings.TrimLeft(path, "/")
	}
	out := "file:" + strings.NewReplacer("%", "%25", "#", "%23").Replace(path)
	if hasQuery {
		out += "?" + query
	}
	return out
}

// SQLiteIsPrivateMemory reports whether a sqlite DSN names a private in-memory database.
func SQLiteIsPrivateMemory(dsn string) bool {
	path, params := sqliteDSNParts(dsn)
	return (path == ":memory:" || params["mode"] == "memory") && params["cache"] != "shared"
}

// SQLiteIsPerConnection reports whether every connection to dsn opens its own separate database: private in-memory or anonymous temporary.
func SQLiteIsPerConnection(dsn string) bool {
	path, _ := sqliteDSNParts(dsn)
	return path == "" || SQLiteIsPrivateMemory(dsn)
}

func sqliteIsMemoryOrTemp(dsn string) bool {
	path, params := sqliteDSNParts(dsn)
	return path == "" || path == ":memory:" || params["mode"] == "memory"
}

// sqliteDSNParts splits a path or file: URI into its path and query parameters; the last value of a repeated parameter wins, as in SQLite.
func sqliteDSNParts(dsn string) (string, map[string]string) {
	path, query, _ := strings.Cut(strings.TrimPrefix(dsn, "file:"), "?")
	params := map[string]string{}
	for _, pair := range strings.Split(query, "&") {
		key, value, _ := strings.Cut(pair, "=")
		params[key] = value
	}
	return path, params
}

// ConnectionString validates the URL options and returns the DSN with sqlite options applied; pool options are left to the caller.
func (s Spec) ConnectionString() (string, error) {
	opts := MapOptions(s.Options)
	for _, name := range PoolOptionNames {
		if _, _, err := opts.Int(name); err != nil {
			return "", err
		}
	}
	if s.Driver != SQLite {
		return s.DSN, nil
	}
	return SQLiteDSN(s.DSN, opts)
}
