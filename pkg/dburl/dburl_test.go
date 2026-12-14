package dburl

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
)

// cases pins the database URL format accepted by db.connect and the migrate CLI.
var cases = []struct {
	name    string
	raw     string
	driver  string
	dsn     string
	options map[string]any
	err     string
}{
	{name: "sqlite relative", raw: "sqlite:app.db", driver: SQLite, dsn: "app.db"},
	{name: "sqlite slashes relative", raw: "sqlite://data/app.db", driver: SQLite, dsn: "data/app.db"},
	{name: "sqlite absolute", raw: "sqlite:///var/lib/app.db", driver: SQLite, dsn: "/var/lib/app.db"},
	{name: "sqlite four slashes", raw: "sqlite:////tmp/app.db", driver: SQLite, dsn: "/tmp/app.db"},
	{name: "sqlite many slashes", raw: "sqlite://///tmp/app.db", driver: SQLite, dsn: "/tmp/app.db"},
	{name: "sqlite slashes stay relative", raw: "sqlite://tmp/app.db?wal=1", driver: SQLite, dsn: "tmp/app.db", options: map[string]any{"wal": true}},
	{name: "sqlite literal name characters", raw: "sqlite:/tmp/my app#1%41.db", driver: SQLite, dsn: "/tmp/my app#1%41.db"},
	{name: "sqlite memory", raw: "sqlite::memory:", driver: SQLite, dsn: ":memory:"},
	{name: "sqlite slashes memory", raw: "sqlite://:memory:", driver: SQLite, dsn: ":memory:"},
	{
		name: "sqlite options", raw: "sqlite:app.db?busyTimeoutMs=250&wal=false&synchronous=full&foreignKeys=1&cacheSizeKb=2048&mmapSizeMb=64&tempStoreMemory=true&txLock=immediate&maxOpenConns=4",
		driver: SQLite, dsn: "app.db",
		options: map[string]any{"busyTimeoutMs": int64(250), "wal": false, "synchronous": "full", "foreignKeys": true, "cacheSizeKb": int64(2048), "mmapSizeMb": int64(64), "tempStoreMemory": true, "txLock": "immediate", "maxOpenConns": int64(4)},
	},
	{name: "sqlite unknown option", raw: "sqlite:app.db?_pragma=foreign_keys(1)", err: `unknown sqlite database URL option "_pragma"`},
	{name: "sqlite empty path", raw: "sqlite:", err: "needs a file path"},
	{name: "sqlite empty path with query", raw: "sqlite://?wal=true", err: "needs a file path"},
	{name: "postgres", raw: "postgres://app:secret@db.example:5432/shop", driver: Postgres, dsn: "postgres://app:secret@db.example:5432/shop"},
	{name: "postgresql scheme", raw: "postgresql://app@localhost/shop", driver: Postgres, dsn: "postgresql://app@localhost/shop"},
	{
		name: "postgres params kept and pool stripped", raw: "postgres://app:secret@localhost/shop?sslmode=require&maxOpenConns=10&application_name=web&connMaxLifetimeMs=60000",
		driver: Postgres, dsn: "postgres://app:secret@localhost/shop?sslmode=require&application_name=web",
		options: map[string]any{"maxOpenConns": int64(10), "connMaxLifetimeMs": int64(60000)},
	},
	{name: "postgres only pool params", raw: "postgres://localhost/shop?maxIdleConns=2", driver: Postgres, dsn: "postgres://localhost/shop", options: map[string]any{"maxIdleConns": int64(2)}},
	{name: "mysql", raw: "mysql://app:secret@db.example:3306/shop", driver: MySQL, dsn: "app:secret@tcp(db.example:3306)/shop?parseTime=true"},
	{name: "mysql decodes credentials", raw: "mysql://app%40corp:p%40ss%3Aw%2Frd@localhost/shop", driver: MySQL, dsn: "app@corp:p@ss:w/rd@tcp(localhost)/shop?parseTime=true"},
	{name: "mysql no credentials", raw: "mysql://localhost:3307/shop", driver: MySQL, dsn: "tcp(localhost:3307)/shop?parseTime=true"},
	{name: "mysql user only", raw: "mysql://root@localhost/shop", driver: MySQL, dsn: "root@tcp(localhost)/shop?parseTime=true"},
	{name: "mysql database name stays one value", raw: "mysql://root@localhost/shop%3FallowAllFiles=true", driver: MySQL, dsn: "root@tcp(localhost)/shop%3FallowAllFiles=true?parseTime=true"},
	{
		name: "mysql params", raw: "mysql://app:secret@localhost/shop?charset=utf8mb4&maxOpenConns=5&loc=Europe%2FLondon",
		driver: MySQL, dsn: "app:secret@tcp(localhost)/shop?charset=utf8mb4&loc=Europe%2FLondon&parseTime=true",
		options: map[string]any{"maxOpenConns": int64(5)},
	},
	{name: "mysql explicit parseTime", raw: "mysql://localhost/shop?parseTime=false", driver: MySQL, dsn: "tcp(localhost)/shop?parseTime=false"},
	{name: "unsupported scheme", raw: "ftp://u:secret@host/db", err: `unsupported database URL scheme "ftp"`},
	{name: "no scheme", raw: "app.db", err: "must start with sqlite:"},
	{name: "postgres single colon", raw: "postgres:shop", err: `unsupported database URL scheme "postgres"`},
	{name: "malformed port", raw: "postgres://app:secret@localhost:abc/shop", err: "malformed database URL (invalid host or port)"},
	{name: "malformed escape", raw: "mysql://app:se%zzcret@localhost/shop", err: "malformed database URL (invalid percent-escape)"},
	{name: "postgres password with ?", raw: "postgres://app:se?cret@db/shop", err: "malformed database URL (invalid host or port)"},
	{name: "postgres password digits then ?", raw: "postgres://app:123?secret@db/shop", err: "malformed database URL (invalid host or port)"},
	{name: "postgres password with /", raw: "postgres://app:se/cret@db/shop", err: "malformed database URL (invalid host or port)"},
	{name: "postgres password with #", raw: "postgres://app:se#cret@db/shop", err: "malformed database URL (invalid host or port)"},
	{name: "postgres password without host", raw: "postgres://app:secret", err: "malformed database URL (invalid host or port)"},
	{name: "postgres password with @", raw: "postgres://app:se@cret@db/shop", driver: Postgres, dsn: "postgres://app:se@cret@db/shop"},
	{name: "postgres password with :", raw: "postgres://app:se:cret@db/shop", driver: Postgres, dsn: "postgres://app:se:cret@db/shop"},
	{name: "postgres query password", raw: "postgres://db/shop?password=secret&sslmode=require", driver: Postgres, dsn: "postgres://db/shop?password=secret&sslmode=require"},
	{name: "mysql password with ?", raw: "mysql://app:se?cret@db/shop", err: "malformed database URL (invalid host or port)"},
	{name: "mysql password with /", raw: "mysql://app:se/cret@db/shop", err: "malformed database URL (invalid host or port)"},
	{name: "mysql password with #", raw: "mysql://app:se#cret@db/shop", err: "malformed database URL (invalid host or port)"},
	{name: "mysql password with @", raw: "mysql://app:se@cret@db/shop", driver: MySQL, dsn: "app:se@cret@tcp(db)/shop?parseTime=true"},
	{name: "mysql password with :", raw: "mysql://app:se:cret@db/shop", driver: MySQL, dsn: "app:se:cret@tcp(db)/shop?parseTime=true"},
	{name: "bad int option", raw: "postgres://localhost/shop?maxOpenConns=many", err: `database URL option maxOpenConns must be an integer, got "many"`},
	{name: "bad bool option", raw: "sqlite:app.db?wal=yes", err: `database URL option wal must be true or false, got "yes"`},
	{name: "duplicate option", raw: "sqlite:app.db?wal=true&wal=false", err: "database URL option wal is given more than once"},
}

