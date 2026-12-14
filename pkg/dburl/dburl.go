// Package dburl parses scheme-prefixed database URLs into Go SQL driver connection settings.
package dburl

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

const (
	SQLite   = "sqlite"
	Postgres = "postgres"
	MySQL    = "mysql"
)

// Spec is a parsed database URL.
type Spec struct {
	// Driver is sqlite, postgres or mysql.
	Driver string
	// DSN is the connection string for the Go SQL driver, with option parameters removed.
	DSN string
	// Options holds recognised option parameters as int64, bool or string values.
	Options map[string]any
}

type optionKind int

const (
	intOption optionKind = iota
	boolOption
	stringOption
)

var poolOptions = map[string]optionKind{
	"maxOpenConns":      intOption,
	"maxIdleConns":      intOption,
	"connMaxLifetimeMs": intOption,
	"connMaxIdleTimeMs": intOption,
}

var sqliteOptions = map[string]optionKind{
	"busyTimeoutMs":   intOption,
	"wal":             boolOption,
	"synchronous":     stringOption,
	"foreignKeys":     boolOption,
	"cacheSizeKb":     intOption,
	"mmapSizeMb":      intOption,
	"tempStoreMemory": boolOption,
	"txLock":          stringOption,
}

// SQLDriverName maps a driver name to the registered Go database/sql driver.
func SQLDriverName(driver string) string {
	if driver == Postgres {
		return "pgx"
	}
	return driver
}

// HasScheme reports whether raw starts with a supported database URL scheme.
func HasScheme(raw string) bool {
	return schemeDriver(raw) != ""
}

func schemeDriver(raw string) string {
	switch {
	case strings.HasPrefix(raw, "sqlite:"):
		return SQLite
	case strings.HasPrefix(raw, "postgres://"), strings.HasPrefix(raw, "postgresql://"):
		return Postgres
	case strings.HasPrefix(raw, "mysql://"):
		return MySQL
	}
	return ""
}

// Parse parses a database URL. Error messages never contain the password.
func Parse(raw string) (Spec, error) {
	switch schemeDriver(raw) {
	case SQLite:
		return parseSQLite(raw)
	case Postgres:
		return parsePostgres(raw)
	case MySQL:
		return parseMySQL(raw)
	}
	scheme, _, found := strings.Cut(raw, ":")
	if !found || scheme == "" || strings.ContainsAny(scheme, "/@?") {
		return Spec{}, errors.New("database URL must start with sqlite:, postgres://, postgresql:// or mysql://")
	}
	return Spec{}, fmt.Errorf("unsupported database URL scheme %q; expected sqlite:, postgres://, postgresql:// or mysql://", scheme)
}

func parseSQLite(raw string) (Spec, error) {
	rest := strings.TrimPrefix(raw, "sqlite:")
	rest = strings.TrimPrefix(rest, "//")
	path, query, _ := strings.Cut(rest, "?")
	if path == "" {
		return Spec{}, errors.New("sqlite database URL needs a file path or :memory:")
	}
	if strings.HasPrefix(path, "//") {
		path = "/" + strings.TrimLeft(path, "/")
	}
	options, kept, err := splitOptions(query, sqliteOptions)
	if err != nil {
		return Spec{}, err
	}
	if len(kept) > 0 {
		key, _, _ := strings.Cut(kept[0], "=")
		return Spec{}, fmt.Errorf("unknown sqlite database URL option %q", queryUnescape(key))
	}
	return Spec{Driver: SQLite, DSN: path, Options: options}, nil
}

func parsePostgres(raw string) (Spec, error) {
	if _, err := parseURL(raw); err != nil {
		return Spec{}, err
	}
	base, query, _ := strings.Cut(raw, "?")
	options, kept, err := splitOptions(query, nil)
	if err != nil {
		return Spec{}, err
	}
	dsn := base
	if len(kept) > 0 {
		dsn += "?" + strings.Join(kept, "&")
	}
	return Spec{Driver: Postgres, DSN: dsn, Options: options}, nil
}

