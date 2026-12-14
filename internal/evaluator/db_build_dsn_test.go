package evaluator

import (
	"testing"

	"geblang/internal/runtime"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
)

func dsnOptions(entries map[string]runtime.Value) runtime.Dict {
	dict := map[string]runtime.DictEntry{}
	for key, value := range entries {
		putDict(dict, key, value)
	}
	return runtime.DictFromEntries(dict, nil)
}

func TestDBBuildDSN_PostgresValuesCannotAddKeywords(t *testing.T) {
	// Arrange
	options := dsnOptions(map[string]runtime.Value{
		"host":     runtime.String{Value: "db.internal"},
		"user":     runtime.String{Value: "app"},
		"password": runtime.String{Value: `it's a\b host=127.0.0.1 port=1`},
		"database": runtime.String{Value: "shop floor"},
	})

	// Act
	dsn, err := dbBuildDSN("postgres", options)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := pgconn.ParseConfig(dsn)

	// Assert
	if err != nil {
		t.Fatalf("ParseConfig(%q): %v", dsn, err)
	}
	if cfg.Host != "db.internal" || cfg.Port != 5432 {
		t.Fatalf("host = %s:%d, want db.internal:5432", cfg.Host, cfg.Port)
	}
	if cfg.Password != `it's a\b host=127.0.0.1 port=1` || cfg.Database != "shop floor" {
		t.Fatalf("password = %q, database = %q", cfg.Password, cfg.Database)
	}
}

func TestDBBuildDSN_PostgresDefaultsToPreferTLS(t *testing.T) {
	// Arrange
	options := dsnOptions(map[string]runtime.Value{"host": runtime.String{Value: "db.internal"}})

	// Act
	dsn, err := dbBuildDSN("postgres", options)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := pgconn.ParseConfig(dsn)

	// Assert
	if err != nil {
		t.Fatalf("ParseConfig(%q): %v", dsn, err)
	}
	if cfg.TLSConfig == nil || len(cfg.Fallbacks) == 0 || cfg.Fallbacks[0].TLSConfig != nil {
		t.Fatalf("want TLS first with a plaintext fallback (sslmode=prefer), got dsn %q", dsn)
	}
}

func TestDBBuildDSN_MySQLDatabaseNameCannotAddParams(t *testing.T) {
	// Arrange
	options := dsnOptions(map[string]runtime.Value{
		"user":     runtime.String{Value: "app"},
		"password": runtime.String{Value: "pa/ss@x"},
		"database": runtime.String{Value: "app?allowAllFiles=true&timeout=bogus"},
		"loc":      runtime.String{Value: "Europe/London"},
	})

	// Act
	dsn, err := dbBuildDSN("mysql", options)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := mysql.ParseDSN(dsn)

	// Assert
	if err != nil {
		t.Fatalf("ParseDSN(%q): %v", dsn, err)
	}
	if cfg.DBName != "app?allowAllFiles=true&timeout=bogus" || cfg.AllowAllFiles {
		t.Fatalf("database = %q, allowAllFiles = %v", cfg.DBName, cfg.AllowAllFiles)
	}
	if cfg.Passwd != "pa/ss@x" || !cfg.ParseTime || cfg.Loc.String() != "Europe/London" {
		t.Fatalf("password = %q, parseTime = %v, loc = %v", cfg.Passwd, cfg.ParseTime, cfg.Loc)
	}
}