func TestParseCases(t *testing.T) {
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec, err := Parse(tc.raw)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("Parse(%q) error = %v, want containing %q", tc.raw, err, tc.err)
				}
				if strings.Contains(err.Error(), "cret") || strings.Contains(err.Error(), "se%zz") {
					t.Fatalf("Parse(%q) error leaks the password: %v", tc.raw, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%q) error: %v", tc.raw, err)
			}
			want := tc.options
			if want == nil {
				want = map[string]any{}
			}
			if spec.Driver != tc.driver || spec.DSN != tc.dsn || !reflect.DeepEqual(spec.Options, want) {
				t.Fatalf("Parse(%q) = %+v, want driver %q dsn %q options %v", tc.raw, spec, tc.driver, tc.dsn, want)
			}
			if !HasScheme(tc.raw) {
				t.Fatalf("HasScheme(%q) = false for a parsed URL", tc.raw)
			}
		})
	}
}

func TestSQLDriverName(t *testing.T) {
	for driver, want := range map[string]string{SQLite: "sqlite", Postgres: "pgx", MySQL: "mysql"} {
		if got := SQLDriverName(driver); got != want {
			t.Fatalf("SQLDriverName(%q) = %q, want %q", driver, got, want)
		}
	}
}

func TestRedact(t *testing.T) {
	for raw, want := range map[string]string{
		"postgres://app:secret@localhost/shop":             "postgres://app:xxxxx@localhost/shop",
		"postgres://app@localhost/shop":                    "postgres://app@localhost/shop",
		"mysql://app:p@ss@localhost/shop":                  "mysql://app:xxxxx@localhost/shop",
		"postgres://localhost/shop?user=a&password=secret": "postgres://localhost/shop?user=a&password=xxxxx",
		"postgres://localhost:5432/shop?email=a@b":         "postgres://localhost:5432/shop?email=a@b",
		"sqlite:app.db":                                "sqlite:app.db",
		"postgres://app:se?cret@db/shop":               "postgres://app:xxxxx@db/shop",
		"postgres://app:123?secret@db/shop":            "postgres://app:xxxxx@db/shop",
		"postgres://app:se/cret@db/shop":               "postgres://app:xxxxx@db/shop",
		"postgres://app:a/b?c@db/shop":                 "postgres://app:xxxxx@db/shop",
		"postgres://app:se#cret@db/shop":               "postgres://app:xxxxx@db/shop",
		"postgres://app:se@cret@db/shop":               "postgres://app:xxxxx@db/shop",
		"postgres://app:se:cret@db/shop":               "postgres://app:xxxxx@db/shop",
		"mysql://app:se?cret@db/shop?x=1":              "mysql://app:xxxxx@db/shop?x=1",
		"postgres://app:secret@db/shop?email=a@b":      "postgres://app:xxxxx@db/shop?email=a@b",
		"postgres://app:secret":                        "postgres://app:xxxxx",
		"postgres://app:se/cret":                       "postgres://app:xxxxx",
		"postgres://[::1]/shop":                        "postgres://[::1]/shop",
		"postgres://app:secret@[::1]:5432/shop":        "postgres://app:xxxxx@[::1]:5432/shop",
		"postgres://db/shop?Pass%77ord=secret&a=1":     "postgres://db/shop?Pass%77ord=xxxxx&a=1",
		"postgres://db/shop?password=":                 "postgres://db/shop?password=xxxxx",
		"sqlite:app.db?password=secret&_fk=1":          "sqlite:app.db?password=xxxxx&_fk=1",
		"host=db user=app password=secret dbname=shop": "xxxxx",
		"app:secret@tcp(db:3306)/shop":                 "xxxxx@tcp(db:3306)/shop",
		"":                                             "",
	} {
		if got := Redact(raw); got != want {
			t.Fatalf("Redact(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestDriverAcceptsDSN(t *testing.T) {
	for _, tc := range cases {
		if tc.err != "" {
			continue
		}
		spec, err := Parse(tc.raw)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.raw, err)
		}
		switch spec.Driver {
		case MySQL:
			if _, err := mysql.ParseDSN(spec.DSN); err != nil {
				t.Fatalf("mysql rejects %q from %q: %v", spec.DSN, tc.raw, err)
			}
		case Postgres:
			if _, err := pgx.ParseConfig(spec.DSN); err != nil {
				t.Fatalf("pgx rejects %q from %q: %v", spec.DSN, tc.raw, err)
			}
		}
	}
	cfg, err := mysql.ParseDSN(mustParse(t, "mysql://app%40corp:p%40ss%3Aw%2Frd@db:3306/shop?loc=Europe%2FLondon").DSN)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.User != "app@corp" || cfg.Passwd != "p@ss:w/rd" || cfg.Addr != "db:3306" || cfg.DBName != "shop" || !cfg.ParseTime || cfg.Loc.String() != "Europe/London" {
		t.Fatalf("mysql config = %+v", cfg)
	}
}

func mustParse(t *testing.T, raw string) Spec {
	t.Helper()
	spec, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestScrubErrorMasksEveryPasswordSpelling(t *testing.T) {
	for _, tc := range []struct{ dsn, message string }{
		{"postgres://app:s3cret@db/shop", "cannot parse `postgres://app:s3cret@db/shop`: bad"},
		{"postgres://app:s3%3Fcret@db/shop", "cannot parse: user app password s3?cret"},
		{"postgres://db/shop?password=s3cret&sslmode=bogus", "cannot parse `postgres://db/shop?password=s3cret&sslmode=bogus`: sslmode is invalid"},
		{"host=db user=app password='s3 cret' dbname=shop", "cannot parse `host=db password='s3 cret'`"},
		{"host=db user=app password=s3cret dbname=shop", "password=s3cret rejected"},
		{`host='db' password='it\'s3 a\\b' dbname='shop'`, `auth failed for password it's3 a\b`},
		{`host='db' password='\'s3edge\'' dbname='shop'`, `auth failed for password 's3edge'`},
		{"app:s3cret@tcp(db:3306)/shop?parseTime=true", "dial app:s3cret@tcp(db:3306)"},
		{"app:s3@cret@tcp(db:3306)/shop", "access denied for s3@cret"},
	} {
		err := ScrubError(errors.New(tc.message), tc.dsn)
		if strings.Contains(err.Error(), "s3") || !strings.Contains(err.Error(), "xxxxx") {
			t.Fatalf("ScrubError(%q, %q) = %q", tc.message, tc.dsn, err.Error())
		}
	}
	plain := errors.New("connection refused")
	if ScrubError(plain, "postgres://app:s3cret@db/shop") != plain {
		t.Fatal("ScrubError must return an error that quotes no password unchanged")
	}
	wrapped := ScrubError(errors.New("s3cret"), "postgres://app:s3cret@db/shop")
	if !errors.Is(wrapped, errors.Unwrap(wrapped)) {
		t.Fatal("ScrubError must keep the original error reachable")
	}
}
