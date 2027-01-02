package evaluator

import (
	"context"
	"database/sql"
	"hash/maphash"
	"strings"
	"sync"
)

const (
	maxKeptStatements = 64
	maxKeptSQLLength  = 8 << 10
	recentSQLSlots    = 256
)

// dbPool is a connection pool that keeps the SQLite statements run more than once outside a transaction.
type dbPool struct {
	*sql.DB
	statements *keptStatements
}

func newDBPool(db *sql.DB, driverName string) *dbPool {
	pool := &dbPool{DB: db}
	if driverName == "sqlite" {
		pool.statements = &keptStatements{db: db, kept: map[string]*keptStatement{}, seed: maphash.MakeSeed()}
	}
	return pool
}

func (p *dbPool) Query(query string, args ...any) (*sql.Rows, error) {
	return p.QueryContext(context.Background(), query, args...)
}

func (p *dbPool) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	kept, err := p.statements.take(ctx, query)
	if err != nil {
		return nil, err
	}
	if kept != nil {
		defer p.statements.release(kept)
		return kept.stmt.QueryContext(ctx, args...)
	}
	return p.DB.QueryContext(ctx, query, args...)
}

func (p *dbPool) Exec(query string, args ...any) (sql.Result, error) {
	return p.ExecContext(context.Background(), query, args...)
}

func (p *dbPool) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	kept, err := p.statements.take(ctx, query)
	if err != nil {
		return nil, err
	}
	if kept != nil {
		defer p.statements.release(kept)
		return kept.stmt.ExecContext(ctx, args...)
	}
	return p.DB.ExecContext(ctx, query, args...)
}

// keptStatements is keyed by the whole SQL text, so a statement only ever serves the SQL it was prepared from.
type keptStatements struct {
	db     *sql.DB
	seed   maphash.Seed
	mu     sync.Mutex
	kept   map[string]*keptStatement
	recent [recentSQLSlots]uint64
	clock  uint64
}

type keptStatement struct {
	stmt  *sql.Stmt
	users int
	used  uint64
}

// take returns the statement prepared from exactly this SQL, or nil when it should run unprepared.
func (k *keptStatements) take(ctx context.Context, query string) (*keptStatement, error) {
	if k == nil || len(query) > maxKeptSQLLength || !keepableSQL(query) {
		return nil, nil
	}
	if kept := k.find(query); kept != nil {
		return kept, nil
	}
	if !k.seenBefore(query) {
		return nil, nil
	}
	stmt, err := k.db.PrepareContext(ctx, query)
	if err != nil {
		// Running it unprepared would wait for a locked database a second time.
		return nil, err
	}
	kept, unused := k.keep(query, stmt)
	if unused != nil {
		_ = unused.Close()
	}
	return kept, nil
}

func (k *keptStatements) find(query string) *keptStatement {
	k.mu.Lock()
	defer k.mu.Unlock()
	kept := k.kept[query]
	if kept != nil {
		k.use(kept)
	}
	return kept
}

func (k *keptStatements) use(kept *keptStatement) {
	k.clock++
	kept.used = k.clock
	kept.users++
}

// seenBefore records the SQL by hash; a collision only means preparing one use early.
func (k *keptStatements) seenBefore(query string) bool {
	hash := maphash.String(k.seed, query) | 1
	k.mu.Lock()
	defer k.mu.Unlock()
	slot := &k.recent[(hash>>1)%recentSQLSlots]
	seen := *slot == hash
	*slot = hash
	return seen
}

// keep stores stmt and returns the statement to use, with one the caller must close: a duplicate or the least recently used.
func (k *keptStatements) keep(query string, stmt *sql.Stmt) (kept *keptStatement, unused *sql.Stmt) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if kept = k.kept[query]; kept != nil {
		k.use(kept)
		return kept, stmt
	}
	if len(k.kept) >= maxKeptStatements {
		oldest := ""
		for text, other := range k.kept {
			if other.users == 0 && (oldest == "" || other.used < k.kept[oldest].used) {
				oldest = text
			}
		}
		if oldest == "" {
			return nil, stmt
		}
		unused = k.kept[oldest].stmt
		delete(k.kept, oldest)
	}
	kept = &keptStatement{stmt: stmt}
	k.kept[query] = kept
	k.use(kept)
	return kept, unused
}

func (k *keptStatements) release(kept *keptStatement) {
	k.mu.Lock()
	kept.users--
	k.mu.Unlock()
}

// keepableSQL leaves out statements such as PRAGMA, some of which act while they are prepared.
func keepableSQL(query string) bool {
	query = strings.TrimLeft(query, " \t\r\n")
	end := strings.IndexAny(query, " \t\r\n(")
	if end < 0 || end > len("REPLACE") {
		return false
	}
	switch strings.ToUpper(query[:end]) {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "REPLACE", "WITH":
		return true
	}
	return false
}
