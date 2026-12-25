# Geblang standard library

<!-- doctest:strict -->

Part 1 lists every module and the manual page that documents it (all under
`https://geblang.com/docs/stdlib/`). Part 2 gives signature cards for the
modules most programs use. For anything else, read the linked page, or run
`dir(module)` to list the members of the installed version.

Import every module you use (`import io;`, `import async.channel as ch;`).

## Part 1: module catalogue

### Core runtime, files and OS

| Module | Purpose | Page |
|---|---|---|
| `io` | console output, whole-file read/write, directories, copy/move, stat, temp files, file handles | [io](https://geblang.com/docs/stdlib/io.html) |
| `file` | `File` objects (`file.open(path, mode)`) with methods, line iteration and `with` auto-close | [io](https://geblang.com/docs/stdlib/io.html) |
| `sys` | arguments, environment, exit, platform, signals, `sys.appInfo()`, subprocesses | [sys](https://geblang.com/docs/stdlib/sys.html) |
| `proc` | streaming subprocess handles | [proc](https://geblang.com/docs/stdlib/proc.html) |
| `process` | own pid/uid; inspect other processes; `kill`/`signal`/`setuid` behind `--allow-process-control` | [sys](https://geblang.com/docs/stdlib/sys.html) |
| `path`, `pathlib` | join, split, normalise, glob; object-style paths | [path](https://geblang.com/docs/stdlib/path.html) |
| `watch` | filesystem change notifications | [watch](https://geblang.com/docs/stdlib/watch.html) |
| `time` | wall-clock ms, monotonic clocks, `sleep` | [math-datetime](https://geblang.com/docs/stdlib/math-datetime.html) |
| `datetime` | `Instant`, `Duration`, `Zone`, parse/format, calendar arithmetic | [math-datetime](https://geblang.com/docs/stdlib/math-datetime.html) |
| `semver` | `compare`, `satisfies(v, ">=1.50 <2")`, `isValid`; `sys.version()` is the running version | [utilities](https://geblang.com/docs/stdlib/utilities.html) |
| `uuid`, `cron` | UUID generation; cron schedule expressions | [math-datetime](https://geblang.com/docs/stdlib/math-datetime.html) |

### Data formats, text and bytes

| Module | Purpose | Page |
|---|---|---|
| `json`, `yaml`, `toml`, `xml`, `csv`, `msgpack`, `jsonl` | parse / stringify, `parseAs` into typed classes, streaming readers; malformed input throws `ParseError` | [data-formats](https://geblang.com/docs/stdlib/data-formats.html) |
| `serde`, `schema` | format-agnostic serialisation; JSON-Schema-style validation | [data-formats](https://geblang.com/docs/stdlib/data-formats.html), [schema](https://geblang.com/docs/stdlib/data-stores/schema.html) |
| `string`, `strings` | string factories, `StringBuilder`, Unicode-aware helpers | [text](https://geblang.com/docs/stdlib/text.html) |
| `strbuilder` | low-level O(n) string accumulation | [text](https://geblang.com/docs/stdlib/text.html) |
| `re`, `pcre` | RE2 regex (`re.compile` returns a reusable `Pattern`, `re.set` for many patterns); PCRE-style regex | [text](https://geblang.com/docs/stdlib/text.html) |
| `markdown`, `template`, `unicode` | Markdown to HTML; text templates; normalisation | [text](https://geblang.com/docs/stdlib/text.html) |
| `html` | HTML parsing, querying and escaping | [html](https://geblang.com/docs/stdlib/html.html) |
| `bytes`, `encoding`, `binary` | byte helpers; base64/hex/URL encoding; binary packing | [bytes](https://geblang.com/docs/stdlib/bytes.html) |
| `compress`, `archive` | gzip/zlib/etc.; zip and tar archives | [bytes](https://geblang.com/docs/stdlib/bytes.html) |
| `i18n`, `locale` | translations; locale-aware number and date formatting | [localization](https://geblang.com/docs/stdlib/localization.html) |
| `barcode` | barcodes and QR codes | [barcode](https://geblang.com/docs/stdlib/barcode.html) |

### Collections and utilities

| Module | Purpose | Page |
|---|---|---|
| `collections` | `groupBy`, `chunk`, `sortBy`, `maxBy`, lazy `lazyMap`/`lazyFilter` over any list | [collections](https://geblang.com/docs/stdlib/collections.html) |
| `streams`, `seq` | lazy fluent pipelines | [collections](https://geblang.com/docs/stdlib/collections.html) |
| `deque`, `lrucache`, `priorityq` | double-ended queue; LRU cache; priority queue | [collections](https://geblang.com/docs/stdlib/collections.html) |
| `freeze`, `clone` | deep immutability (safe to share across tasks); deep copies | [utilities](https://geblang.com/docs/stdlib/utilities.html) |
| `option`, `result` | explicit absence / failure values | [utilities](https://geblang.com/docs/stdlib/utilities.html) |
| `maps`, `functools`, `random` | dict-like objects; function composition; seeded pseudo-random numbers | [utilities](https://geblang.com/docs/stdlib/utilities.html) |
| `money` | immutable currency amounts, explicit rounding, `split`/`allocate` that keep totals | [money](https://geblang.com/docs/stdlib/money.html) |

### Security and configuration

| Module | Purpose | Page |
|---|---|---|
| `crypt` | hashing, HMAC, AES, bcrypt/argon passwords, JWT (`jwtSign(payload, key, {alg})`, `jwtVerify`), JWK, X.509 | [security](https://geblang.com/docs/stdlib/security.html) |
| `secrets` | random tokens, constant-time compare, `requireEnv(name)` | [security](https://geblang.com/docs/stdlib/security.html) |
| `secureRandom` | provably-fair audited random draws | [security](https://geblang.com/docs/stdlib/security.html) |
| `dotenv` | `.env` files; applying never overwrites variables already set, so load the most specific file first | [env-ext](https://geblang.com/docs/stdlib/env-ext.html) |
| `config` | layered configuration from files and the environment | [config](https://geblang.com/docs/stdlib/data-stores/config.html) |

### Networking, servers and stores

| Module | Purpose | Page |
|---|---|---|
| `http` | HTTP client (`get`, `post`, the `request(url)` builder, clients, streaming) and server (`serve`, `listen`, TLS, limits) | [http-net](https://geblang.com/docs/stdlib/http-net.html) |
| `url`, `net`, `websocket` | URL parsing; TCP/UDP and IP helpers; WebSocket client/server | [http-net](https://geblang.com/docs/stdlib/http-net.html) |
| `web.*` | router, middleware, validation, forms, sessions, SSE, WebSockets | [web-router](https://geblang.com/docs/stdlib/web-router.html) |
| `sockets`, `ssh` | low-level sockets; SSH client | [sockets](https://geblang.com/docs/stdlib/sockets.html), [ssh](https://geblang.com/docs/stdlib/ssh.html) |
| `mailer`, `smtp` | sending mail | [mailer-smtp](https://geblang.com/docs/stdlib/mailer-smtp.html) |
| `db` | SQLite / PostgreSQL / MySQL: portable placeholders, streaming rows, row-to-class mapping, transactions, pools, migrations | [database](https://geblang.com/docs/stdlib/data-stores/database.html) |
| `redis` | Redis client, pub/sub, TLS | [redis](https://geblang.com/docs/stdlib/data-stores/redis.html) |
| `store` | thread-safe key-value state shared by tasks and request handlers | [async](https://geblang.com/docs/stdlib/async.html) |
| `jobs` | durable SQL-backed job queue, workers, scheduling, dead letters | [jobs](https://geblang.com/docs/stdlib/jobs.html) |
| `messaging` | RabbitMQ, Kafka, SQS/SNS, STOMP producers and consumers | [messaging](https://geblang.com/docs/stdlib/messaging.html) |

### Concurrency

| Module | Purpose | Page |
|---|---|---|
| `async` | tasks, `all`/`race`/`timeout`/`cancel`, timers, `async.scope` | [async](https://geblang.com/docs/stdlib/async.html) |
| `async.channel`, `async.sync`, `async.atomic` | typed channels and `select`; locks and wait groups; atomic cells | [async](https://geblang.com/docs/stdlib/async.html) |
| `async.tasks` | bounded parallel `map`/`forEach`, `retry`, `settle`, `any`, `parallel` | [async](https://geblang.com/docs/stdlib/async.html) |
| `async.io`, `async.http`, `async.net`, `async.rate` | non-blocking file, HTTP and network calls; rate limiting | [async-io](https://geblang.com/docs/stdlib/async-io.html) |

### CLI, observability and reflection

| Module | Purpose | Page |
|---|---|---|
| `cli`, `args`, `cli.widgets` | argument parsing and commands, prompts, styling, tables, progress bars | [cli](https://geblang.com/docs/stdlib/cli.html) |
| `log`, `metrics`, `trace`, `profiler` | structured logging; metrics; tracing; timers and profiles | [observability](https://geblang.com/docs/stdlib/observability.html), [logging](https://geblang.com/docs/stdlib/logging.html) |
| `errors` | `wrap`, `is`, `stackTrace`, `frames` | [errors chapter](https://geblang.com/docs/errors.html) |
| `reflect`, `test` | class / function / decorator metadata; the test framework | [reflect-test](https://geblang.com/docs/stdlib/reflect-test.html) |

### Numerics, data and AI

| Module | Purpose | Page |
|---|---|---|
| `math` | trig, logs, rounding, primes, special functions | [math-datetime](https://geblang.com/docs/stdlib/math-datetime.html) |
| `ndarray` | N-dimensional arrays, broadcasting, reductions, linear algebra | [ndarray](https://geblang.com/docs/stdlib/ndarray.html) |
| `dataframe` | columnar frames, expressions, `groupBy().agg()`, joins, pivot, CSV/JSON/SQL IO | [dataframe](https://geblang.com/docs/stdlib/dataframe.html) |
| `stats`, `complex`, `physics`, `geo` | statistics; complex numbers; units and constants; geodesy | [stats](https://geblang.com/docs/stdlib/stats.html), [complex](https://geblang.com/docs/stdlib/complex.html), [physics](https://geblang.com/docs/stdlib/physics.html), [geo](https://geblang.com/docs/stdlib/geo.html) |
| `image` | decode/encode PNG/JPEG/GIF/WebP, resize, crop, rotate | [image](https://geblang.com/docs/stdlib/image.html) |
| `llm` | one client for OpenAI, Azure, Anthropic, Bedrock, Gemini, Vertex: `chat`, `chatStream`, tools, `llm.tools` from functions, `llm.conversation` tool loops, `llm.fake` for tests, embeddings | [llm](https://geblang.com/docs/stdlib/llm.html) |
| `mcp` | Model Context Protocol servers (typed functions as tools, resources, prompts; stdio, Streamable HTTP, bearer auth) and clients (`mcp.connect`, `llmTools()`) | [mcp](https://geblang.com/docs/stdlib/mcp.html) |
| `vecmath`, `vectorstore`, `rag`, `hnsw` | vector maths; vector indexes incl. pgvector; retrieval pipelines | [vectorstore-rag](https://geblang.com/docs/stdlib/vectorstore-rag.html) |
| `transformers`, `onnx` | local model inference, behind `--allow-onnx` | [onnx-transformers](https://geblang.com/docs/stdlib/onnx-transformers.html) |
| `browser` | headless Chrome automation (experimental), behind `--allow-browser` | [browser](https://geblang.com/docs/stdlib/browser.html) |
| `ffi`, `clib.zstd`, `clib.magic`, `clib.curses`, `clib.systemd` | C libraries, behind `--allow-ffi` | [ffi](https://geblang.com/docs/stdlib/ffi.html) |

Privileged operations are denied unless the program is launched with the
matching flag (`--allow-ffi <lib>`, `--allow-process-control`,
`--allow-onnx`, `--allow-browser`) or a built binary's `geblang.yaml` grants
it under `permissions:`. A denied call throws `PermissionError`.

## Part 2: signature cards

### io and file

| Call | Returns |
|---|---|
| `io.println(v)` / `io.print(v)` / `io.stderrPrintln(v)` | `void` |
| `io.readText(path)` / `io.writeText(path, text)` / `io.appendText(path, text)` | `string` / `void` / `void` |
| `io.readBytes(path)` / `io.writeBytes(path, data)` | `bytes` / `void` |
| `io.writeTextAtomic(path, text)` | `void` (temp file + rename) |
| `io.exists(path)`, `io.stat(path)` (`size`, `isDir`, `isFile`, `modUnix`, ...) | `bool`, `dict` |
| `io.mkdir(path, mode)` (with parents), `io.remove(path)` (tree), `io.listDir(path)`, `io.walkDir(path)` | `void`, `void`, `list<string>`, `list<dict>` |
| `io.copy`, `io.copyTree`, `io.move`, `io.rename`, `io.tempFile(pattern)`, `io.tempDir(pattern)` | |
| `io.open(path, mode)` | `io.FileHandle` for `io.readLine(h)`, `io.write(h, s)`, `io.close(h)` |
| `file.open(path, mode)` | `File` with `readAll()`, `readLine()`, `write(s)`, `close()`; works with `with` and `for (line in f)` |

<!-- doctest:run -->
```gb
import io;
import file;

let dir = io.tempDir("demo-*");
let path = dir + "/notes.txt";
io.writeText(path, "alpha\nbeta\n");
io.appendText(path, "gamma\n");
io.println(io.readText(path).trim().split("\n"));
with (f = file.open(path, "r")) {
    for (line in f) {
        io.print("[${line}]");
    }
}
io.println("");
io.println(io.stat(path)["size"]);
io.remove(dir);
io.println(io.exists(dir));
```

```text
["alpha", "beta", "gamma"]
[alpha][beta][gamma]
17
false
```

### json (yaml, toml and xml share the shape)

| Call | Returns |
|---|---|
| `json.parse(text, opts = {})` | `any`; `ParseError` with `line`, `column`, `offset` on bad input |
| `json.tryParse(text)` | `{"ok": bool, "value": any, "error": any}`, never throws |
| `json.parseAs(text, Class)` | a typed instance (nested classes, lists, enums too); `MissingFieldError` when a required field is absent |
| `json.stringify(value, {"indent": 2, "sortKeys": true})` | `string`; dicts keep insertion order, instances write public fields sorted by name (or `__serialize()`) |
| `json.validate(text)`, `json.write(value, stream)` | `bool`, bytes written |

<!-- doctest:run -->
```gb
import io;
import json;

class Address {
    string city;
}

class Customer {
    string name;
    list<string> tags;
    Address address;
    ?string email = null;
}

let c = json.parseAs('{"name": "Ada", "tags": ["vip"], "address": {"city": "Leeds"}}', Customer);
io.println("${c.name} ${c.address.city} ${c.email}");
io.println(json.stringify(c));
io.println(json.stringify({"b": 1, "a": [true, null]}, {"sortKeys": true}));
let r = json.tryParse("{oops");
io.println(r["ok"]);
try {
    json.parseAs('{"name": "Bo"}', Customer);
} catch (MissingFieldError e) {
    io.println(e.class);
}
```

```text
Ada Leeds null
{"address":{"city":"Leeds"},"email":null,"name":"Ada","tags":["vip"]}
{"a":[true,null],"b":1}
false
MissingFieldError
```

### http

Client calls return a `Response`: `status()`, `ok()`, `text()`, `json()`,
`bytes()`, `header(name)`, `headers()`, `url()`. Transport failures throw
`IOError` (`TimeoutError` and `TlsError` are subclasses); a 4xx/5xx reply is
not an exception, so check `ok()`. Default timeout 30 s, body cap 64 MiB.

| Call | Use |
|---|---|
| `http.get(url, headers?)`, `http.post(url, body, headers?)`, `http.postJson(url, value, headers?)` | one-shot requests |
| `http.request(url).withMethod(m).withJson(v).withBearer(t).withQuery(k, v).withTimeout(ms).send()` | immutable fluent builder |
| `http.newClient({"timeoutMs": ..., "headers": {...}})` then `client.request({...})` | reusable client with defaults and retries |
| `http.requestStream(...)` | stream a large response |
| `http.serve(addr, handler, opts?)` | serve until shut down; `http.listen` returns at once |
| `http.response(body, status)`, `http.jsonResponse(value)`, `http.redirect(url)` | handler results |

<!-- doctest:check -->
```gb
import http;
import io;

func fetchUser(int id, string token): ?dict<string, any> {
    let r = http.request("https://api.example.com/users/${id}")
        .withBearer(token)
        .withTimeout(5000)
        .send();
    if (r.status() == 404) {
        return null;
    }
    if (!r.ok()) {
        throw RuntimeError("user lookup failed: ${r.status()}");
    }
    return r.json() as dict<string, any>;
}

func handler(http.Request req): http.Response {
    if (req.path == "/health") {
        return http.jsonResponse({"ok": true});
    }
    return http.response("not found", 404);
}

func main(): void {
    io.println(fetchUser(7, "token"));
    http.serve("127.0.0.1:8080", handler);
}
```

Handlers run concurrently. By default each request changes only its own copy of
module variables, captured values and object fields, discarded when it ends;
`{"shareHandler": true}` in the options shares them. Either way, keep data that
must outlast a request in `store.Store` or a database.

### db

| Call | Returns |
|---|---|
| `db.Connection(driver, dsn)` or `db.connect(url)` | pooled connection; drivers `sqlite`, `postgres`, `mysql` |
| `conn.exec(sql, args...)` | `{"rowsAffected": int, "lastInsertId": int}` |
| `conn.query(sql, args...)` | streaming `Rows`: `for (row in rows)`, `all()`, `first()`, `mapTo(Class)`, `as(Class)`, `close()` |
| `conn.queryOne(sql, args...)` / `conn.queryOne(Class, sql, args...)` | first row (dict or instance) or `null` |
| `conn.begin()` then `tx.exec`, `tx.query`, `tx.commit()`, `tx.rollback()` | transaction |
| `conn.prepare(sql)` | statement with `exec`, `query`, `queryOne`, `close` |
| `conn.migrate([{"id": ..., "sql": ...}])` | applies each migration once |

Placeholders are portable: `?` positional or `:name` with a dict, on every
driver. Columns such as `created_at` map to fields such as `createdAt`. Close a
cursor you stop reading early (`defer rows.close();`).

<!-- doctest:run -->
```gb
import db;
import io;

class Item {
    int id;
    string name;
    int unitPrice;
}

let conn = db.Connection("sqlite", ":memory:");
conn.exec("create table items (id integer primary key, name text, unit_price integer)");
conn.exec("insert into items (name, unit_price) values (?, ?)", "pen", 120);
conn.exec("insert into items (name, unit_price) values (:name, :price)", {
    "name": "ink",
    "price": 450,
});

let tx = conn.begin();
try {
    tx.exec("update items set unit_price = unit_price + 10");
    tx.commit();
} catch (Error e) {
    tx.rollback();
    throw e;
}

for (item in conn.query("select * from items order by id").as(Item)) {
    io.println("${item.name}: ${item.unitPrice}");
}
io.println(conn.queryOne("select count(*) as n from items")["n"]);
io.println(conn.queryOne(Item, "select * from items where id = ?", 99));
```

```text
pen: 130
ink: 460
2
null
```

### datetime and time

| Call | Returns |
|---|---|
| `datetime.Instant()`, `Instant(y, m, d[, h, min, s])` (UTC), `Instant(unixSeconds)`, `Instant("2025-12-25T09:30:00Z")` | immutable `Instant` |
| `i.format(layout)` (strftime `%Y-%m-%d`, presets `iso` `date` `datetime` `http`), `i.formatRFC3339()` | `string` |
| `i.addDays(n)`, `i.addMonths(n)`, `i.add(datetime.Duration(secs))`, `i.diff(other)`, `i.isBefore(o)`, `i.inZone(zone)` (a parts dict) | |
| `datetime.nowUnix()`, `datetime.parse(s[, layout])`, `datetime.format(unix, layout)` | unix seconds API |
| `time.monotonic()` (ms), `time.monotonicNs()` | for measuring durations |

<!-- doctest:run -->
```gb
import io;
import datetime;

let launch = datetime.Instant(2025, 12, 25, 9, 30);
io.println(launch.formatRFC3339());
io.println(launch.format("%a %d %b %Y"));
io.println(launch.addDays(10).format("date"));
io.println(launch.inZone("Asia/Tokyo")["hour"]);    # inZone returns a parts dict
io.println(datetime.Instant("2025-12-26T09:30:00Z").isAfter(launch));
```

```text
2025-12-25T09:30:00Z
Thu 25 Dec 2025
2026-01-04
18
true
```

### async and store

| Call | Use |
|---|---|
| `async.call(fn, ...args)` | call and get the final value; an `async func` runs in the calling task |
| `async.run(callable)`; calling an `async func` | start a task (a `Task<T>`) |
| `await t`, `async.all(tasks)`, `async.race(tasks)`, `async.timeout(t, ms)`, `async.cancel(t)` | combine tasks |
| `await async.sleep(ms)` | pause (un-awaited it does nothing) |
| `ch.Channel<T>(buffer)`: `send`, `recv` (null once closed and drained), `close`, `for (v in c)` | message passing |
| `async.tasks`: `map(items, fn, {"concurrency": n})`, `forEach`, `retry(fn, {"attempts": n})`, `settle`, `any`, `parallel` | higher-level helpers |
| `store.Store()`: `get`, `set`, `has`, `delete`, `incr`, `getOrSet`, `update`, `compareAndSet` | shared state across tasks and requests |

<!-- doctest:run -->
```gb
import io;
import async;
import store;

let hits = store.Store();
let tasks = [];
for (i in 1..4) {
    let n = i;
    tasks.push(async.run(func(): int {
        hits.incr("calls");
        return n * n;
    }));
}
io.println(await async.all(tasks));
io.println(hits.get("calls"));
```

```text
[1, 4, 9, 16]
4
```

### re

| Call | Returns |
|---|---|
| `re.test(p, s)`, `re.find(p, s)`, `re.findAll(p, s)` | `bool`, `?string`, `list<string>` |
| `re.match(p, s)` | `?dict` with the match and its groups |
| `re.replace(p, replacement, s)` (`$1`, `${name}`), `re.split(p, s)` | `string`, `list<string>` |
| `re.compile(p)` | `Pattern` with the same methods minus the pattern argument |

Patterns use the RE2 syntax (no backreferences). Prefer single-quoted
patterns so backslashes stay literal.

<!-- doctest:run -->
```gb
import io;
import re;

let date = re.compile('(\d{4})-(\d{2})-(\d{2})');
io.println(date.test("due 2026-12-11"));
io.println(date.replace("$3/$2/$1", "2026-12-11"));
io.println(re.findAll('[a-z]+\d', "a1 b22 c3"));
io.println(re.split('\s*,\s*', "a , b,c"));
```

```text
true
11/12/2026
["a1", "b2", "c3"]
["a", "b", "c"]
```

### sys

| Call | Returns |
|---|---|
| `sys.args()` | `list<string>`, the script's arguments |
| `sys.getenv(name)` | `?string`; `secrets.requireEnv(name)` throws when unset |
| `sys.setenv(name, value)`, `sys.unsetenv(name)` | `void` |
| `sys.exit(code)` | ends the program (deferred calls and `finally` blocks run) |
| `sys.platform()`, `sys.arch()`, `sys.cpuCount()`, `sys.appInfo()` | runtime facts |
| `sys.run(cmd, args)` / `sys.runWithOptions({...})` | run a subprocess; a result dict with its output and exit code |

<!-- doctest:run -->
```gb
import io;
import sys;

sys.setenv("DEMO_MODE", "on");
io.println(sys.getenv("DEMO_MODE"));
sys.unsetenv("DEMO_MODE");
io.println(sys.getenv("DEMO_MODE") ?? "unset");
io.println(sys.args().length() >= 0);
```

```text
on
unset
true
```