func parseMySQL(raw string) (Spec, error) {
	u, err := parseURL(raw)
	if err != nil {
		return Spec{}, err
	}
	options, kept, err := splitOptions(u.RawQuery, nil)
	if err != nil {
		return Spec{}, err
	}
	auth := ""
	if u.User != nil {
		auth = u.User.Username()
		if password, ok := u.User.Password(); ok {
			auth += ":" + password
		}
		auth += "@"
	}
	hasParseTime := false
	for _, param := range kept {
		if key, _, _ := strings.Cut(param, "="); queryUnescape(key) == "parseTime" {
			hasParseTime = true
		}
	}
	if !hasParseTime {
		kept = append(kept, "parseTime=true")
	}
	dsn := fmt.Sprintf("%stcp(%s)/%s?%s", auth, u.Host, url.PathEscape(strings.TrimPrefix(u.Path, "/")), strings.Join(kept, "&"))
	return Spec{Driver: MySQL, DSN: dsn, Options: options}, nil
}

var errMalformedURL = errors.New("malformed database URL (invalid host or port); percent-encode reserved characters (@ : / ? # %) in the user name and password")

// parseURL reports a malformed URL without quoting it: url.Parse errors can quote a password as the port.
func parseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		var escapeErr url.EscapeError
		if errors.As(err, &escapeErr) {
			return nil, errors.New("malformed database URL (invalid percent-escape); percent-encode reserved characters (@ : / ? # %) in the user name and password")
		}
		return nil, errMalformedURL
	}
	_, rest, _ := strings.Cut(raw, "://")
	if u.User == nil && userinfoEnd(rest) >= 0 {
		return nil, errMalformedURL
	}
	return u, nil
}

// splitOptions lifts known options out of a raw query, keeping the other parameters in order.
func splitOptions(query string, extra map[string]optionKind) (map[string]any, []string, error) {
	options := map[string]any{}
	kept := []string{}
	if query == "" {
		return options, kept, nil
	}
	for _, param := range strings.Split(query, "&") {
		if param == "" {
			continue
		}
		rawKey, rawValue, _ := strings.Cut(param, "=")
		key := queryUnescape(rawKey)
		kind, ok := poolOptions[key]
		if !ok {
			kind, ok = extra[key]
		}
		if !ok {
			kept = append(kept, param)
			continue
		}
		if _, dup := options[key]; dup {
			return nil, nil, fmt.Errorf("database URL option %s is given more than once", key)
		}
		value, err := url.QueryUnescape(rawValue)
		if err != nil {
			return nil, nil, fmt.Errorf("database URL option %s has an invalid escape", key)
		}
		switch kind {
		case intOption:
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, nil, fmt.Errorf("database URL option %s must be an integer, got %q", key, value)
			}
			options[key] = n
		case boolOption:
			switch value {
			case "true", "1":
				options[key] = true
			case "false", "0":
				options[key] = false
			default:
				return nil, nil, fmt.Errorf("database URL option %s must be true or false, got %q", key, value)
			}
		default:
			options[key] = value
		}
	}
	return options, kept, nil
}

func queryUnescape(s string) string {
	if out, err := url.QueryUnescape(s); err == nil {
		return out
	}
	return s
}

// Redact masks the password in a database URL or connection string; text it cannot parse is masked, never echoed.
func Redact(raw string) string {
	scheme, rest, found := strings.Cut(raw, "://")
	if !found {
		return redactBare(raw)
	}
	if at := userinfoEnd(rest); at >= 0 {
		if user, _, hasPassword := strings.Cut(rest[:at], ":"); hasPassword {
			rest = user + ":xxxxx" + rest[at:]
		}
	} else if user, ok := portlessUserinfo(rest); ok {
		return scheme + "://" + user + ":xxxxx"
	}
	return scheme + "://" + redactQuery(rest)
}

