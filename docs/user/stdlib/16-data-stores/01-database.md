# Database

Import `db` for SQL connections, queries, transactions, prepared statements,
pool configuration, stats, and migrations.

Supported database drivers:

| Driver | Geblang name | Notes |
|--------|--------------|-------|
| SQLite | `"sqlite"` | File-backed or in-memory SQLite databases |
| PostgreSQL | `"postgres"` (or `"postgresql"`) | PostgreSQL server databases |
| MySQL / MariaDB | `"mysql"` | MySQL-compatible server databases |

Use the class API (`db.Connection`) for application code. It is the portable DB
wrapper: use `?` positional placeholders or `:name` named placeholders across
SQLite, PostgreSQL, MySQL, and MariaDB. Geblang rewrites the query for the
selected driver and binds parameters in the correct order.

The low-level functional API (`db.open`, `db.query`, `db.exec`, and friends)
remains available for adapter code that wants raw handles. It is intentionally
closer to the underlying driver and should not be the default for application
code. `db.open`, `db.begin` and `db.prepare` return opaque
`db.ConnectionHandle`, `db.TransactionHandle` and `db.StatementHandle` values;
a number is never accepted in their place.

| You want to | See |
|---|---|
| Open a database | [Connecting](#connecting) |
| Put values into a query safely | [Query parameters](#query-parameters) |
| Turn rows into objects of your class | [Mapping rows to classes](#mapping-rows-to-classes) |
| Make several changes succeed or fail together | [Transactions](#transactions-and-statements) |
| Read a large result without loading it all | [Rows](#rows) |
| Create and change tables over time | [Migrations](#migrations) |
| Set how many connections are open | [Pool sizing](#pool-sizing-and-concurrency) |
| Look up a method | [`db.Connection`](#dbconnection) |

## Connecting

`db.Connection(driver, connectionString)` opens a connection pool using a driver
name and connection string (`db.connect` is the same call):

```gb
let sqlite = db.Connection("sqlite", "/tmp/app.sqlite");
let memory = db.Connection("sqlite", ":memory:");

let pgUrl = db.Connection(
    "postgres",
    "postgres://app:secret@localhost:5432/app?sslmode=disable"
);

let pgKv = db.Connection(
    "postgres",
    "host=localhost port=5432 user=app password=secret dbname=app sslmode=disable"
);

let mysql = db.Connection(
    "mysql",
    "app:secret@tcp(127.0.0.1:3306)/app?parseTime=true"
);

let mysqlSocket = db.Connection(
    "mysql",
    "app:secret@unix(/var/run/mysqld/mysqld.sock)/app?parseTime=true"
);
```

### Database URLs

`db.connect(url)` and `db.Connection(url)` take a single database URL; the
scheme selects the driver:

| URL form | Driver |
|----------|--------|
| `sqlite:PATH`, `sqlite://PATH` | SQLite file, relative to the working directory |
| `sqlite:///ABSOLUTE/PATH` | SQLite file at an absolute path |
| `sqlite::memory:` | Private in-memory SQLite database |
| `postgres://...`, `postgresql://...` | PostgreSQL, passed to the driver as a URL |
| `mysql://user:pass@host:port/db?params` | MySQL, converted to `user:pass@tcp(host:port)/db?params` |

```gb
let local = db.connect("sqlite:data/app.sqlite");
let memory = db.connect("sqlite::memory:");
let pg = db.connect("postgresql://app:secret@localhost:5432/app?sslmode=disable");
let my = db.connect("mysql://app:secret@127.0.0.1:3306/app?charset=utf8mb4");
```

Query parameters carry connection options:

- The pool options `maxOpenConns`, `maxIdleConns`, `connMaxLifetimeMs` and
  `connMaxIdleTimeMs` are accepted by every scheme and removed before the URL
  reaches the driver.
- A `sqlite:` URL accepts the SQLite tuning options described below
  (`busyTimeoutMs`, `wal`, `synchronous`, `foreignKeys`, `cacheSizeKb`,
  `mmapSizeMb`, `tempStoreMemory`, `txLock`); booleans are `true`/`false` or
  `1`/`0`. Any other parameter on a `sqlite:` URL is an error.
- Other PostgreSQL parameters (`sslmode`, `application_name`, ...) pass to the
  driver unchanged. Other MySQL parameters pass through too, and `parseTime=true`
  is added unless the URL sets `parseTime`. Percent-encoded MySQL user names and
  passwords are decoded.

The options dict takes a URL under `url`, alongside pool or SQLite options. A
dict key wins over the same option in the URL query, so code can override a URL
read from the environment:

```gb
let pool = db.Connection({
    "url": "sqlite:data/app.sqlite?foreignKeys=true&maxOpenConns=8",
    "maxOpenConns": 4,
});
```

With a URL scheme the `driver` key is optional; if it is given it must name the
same driver (`postgresql` is accepted as an alias of `postgres` everywhere).
A `url` value without one of these schemes is still passed to the driver as a
raw connection string and needs `driver`, and `dsn` / `connectionString` always
mean a raw connection string; combining one of them with a scheme URL is an
error. An unsupported scheme, a malformed URL or an invalid option value raises
`ValueError`. Percent-encode `@ : / ? # %` in a URL user name or password
(`p%3Fss` for `p?ss`): a password with an unescaped `?`, `/` or `#` makes the
URL malformed, and the error then names the problem without quoting the URL.
No connection error repeats a password: one a driver error would quote, from
the URL or a raw connection string, is replaced with `xxxxx`.

The options-dict form accepts pool tuning alongside the driver and DSN, applied
at connect time: `maxOpenConns`, `maxIdleConns`, `connMaxLifetimeMs`,
`connMaxIdleTimeMs`. Setting `maxOpenConns` without `maxIdleConns` keeps the
idle pool the same size; with no pool options the idle pool defaults to 8
connections. Size `maxOpenConns` to what the database can serve, not to the
number of concurrent callers; see
[Pool sizing and concurrency](#pool-sizing-and-concurrency):

```gb
let pool = db.Connection({
    "driver": "postgres",
    "dsn": pgUrl,
    "maxOpenConns": 16,
});
```

Parameterized queries use native prepared statements on all three drivers:
PostgreSQL binds parameters over the extended protocol (pgx caches the
server-side statements), MySQL uses the binary protocol's prepare/execute
pair, and SQLite binds through its prepared-statement C API. Parameter
values are never interpolated into SQL text.

A SQLite path names the file literally: spaces, `#` and `%` are part of the
name, and a path starting with `//` is the absolute path with one leading slash.
A `?` starts driver parameters, and a DSN starting with `file:` is passed to
SQLite as a URI unchanged.

A file-backed SQLite database gets server-friendly defaults on every pooled
connection: WAL journal mode, `synchronous(NORMAL)`, and a five-second
`busy_timeout` (so concurrent access waits instead of failing with
`database is locked`). In-memory and temporary databases (see
[In-memory SQLite](#in-memory-sqlite)), and any DSN that already carries a
`_pragma` or `busy_timeout` parameter, do not get these defaults.

The options-dict form accepts tuning keys that map to per-connection pragmas
applied at connect time, on every connection the pool opens:

| Option | Pragma | Purpose |
|--------|--------|---------|
| `wal: true` | `journal_mode(WAL)` | Write-ahead logging: concurrent readers with one writer. |
| `synchronous: "NORMAL"` | `synchronous(NORMAL)` | Sync level (`OFF` / `NORMAL` / `FULL` / `EXTRA`); `NORMAL` is the safe, fast pairing with WAL. |
| `foreignKeys: true` | `foreign_keys(ON)` | Enforce foreign-key constraints. |
| `busyTimeoutMs: N` | `busy_timeout(N)` | Override the default five-second busy timeout. |
| `cacheSizeKb: N` | `cache_size(-N)` | Page-cache size in KiB. |
| `mmapSizeMb: N` | `mmap_size(N MiB)` | Memory-mapped I/O size. |
| `tempStoreMemory: true` | `temp_store(MEMORY)` | Keep temp tables and indices in memory. |
| `txLock: "immediate"` | `BEGIN IMMEDIATE` | How `begin()` starts a transaction: `"deferred"` (SQLite's default), `"immediate"` or `"exclusive"`. |

`txLock: "immediate"` makes each transaction take the write lock when it
begins, waiting up to the busy timeout for another writer to finish. With the
default deferred mode a transaction that reads and then writes takes the lock
only at its first write; under WAL, if another connection committed in
between, that write fails at once with `database is locked` and the busy
timeout does not help. Use `"immediate"` for read-then-write transactions when
more than one connection or process writes to the database.

A file database already uses WAL and `synchronous(NORMAL)` by default; these
options tune or override that (for example `wal: false`, or
`synchronous: "FULL"`). In-memory and temporary databases honour
`foreignKeys`, `txLock`, `cacheSizeKb` and `tempStoreMemory` exactly as a file
does, and ignore the options that only concern a file; see
[In-memory SQLite](#in-memory-sqlite). Run `connection.optimize()`
(`PRAGMA optimize`) periodically, or before closing a long-lived connection, to
let SQLite refresh its query-planner statistics.

```gb
let conn = db.Connection({
    "driver": "sqlite",
    "dsn": "/var/lib/app/app.sqlite",
    "wal": true,
    "synchronous": "NORMAL",
    "foreignKeys": true,
});
conn.optimize();
```

A private in-memory database (`:memory:`) is distinct per connection, so its
pool is pinned to a single connection; concurrent access shares one database
rather than each connection seeing a separate empty one. Use a shared cache
(`file::memory:?cache=shared`) or a file path if you need a larger pool. See
[In-memory SQLite](#in-memory-sqlite) for the pool options this overrides.

The repository includes runnable examples:

- `examples/sqlite.gb` uses a local SQLite file and runs without external
  services.
- `examples/database_objects.gb` demonstrates the class API, option-dictionary
  connections, named placeholders, positional-list binding, transactions,
  prepared statements, streaming rows, and pool stats with SQLite.
- `examples/postgres_db.gb` reads `GEBLANG_POSTGRES_DSN` and skips cleanly when
  it is not set. Example DSN:
  `postgres://app:secret@localhost:5432/app?sslmode=disable`.
- `examples/mysql_db.gb` reads `GEBLANG_MYSQL_DSN` and skips cleanly when it is
  not set. Example DSN:
  `app:secret@tcp(127.0.0.1:3306)/app?parseTime=true`.

You can also pass an options dictionary and let Geblang build the connection
string:

```gb
let sqlite = db.Connection({
    "driver": "sqlite",
    "path": "/tmp/app.sqlite",
});

let postgres = db.Connection({
    "driver": "postgres",
    "host": "localhost",
    "port": 5432,
    "database": "app",
    "user": "app",
    "password": "secret",
    "sslmode": "disable",
});

let mysql = db.Connection({
    "driver": "mysql",
    "host": "127.0.0.1",
    "port": 3306,
    "database": "app",
    "user": "app",
    "password": "secret",
    "parseTime": true,
});
```

SQLite options support `path`, `file`, `database`, `dbname`, or `"memory": true`.
PostgreSQL options support `host`, `port`, `database`/`dbname`, `user`,
`password`, and `sslmode`. MySQL/MariaDB options support `host`, `port`,
`database`/`dbname`, `user`, `password`, `socket`, `parseTime`, `charset`, and
`loc`.

Each option is passed to the driver as one value, so a password or database
name may contain spaces, quotes, `/`, `?` or `=` without changing other
connection settings. PostgreSQL `sslmode` defaults to `prefer`, the same as a
`postgres://` URL: TLS when the server offers it, plaintext otherwise. Set
`"sslmode": "verify-full"` to require TLS with a verified certificate.

## Query Parameters

The class API accepts varargs, a positional list, or a named dictionary:

```gb
conn.exec("insert into users (name, email) values (?, ?)", "Ada", "ada@example.com");

conn.exec(
    "insert into users (name, email) values (?, ?)",
    ["Grace", "grace@example.com"]
);

conn.exec(
    "insert into users (name, email) values (:name, :email)",
    {"name": "Linus", "email": "linus@example.com"}
);

let rows = conn.query(
    "select id, email from users where name = :name",
    {"name": "Ada"}
);
```

Prepared statements use the same binding rules:

```gb
let stmt = conn.prepare("select id from users where email = :email");
let rows = stmt.query({"email": "ada@example.com"});
defer rows.close();
stmt.close();
```

With SQLite, a query that the program runs again with exactly the same SQL text is
prepared once and reused, outside transactions. Pass changing values as parameters
to benefit: SQL with the values written into it is a different text each time.
Changes to the tables are always seen.

With MySQL, a query with parameters outside `prepare` takes two trips to the server: one
to prepare it and one to run it. `interpolateParams=true` in the connection URL makes it
one trip; the driver then writes the escaped parameters into the SQL itself:

```gb
let my = db.connect("mysql://app:secret@127.0.0.1:3306/app?interpolateParams=true");
```

Columns read from tables have the same types either way. A value made from a parameter
alone, such as `select :n + 1`, may come back as another number type.

Named placeholders are written as `:name`, where `name` starts with a letter or
underscore and then contains letters, digits, or underscores. Placeholders inside
quoted strings or SQL comments are ignored by the binder, following each
database's own syntax:

- PostgreSQL `::` casts are left alone (`select :id::int` binds `id`), as are
  dollar-quoted strings (`$$ ... $$`, `$tag$ ... $tag$`) and native `$1`
  parameters. A `$` that continues an identifier (`a$b$`) or opens no closing
  tag starts no dollar quote. Backslash escapes apply only inside `E'...'`
  strings, where `E` stands alone rather than ending a word such as `else`.
- MySQL `#` comments are skipped, and backslash escapes apply inside quoted
  strings but not inside backtick identifiers.
- SQLite and standard PostgreSQL strings have no backslash escapes, so
  `'C:\'` is a complete string.

A `?` is always a positional placeholder. To send a literal `?`, write `??`:
the binder replaces it with a single `?` and does not count it as a
parameter. This is how to use PostgreSQL's JSONB operators `?`, `?|` and
`?&`:

```gb
let rows = conn.query(
    "select id from documents where body ?? :key or tags ??| array[:a, :b]",
    {"key": "title", "a": "draft", "b": "review"}
);
```

Inside a quoted string, a comment or a dollar-quoted string, `??` is left as
written, like any other text there. SQLite and MySQL treat a bare `?` as a
parameter themselves, so `??` is only useful with PostgreSQL.

With PostgreSQL, a list parameter binds as an array, so one placeholder can
carry a set of values:

```gb
let rows = conn.query("select id from users where id = any(:ids)", {"ids": [3, 5, 8]});
let tagged = conn.query("select id from documents where tags ??| :keys", {
    "keys": ["draft", "review"],
});
```

Every element must have the same kind: all ints, all strings, all floats,
all decimals or all bools (decimals are sent as their exact text, which
PostgreSQL converts for a `numeric` column). Nested lists and mixed kinds
raise an error. A single list argument still means "the positional
parameters", so a positional array is written as a list inside that list:
`conn.query("... = any(?)", [[3, 5, 8]])`. MySQL and SQLite have no array
type; a list parameter there raises an error, and the query needs one
placeholder per element (`IN (?, ?, ?)`).

## Column Values

Each row is a dict from column name to value. Its keys follow the order of the
result columns, so `row.keys()` matches `rows.columns()` and the `SELECT`
list, on every query path (connection, transaction, prepared statement, eager
or streaming) and every driver. When two result columns share a name (for
example `select a.id, b.id ...` without aliases), the row has one key in the
first column's position holding the last column's value; alias the columns to
keep both. Values are converted from the column's declared type, the same way
on every driver unless noted:

| Column type | Geblang value |
|-------------|---------------|
| integers | `int`, exact at any size |
| `numeric`, `decimal` | `decimal` (PostgreSQL, MySQL). SQLite stores these with numeric affinity, so they arrive as stored, usually `float` or `int` |
| `real`, `float`, `double` | `float` |
| `boolean` | `bool` on PostgreSQL and SQLite. MySQL stores `BOOLEAN` as `TINYINT(1)`, which its driver reports as an ordinary integer, so MySQL booleans arrive as `int` `0`/`1`; compare with `== 1` |
| `date`, `datetime`, `timestamp`, `timestamptz` | `datetime.Instant`, keeping fractional seconds. A `date` is midnight UTC; a timestamp without a zone is read as UTC |
| `bytea`, `blob`, `binary`, `varbinary` | `bytes` |
| text types, and types without a mapping (`json`, `uuid`, arrays, `time`, `interval`) | `string` |
| `NULL` | `null` |

A value that does not fit its column's type, such as MySQL's zero date
`0000-00-00`, keeps the text the driver returned.

Parameters convert the other way: a `datetime.Instant` binds as a timestamp,
so a value read from one query can be passed straight to another. A `decimal`
binds as its exact decimal text (`0.123456789012345678` keeps every digit). A
decimal with no finite decimal form, such as `1 / 3`, is rounded to 20
fractional digits.

<!-- doctest:run -->
```gb
import db;
import io;
import datetime;

let conn = db.connect("sqlite", ":memory:");
conn.exec("create table events (name text, at datetime, done boolean)");
conn.exec(
    "insert into events values (?, ?, ?)",
    "launch",
    datetime.Instant("2026-01-31T10:20:30.5Z"),
    true
);
let row = conn.query("select * from events").toList()[0];
io.println(row["at"]);
io.println([typeof(row["at"]), row["done"]]);
```

```text
2026-01-31T10:20:30.5Z
[datetime.Instant, true]
```

## Mapping rows to classes

Rows can be mapped onto instances of a class instead of being read as dicts:

| Call | Returns |
|------|---------|
| `rows.mapTo(Class)` | `list` of instances, one per remaining row; the cursor is drained like `all()` |
| `rows.as(Class)` | A `db.Rows` view of the same cursor whose `row()`, `first()`, `get(i)`, `all()` and `for-in` yield instances |
| `conn.queryOne(Class, sql, args...)` | The first row as an instance, or `null` when there is none |

`Transaction` and `Statement` have the same `queryOne(Class, ...)` form, and
their `query()` results have `as` and `mapTo`. The class can be declared in
another module, and inherited fields are mapped too.

<!-- doctest:run -->
```gb
import db;
import io;
import datetime;

enum Status: string {
    Active = "active",
    Closed = "closed"
}

class Address {
    string city;
}

class User {
    int id;
    @Column("full_name")
    string name;
    ?string email;
    Status status;
    datetime.Instant createdAt;
    Address address;
    int logins = 0;
}

let conn = db.Connection("sqlite", ":memory:");
conn.exec(
    "create table users (id integer, full_name text, email text, status text, created_at text, address text)"
);
conn.exec(
    "insert into users values (?, ?, ?, ?, ?, ?)",
    1,
    "Ada",
    null,
    "active",
    "2026-01-31 10:20:30",
    "{\"city\": \"London\"}"
);

for (user in conn.query("select * from users").as(User)) {
    io.println([user.name, user.email, user.status, user.address.city, user.logins]);
}
let ada = conn.queryOne(User, "select * from users where id = ?", 1) as User;
io.println(ada.createdAt);
io.println(conn.queryOne(User, "select * from users where id = ?", 2));
```

```text
["Ada", null, Status.Active, "London", 0]
2026-01-31T10:20:30Z
null
```

### Matching columns to fields

Each field takes its value from the first of these columns that the result
has:

1. The column named by a `@Column("name")` decorator on the field. With the
   decorator, no other name is tried. `@Column` is metadata only, so it needs
   no definition.
2. A column with the field's exact name (`createdAt`).
3. The field name in snake_case (`createdAt` reads `created_at`, `userID`
   reads `user_id`).

Columns that match no field are ignored. When no column matches a field that
is neither nullable nor given a default, the call throws `ValueError` naming
the class, the field and the column names it tried, even when the result has
no rows:

```text
db: cannot map rows to User: field name has no column (expected "full_name")
```

A nullable field with no column is `null`, and a field with a default keeps
its default.

### Converting values

Column values are converted to each field's declared type:

| Field type | Accepted column values |
|------------|------------------------|
| `int` | Integers, whole-number decimals and floats, integer text |
| `float` | Numbers and numeric text |
| `decimal` | Decimals, integers, floats (by their shortest decimal form) and decimal text, kept exact |
| `bool` | Booleans, the integers `0` and `1`, and the text `true`, `false`, `t`, `f`, `1`, `0` |
| `string` | Text, UTF-8 bytes, integers and decimals |
| `bytes` | Bytes and text |
| `datetime.Instant` | Driver timestamps, ISO-8601 text (`2026-01-31T10:20:30Z`, `2026-01-31 10:20:30`, `2026-01-31`, read as UTC without a zone), and Unix seconds as an integer or integer text |
| Backed enum | The variant's backing value |
| Plain enum | The variant's name |
| `list<T>`, `set<T>` (a JSON array), `dict<K, V>`, `T[]`, a class | JSON text, decoded and then converted like `json.parseAs`, so nested classes, lists of classes and numeric element types are built too |
| `any`, or no type | The value unchanged |

A `NULL` column gives `null` for a nullable field. For any other field, a
`NULL` or a value that cannot be converted throws `TypeError` naming the
column and the field:

```text
db: cannot map column "status" to User.status: cannot convert string "bogus" to Status
```

A mapping error closes the cursor. To keep every digit of a SQLite decimal,
store it as text; SQLite returns a `numeric` column as a float.

### How instances are built

Instances are built the same way as `json.parseAs`. The converted values,
keyed by field name, go to the class's static `__deserialize` factory when it
has one. Otherwise a class with no constructor is created with its field
defaults and then has each mapped field assigned. A class with a constructor
has its first constructor called, with each parameter taking the mapped value
of the field with the same name. Only the constructor's required parameters
need a column: a parameter with a default, or a variadic one, uses its
default when the result has no column for it, and fields the constructor
does not take are never required.

```gb
class Reading {
    int sensor;
    int scale;

    func Reading(int sensor, int scale = 10) {
        this.sensor = sensor;
        this.scale = scale;
    }
}

Reading r = conn.queryOne(Reading, "select 4 as sensor") as Reading;
io.println(r.scale); # 10
```

Field metadata is read once per class and reused, so mapping is safe from
concurrent tasks and request handlers.

## `db.Connection`

`db.Connection(driver, connectionString)` or `db.Connection(options)` opens a
SQL connection pool and returns a connection object.

| Method | Returns | Description |
|--------|---------|-------------|
| `exec(sql, args...)` | `dict` | Execute a statement; returns `rowsAffected` and `lastInsertId` |
| `query(sql, args...)` | `db.Rows` | Run a query and return a streaming cursor |
| `queryOne(sql, args...)` | `dict|null` | Run a query and return its first row, or `null`; the cursor is closed before it returns (1.44.0) |
| `queryOne(Class, sql, args...)` | `Class|null` | Like `queryOne`, with the row mapped onto `Class` (see [Mapping rows to classes](#mapping-rows-to-classes)) |
| `driver()` | `string` | Normalized driver name: `sqlite`, `postgres` or `mysql`; no credentials or connection URL |
| `begin(timeoutMs?, opts?)` | `db.Transaction` | Start a transaction with an optional lifetime deadline; a `null` timeout means none, so `begin(opts: {...})` sets only the isolation level |
| `execWithTimeout(timeoutMs, sql, args...)` | `dict` | Execute with a deadline, including pool wait |
| `queryWithTimeout(timeoutMs, sql, args...)` | `db.Rows` | Query with a deadline, including pool wait and streaming |
| `prepare(sql)` | `db.Statement` | Prepare a reusable statement |
| `configure(options)` | `void` | Set pool options such as `maxOpenConns`, `maxIdleConns`, `connMaxLifetimeMs`, `connMaxIdleTimeMs` |
| `stats()` | `dict` | Return pool statistics |
| `optimize()` | `void` | Run `PRAGMA optimize` (SQLite maintenance) |
| `migrate(migrations)` | `dict` | Apply idempotent migrations |
| `close()` | `void` | Close the connection pool |

<!-- doctest:run -->
```gb
import io;
import db;

let conn = db.Connection({
    "driver": "sqlite",
    "path": ":memory:",
});
defer conn.close();

conn.exec("create table if not exists users (id text, name text)");
conn.exec(
    "insert into users (id, name) values (:id, :name)",
    {"id": "1", "name": "Ada"}
);

let rows = conn.query("select name from users where id = :id", {"id": "1"});
defer rows.close();

while (rows.next()) {
    let row = rows.row();
    io.println(row["name"]);
}
```

```text
Ada
```

Use a file path such as `/var/lib/app/app.sqlite` in place of `:memory:` for a
database that outlives the process.

### Deadlines and pool contention

Timeouts are positive integer milliseconds. Existing `exec`, `query`, and
`begin()` calls retain their existing behavior. Timed operations use the SQL
driver's context cancellation and do not automatically inherit HTTP request
cancellation. Pool acquisition waits stop at the deadline; an executing driver
may take longer to return. In particular, SQLite lock waits can outlast the
context deadline until `busyTimeoutMs` expires or the lock is released. Set an
appropriate SQLite `busyTimeoutMs` as well as an operation timeout.

`begin(250)` applies one deadline to acquiring a pooled connection and the
entire transaction. Expiry automatically rolls back the transaction and later
`commit()` fails. It is not an acquisition-only timeout. Choose a budget that
covers all transaction work and always commit or roll back promptly.

`queryWithTimeout(250, sql, args...)` keeps its deadline through cursor reading.
Loop over the call directly, close the returned `Rows`, or exhaust it with `all()`
to release resources promptly. Partial reads can fail when the deadline expires.

`stats()` exposes `waitCount` and `waitDurationMs`: cumulative pool acquisition
waits and their total duration since pool creation. Compare deltas between
samples to observe contention. They include cancelled waits and do not measure
SQL execution time or database lock waits. `inUse`, `idle`, and
`maxOpenConnections` describe the pool at the sample time.

## Pool sizing and concurrency

A `db.Connection` is a pool, and it is safe to share between tasks, threads and
server handlers. Open one per database per process at startup and pass it to
the code that needs it. Opening a connection per request or per task pays the
connect and authentication cost every time and defeats the pool.

### What holds a connection

Each operation borrows a connection from the pool and returns it when it is
done. The pool runs out when connections are held longer than the work needs,
so it helps to know when each one is returned:

| Operation | Connection returned |
|-----------|---------------------|
| `exec`, `execWithTimeout` | When the statement finishes |
| `queryOne` | Before it returns |
| `query(...).all()`, or `first()` / `get(i)` / `isEmpty()` on an unstepped cursor | Before it returns |
| `for (row in conn.query(...))` | When the loop ends, early or not (1.59.0) |
| A cursor kept elsewhere, stepped with `next()` or `for-in` | When the cursor is exhausted or closed |
| `begin()` | When the transaction commits or rolls back (or its deadline expires) |
| `prepare()` | Per execution; the statement itself holds no connection between calls |

Two patterns hold more than one connection at once. A loop over a streaming
cursor that runs another query per row holds the cursor's connection and
borrows a second for each inner query. A query made through the pool while
the same task has a transaction open also uses a second connection, and it does
not see the transaction's uncommitted writes. With `maxOpenConns` set to 1 an
untimed inner query in the cursor pattern waits forever, because the only
connection is held by the outer operation. Read the outer result with `all()`
first.

An untimed call through the pool that could only get a connection from a
transaction its own task holds throws `RuntimeError` instead of waiting. That is the case
when every connection the pool may open (`maxOpenConns`, and always 1 for a
private `:memory:` SQLite database) is held by an open transaction the calling
task began, and none of those transactions has a deadline:

```gb
let conn = db.connect("sqlite::memory:");
let tx = conn.begin();
conn.queryOne("select 1");  # RuntimeError: db.Connection.queryOne would wait forever: ...
tx.queryOne("select 1");    # works: the query runs on the transaction
```

A call that another task can unblock, by committing or rolling back its own
transaction, still waits for it, and a timed call (`execWithTimeout`,
`queryWithTimeout`, `begin(timeoutMs)`) still waits until its deadline and
throws `TimeoutError`. Each server request, connection or signal callback counts
as a task of its own here, together with the stream or WebSocket callback it
returns, so requests wait for each other's transactions. The check looks only at
the calling task's own transactions: a task that queries through the pool while the task awaiting it
(with `await` or `async.all`) holds the only connection still waits forever.
Pass the transaction to the child task, or commit before awaiting it.

### Defaults

| Setting | Default |
|---------|---------|
| `maxOpenConns` | Unlimited |
| `maxIdleConns` | 8, or equal to `maxOpenConns` when only that is set |
| `connMaxLifetimeMs` | None: connections are reused until they fail |
| `connMaxIdleTimeMs` | None |

An unlimited pool opens a new connection whenever every existing one is busy.
Under a traffic spike that can mean hundreds of connections, which exhausts the
server's connection limit or slows every query down. Production code should
always set `maxOpenConns`.

### In-memory SQLite

A private in-memory SQLite database, and an anonymous temporary one (an empty
DSN), exists only inside its one connection: closing that connection discards
the data. Its pool therefore always holds exactly one connection open for the
pool's lifetime. `maxOpenConns`, `maxIdleConns`, `connMaxLifetimeMs` and
`connMaxIdleTimeMs` are accepted but ignored for these databases, whether they
are passed when opening the connection or later to `configure()`, and
`stats()` reports `maxOpenConnections` as 1.

These DSNs are private: `:memory:`, `file::memory:`, `file:NAME?mode=memory`,
`NAME?mode=memory`, the same with `cache=private`, and the `sqlite::memory:`
and `sqlite://:memory:` URLs. A shared-cache in-memory database
(`file::memory:?cache=shared`, `file:NAME?mode=memory&cache=shared`) and file
databases are visible to every connection, so they keep the pool options.

Every in-memory database (private or shared-cache) and every temporary one
applies `foreignKeys`, `txLock`, `cacheSizeKb` and `tempStoreMemory` on each of
its connections, as a file database does. The file-only options are accepted
and ignored:

| Option | Why it does not apply |
|--------|-----------------------|
| `wal` | An in-memory database always uses the `memory` journal; WAL needs a file. |
| `synchronous` | Nothing is written to disk, so there is nothing to sync. |
| `mmapSizeMb` | There is no database file to map. |
| `busyTimeoutMs` | A private database has one connection and is never busy; shared-cache conflicts fail at once with `database table is locked`, which the busy timeout does not wait for. |

`cacheSizeKb` has no effect on an in-memory database, whose pages all live in
memory, but limits the page cache of a temporary one.

### Choosing `maxOpenConns`

The pool limit protects the database, so size it from the database side:

1. Start from the server's connection limit (PostgreSQL's `max_connections`
   defaults to 100; MySQL's `max_connections` to 151) minus connections reserved
   for administration, migrations and other clients.
2. Divide by the number of processes that each open their own pool: every app
   instance, worker process and scheduled job runner counts. Two app replicas
   and two worker processes with `maxOpenConns: 20` can open 80 connections.
3. Prefer a smaller pool. A database executes only as many queries in parallel
   as it has cores and disk bandwidth for; connections beyond that queue inside
   the database instead of in the pool, with more memory per connection. A few
   connections per database core is a common starting point.
4. Measure under load and adjust (see [Reading contention](#reading-contention)).

Leave `maxIdleConns` unset so it matches `maxOpenConns`. A smaller idle pool
closes connections after every burst and reopens them on the next. Set it lower
only when idle connections cost something, such as a per-connection licence or
a shared server with a tight connection limit.

Set `connMaxLifetimeMs` (for example 30 minutes) when connections pass through
a load balancer, proxy or failover endpoint that drops long-lived connections,
or when credentials rotate. `connMaxIdleTimeMs` closes connections that stay
unused for that long, which shrinks the pool after a spike.

```gb
let conn = db.Connection({
    "driver": "postgres",
    "dsn": dsn,
    "maxOpenConns": 16,
    "connMaxLifetimeMs": 1800000,
    "connMaxIdleTimeMs": 300000,
});
```

### When callers outnumber connections

A caller that finds every connection busy waits in the pool until one is
returned. An untimed operation waits as long as it takes. A timed operation
(`execWithTimeout`, `queryWithTimeout`, `begin(timeoutMs)`) counts the wait
against its deadline and throws `TimeoutError` when the deadline passes:

```gb
try {
    let rows = conn.queryWithTimeout(250, "select * from orders where id = ?", id).all();
} catch (TimeoutError e) {
    # pool or database too busy: fail this request instead of piling up
}
```

A server that accepts more concurrent requests than the pool has connections is
normal: requests that do not touch the database, and requests between queries,
need no connection. Bound the server's concurrency as well, so that a spike
cannot queue an unbounded number of requests behind the pool. The HTTP server's
`maxConcurrent`, `queueSize` and `onOverload` options do this
([Concurrency limits](../14c-http-server.md#concurrency-limits)). A practical
arrangement is:

- `maxOpenConns` sized for the database, as above.
- Server `maxConcurrent` sized for memory, usually several times
  `maxOpenConns`.
- Deadlines on database calls shorter than the client's own timeout, so a
  request that cannot get a connection fails quickly with a clear error.

Keep connection hold times short: use `queryOne` for single rows, close
cursors kept in variables on early exits, keep transactions to the statements that must be
atomic, and make network calls (HTTP, mail, message brokers) before the
transaction starts or after it ends.

### Reading contention

Sample `conn.stats()` periodically and compare `waitCount` and
`waitDurationMs` between samples:

| Observation | Meaning |
|-------------|---------|
| Waits rise, `inUse` equals `maxOpenConnections`, database has spare CPU | Pool too small, or connections held too long |
| Waits rise and the database is saturated | Pool too large for the database; lower it and bound concurrency upstream |
| `openConnections` swings up and down with `maxIdleClosed` rising | Idle pool smaller than the working set |
| No waits | The pool is not the bottleneck |

### SQLite

SQLite runs in-process, so there is no server connection limit, but it allows
only one writer at a time. A larger pool lets more reads run in parallel; it
does not speed up writes. Writers queue on the database lock for up to
`busyTimeoutMs`, not in the pool, so set `busyTimeoutMs` together with your
operation deadlines and use `txLock: "immediate"` for transactions that read
and then write. A private `:memory:` database always uses a single connection.

## Transactions And Statements

`db.Transaction` has `exec`, `query`, `queryOne`, `commit`, and `rollback`.
Transaction queries use the same portable placeholder rules as `Connection`,
and `queryOne` takes an optional leading class like `Connection.queryOne`.

```gb
let tx = conn.begin();
try {
    tx.exec(
        "insert into users (id, name) values (:id, :name)",
        {"id": "2", "name": "Grace"}
    );
    tx.commit();
} catch (Error e) {
    tx.rollback();
    throw e;
}
```

`db.Statement` has `exec`, `query`, `queryOne`, and `close`. A statement
remembers the named placeholder order from `prepare`, so later calls can pass a
dictionary. `stmt.queryOne(args...)` returns the first row or `null`, and
`stmt.queryOne(Class, args...)` maps it onto `Class`.

```gb
let stmt = conn.prepare("select name from users where id = :id");
let result = stmt.query({"id": "2"});
defer result.close();
stmt.close();
```

## Rows

`Connection.query`, `Transaction.query`, and `Statement.query` return `db.Rows`.
Rows are streaming cursors: a `next()`/`row()` loop (or a `for-in` loop) holds
one row at a time regardless of result-set size, so scanning millions of rows
stays at constant memory on every driver (SQLite, PostgreSQL, MySQL).
Exhausting a cursor closes it. Use `defer rows.close()` for a cursor you keep in
a variable when the function may return before the last row.

Cursors are iterable directly (1.19.0):

```gb
for (row in conn.query("select id, name from users")) {
    io.println(row["name"]);
}
```

A loop written directly over a query call closes the cursor however the loop
ends: after the last row, or early through `break`, `return` or an error (1.59.0).
This covers `query` and `queryWithTimeout` called on a `db.Connection`,
`db.Transaction` or `db.Statement`, with or without `.as(Class)`, and
comprehensions as well as `for` loops.

Any other cursor stays open when a loop over it ends early, so reading can go on
after the loop. Close it yourself. That includes a cursor in a variable, field or
collection, and one returned by your own function or method, or by a method of a
class that extends `db.Connection`:

```gb
let rows = conn.query("select id, name from users order by id");
defer rows.close();
for (row in rows) {
    break;
}
rows.next();
io.println(rows.row()["name"]);    # the second user
```

The random-access methods (`all()`, `first()`, `get(i)`, `length()`,
`isEmpty()`, `toList()`) start caching rows from the moment they are first
called. Mixing styles is allowed and has remaining-rows semantics: rows
already consumed by `next()` before the first random-access call are not
replayed - `rows.next(); rows.all()` returns everything after the first row.

On a cursor that has not been stepped with `next()` or `for-in`, `first()`,
`get(i)`, and `isEmpty()` read the whole result into the cache, which closes
the cursor and returns its connection to the pool (1.44.0). A single-row lookup
such as `conn.query(sql, id).first()` therefore never holds a connection open.
Use `conn.queryOne(sql, args...)` when only one row is wanted, or add a `LIMIT`,
so a large result is not buffered. Once a cursor is being stepped, these methods
read only as far as they need and the cursor stays open until it is exhausted
or closed.

The functional API (`db.query`, `db.txQuery`, and `db.stmtQuery`) keeps returning
an eager `list<dict>` for code that expects materialized result sets. As of
1.19.0 the functional helpers also accept `Connection`/`Transaction`/`Statement`
objects (not just raw handles) and normalize `?` placeholders per driver,
exactly like the class API.

| Method | Returns | Description |
|--------|---------|-------------|
| `next()` | `bool` | Advance to the next row |
| `row()` | `dict|null` | Current row after `next()`, or `null` before/after iteration |
| `columns()` | `list<string>` | Column names for the result set |
| `close()` | `void` | Close the cursor |
| `all()` | `list<dict>` | Drain the cursor and return the cached and remaining rows |
| `length()` | `int` | Drain the cursor and return the number of rows |
| `isEmpty()` | `bool` | Whether the result set is empty; drains an unstepped cursor |
| `first()` | `dict|null` | First row or `null`; drains an unstepped cursor |
| `get(index)` | `dict|null` | Row by zero-based index; drains an unstepped cursor, otherwise reads until that index |
| `toList()` | `list<dict>` | Alias for `all()` |
| `as(Class)` | `db.Rows` | A view of the same cursor that yields `Class` instances (see [Mapping rows to classes](#mapping-rows-to-classes)) |
| `mapTo(Class)` | `list` | Drain the cursor and return the remaining rows as `Class` instances |

```gb
let rows = conn.query("select id, name from users order by id");
defer rows.close();

io.println(rows.columns());

while (rows.next()) {
    let row = rows.row();
    io.println((row["id"] as string) + ": " + row["name"]);
}
```

### Migrations

`conn.migrate(migrations)` takes a list of `{"id": string, "sql": string}`
dicts. It creates a `geblang_migrations` table if needed, runs the SQL of each
migration whose `id` is not yet recorded, and records it. All migrations run in
one transaction, so a failing statement applies none of them. The result lists
the ids it ran and the ids it skipped:

```gb
import io;
import db;

let conn = db.Connection("sqlite", ":memory:");
defer conn.close();

let migrations = [
    {"id": "001-users", "sql": "create table users (id text, name text)"},
    {"id": "002-email", "sql": "alter table users add column email text"},
];
io.println(conn.migrate(migrations));
io.println(conn.migrate(migrations));
```

The first call prints `{"applied": ["001-users", "002-email"], "skipped": []}`;
the second applies nothing and lists both ids as skipped. Keep each `sql` to one
statement, and never change a migration once it has been applied: add a new one.

## Low-Level Functions

Use these when writing adapters or working with raw handles:

| Function | Description |
|----------|-------------|
| `open(driver, connectionString)` | Open a raw database handle |
| `driver(conn)` | `sqlite`, `postgres` or `mysql` for a raw handle or a `Connection` |
| `exec(handle, sql, args...)` | Execute SQL using driver-native placeholders |
| `query(handle, sql, args...)` | Return an eager `list<dict>` |
| `begin(handle)` | Start a raw transaction handle |
| `txExec(tx, sql, args...)` | Execute inside a transaction |
| `txQuery(tx, sql, args...)` | Eager transaction query |
| `commit(tx)` / `rollback(tx)` | Finish a transaction |
| `prepare(handle, sql)` | Prepare a raw statement handle |
| `stmtExec(stmt, args...)` | Execute a prepared statement |
| `stmtQuery(stmt, args...)` | Eager prepared-statement query |
| `stmtClose(stmt)` | Close a prepared statement |
| `configure(handle, options)` | Configure pool limits |
| `stats(handle)` | Return pool stats |
| `migrate(handle, migrations)` | Apply idempotent migrations |
| `close(handle)` | Close the database handle |

### Transaction isolation

`conn.begin(5000, {"isolation": "readCommitted"})` sets isolation for that
transaction without changing connection-pool or session defaults. Options accept
`default`, `readCommitted`, `repeatableRead` and `serializable`; the SQL driver
may reject unsupported levels. Existing `begin()` and `begin(timeoutMs)` retain
their behavior. Supply a positive lifetime timeout when passing options.