// portlessUserinfo reports "user:password" with no "@", where a non-numeric port must be a password.
func portlessUserinfo(rest string) (string, bool) {
	authority := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		authority = rest[:end]
	}
	host, port, found := strings.Cut(authority, ":")
	if !found || strings.HasPrefix(authority, "[") || port == "" || strings.Trim(port, "0123456789") == "" {
		return "", false
	}
	return host, true
}

func redactBare(raw string) string {
	if strings.HasPrefix(raw, "sqlite:") {
		return redactQuery(raw)
	}
	if strings.Contains(strings.ToLower(raw), "password") {
		return "xxxxx"
	}
	if at := strings.LastIndex(raw, "@"); at >= 0 {
		return "xxxxx" + raw[at:]
	}
	return raw
}

func redactQuery(text string) string {
	base, query, hasQuery := strings.Cut(text, "?")
	if !hasQuery {
		return text
	}
	params := strings.Split(query, "&")
	for i, param := range params {
		if key, _, _ := strings.Cut(param, "="); strings.EqualFold(queryUnescape(key), "password") {
			params[i] = key + "=xxxxx"
		}
	}
	return base + "?" + strings.Join(params, "&")
}

var hostPortPath = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^(\[[^\]]*\]|[^:/?#\[\]]*)(:[0-9]*)?(/[^?#]*)?$`) })

// userinfoEnd finds the "@" ending the userinfo after "://"; an "@" in a key=value query parameter is data.
func userinfoEnd(rest string) int {
	for at := strings.LastIndex(rest, "@"); at >= 0; at = strings.LastIndex(rest[:at], "@") {
		q := strings.LastIndex(rest[:at], "?")
		if q < 0 {
			return at
		}
		head := rest[:q]
		if prior := strings.LastIndex(head, "@"); prior >= 0 {
			head = head[prior+1:]
		}
		param := rest[q+1 : at]
		if amp := strings.LastIndex(param, "&"); amp >= 0 {
			param = param[amp+1:]
		}
		if !hostPortPath().MatchString(head) || !strings.Contains(param, "=") {
			return at
		}
	}
	return -1
}

var keywordPassword = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?i)\bpassword\s*=\s*('(?:[^'\\]|\\.)*'|[^\s&]*)`) })

var keywordEscape = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`\\(.)`) })

// Secrets returns the password spellings a connection string may carry, for scrubbing driver errors.
func Secrets(dsn string) []string {
	var out []string
	add := func(secret string) {
		secret = strings.Trim(secret, "'")
		if secret == "" {
			return
		}
		out = append(out, secret)
		if decoded := queryUnescape(secret); decoded != secret {
			out = append(out, decoded)
		}
	}
	rest := dsn
	if _, after, found := strings.Cut(dsn, "://"); found {
		rest = after
	}
	if at := userinfoEnd(rest); at >= 0 {
		if _, password, ok := strings.Cut(rest[:at], ":"); ok {
			add(password)
		}
	}
	for _, match := range keywordPassword().FindAllStringSubmatch(dsn, -1) {
		value := match[1]
		if len(value) >= 2 && strings.HasPrefix(value, "'") && strings.HasSuffix(value, "'") {
			inner := value[1 : len(value)-1]
			for _, secret := range []string{inner, keywordEscape().ReplaceAllString(inner, "$1")} {
				if secret != "" {
					out = append(out, secret)
				}
			}
			continue
		}
		add(value)
	}
	return out
}

type scrubbedError struct {
	message string
	err     error
}

func (e scrubbedError) Error() string { return e.message }
func (e scrubbedError) Unwrap() error { return e.err }

// ScrubError masks any password from dsn that a driver error quotes.
func ScrubError(err error, dsn string) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	for _, secret := range Secrets(dsn) {
		message = strings.ReplaceAll(message, secret, "xxxxx")
	}
	if message == err.Error() {
		return err
	}
	return scrubbedError{message: message, err: err}
}
