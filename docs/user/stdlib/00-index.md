# Standard library overview

Geblang's standard library is intentionally broad enough for everyday work, but
not designed as a monolithic application framework. It should give you the
building blocks for CLI tools, scripts, APIs, SSR web apps, background jobs,
data processing, integration code, and small framework layers without forcing a
single style of application structure.

The library has two implementation layers:

- Native modules are implemented in Go and are available in normal Geblang
  builds. These cover host integration, runtime-sensitive behavior, networking,
  parsing, database drivers, bytecode/VM parity surfaces, and value classes
  that need native state.
- Source modules are written in Geblang and distributed under `stdlib/`. These
  provide higher-level composition, convenience wrappers, framework-style web
  helpers, and APIs that can evolve in userland.

Both layers are imported the same way. Modules are not injected into the global
namespace, so programs should import the capabilities they use:

```gb
import io;
import json;
import async.io as aio;
import web.http as wh;
import web.router as router;
```

Most modules use typed values for stable concepts and plain dictionaries or
lists at dynamic boundaries such as parsed JSON, request metadata, validation
errors, and driver options. Application code can keep those structures dynamic
or convert them into typed classes when the shape matters.

## Module Families

Use the pages below as the user-facing reference. Each page explains the main
modules in that area, important value types, common calls, and executable-style
examples.

<!-- docsite:nav-groups -->

### Values and text

- [Lists, dicts and sets](08-collections.md): every method of the built-in
  collections.
- [Collection modules](08a-collection-modules.md): counting and grouping helpers,
  queues, caches and lazy sequences.
- [Text, Regex, Markdown, And Templates](09-text.md): strings, regex, markdown
  rendering/parsing, and template helpers.
- [Maths](11-math-datetime.md): rounding, roots, trigonometry, statistics and
  number theory.
- [Dates and times](11a-dates-times.md): instants, durations, time zones, timing
  and cron schedules.
- [UUIDs](11b-uuid.md): making and reading UUIDs and ULIDs.
- [Money](38-money.md): exact currency values, explicit rounding and total-preserving allocation.
- [Localization And Translation](37-localization.md): explicit-locale number,
  currency, and date formatting, collation, and message catalogs.
- [Utility Modules](20-utilities.md): miscellaneous result, option, version
  comparison (`semver`), and helper modules that do not fit one larger category.

### Files and processes

- [I/O And Filesystem](01-io.md): standard streams, text and binary file helpers,
  file handles, directories, and filesystem operations.
- [System, Environment, And Processes](02-sys.md): environment variables,
  process metadata, permissions, temp files, subprocesses, and shell integration.
- [Subprocess Streaming](02a-proc.md): `proc.spawn` with concurrent stdin /
  stdout / stderr streams, signals, and PTY support.
- [Paths](03-path.md): path manipulation and object-oriented path helpers
  (functional `path` plus the class-based `pathlib`).
- [Watch](04-watch.md): filesystem watching.

### Concurrency

- [Async](05-async.md): tasks, `await`, scheduling helpers, and async program
  structure.
- [Async I/O](06-async-io.md): async file, HTTP, stream, socket, and parser
  helpers for event-loop-style programs.

### Data formats and security

- [Data Formats](07-data-formats.md): JSON, YAML, TOML, XML, CSV, serde, and
  stream interfaces.
- [HTML](36-html.md): lenient HTML5 parsing and CSS-selector queries for
  scraping and data extraction.
- [Bytes, Encoding, And Compression](10-bytes.md): bytes, base encodings,
  checksums, hashes, and compression.
- [Cryptography: `crypt`](12-security.md): hashes, passwords, signed tokens,
  keys, certificates and encryption.
- [Secrets and secure random values](12a-secrets-random.md): API keys, session
  tokens, reading secrets and provably fair draws.
- [Zstd Compression](25-clib-zstd.md): fast Zstandard compression and
  decompression via libzstd, with FFI capability gating.
- [File Type and MIME Detection](28-clib-magic.md): content-based file type
  and MIME detection via libmagic, accurate even when extensions are missing.

### Command line and terminal

- [CLI](13-cli.md): command-line arguments, prompts, masked input, terminal
  output, progress UI, and command helpers.
- [Terminal UI](29-clib-curses.md): full-screen terminal UI via libncurses -
  window init, cursor movement, keyboard input, and colour/attribute control.

### Web and networking

- [HTTP client](14-http-net.md): sending requests, reading responses, cookies,
  proxies and parallel requests.
- [HTTP server](14c-http-server.md): serving requests, HTTPS, limits, timeouts
  and static files.
- [WebSocket](14d-websocket.md): two-way connections, as a server or a client.
- [Networks and URLs](14e-net-url.md): TCP and UDP, IP addresses, and reading or
  building addresses.
- [TCP/TLS Sockets](14a-sockets.md): `sockets.dial` / `sockets.serve` for
  stream-protocol-shaped TCP and TLS clients and servers.
- [SSH Client](14b-ssh.md): connect with password / key / agent auth, run
  commands, stream sessions, transfer files via SFTP, and forward ports.
- [Mailer And SMTP](15-mailer-smtp.md): mail messages, MIME parsing,
  attachments, and SMTP delivery.
- [Web Modules](15-web-router.md): request/response wrappers, routing,
  decorators, middleware, sessions, cache/auth/form helpers, SSE, and web
  testing support.
- [Headless Browser](26-browser.md): drive a headless Chrome over the DevTools
  Protocol for functional testing and scripted control - navigate, interact,
  read, screenshot, cookies, request interception (experimental; needs Chrome
  and the `--allow-browser` flag).

### Databases, queues and jobs

- [Data Stores](16-data-stores.md): overview for persistence, cache,
  configuration, and schema validation.
- [Database](16-data-stores/01-database.md): PDO-style database wrapper with SQLite,
  PostgreSQL, and MySQL connection examples.
- [Redis](16-data-stores/02-redis.md): Redis strings, hashes, lists, sets, expiry,
  counters, and connection handling.
- [Config](16-data-stores/03-config.md): layered configuration loading and dotted
  path access.
- [Schema](16-data-stores/04-schema.md): validation primitives and schema helpers.
- [Messaging](21-messaging.md): one queue and topic API across AWS SQS,
  RabbitMQ AMQP, ActiveMQ STOMP, and Kafka.
- [Durable Jobs And Workers](40-jobs.md): SQL-backed background jobs with
  retries and recurring schedules, run by worker processes.

### AI and models

- [LLM](23-llm.md): provider-agnostic client for chat completions, embeddings,
  image analysis, and image generation across OpenAI, Azure OpenAI,
  Anthropic, AWS Bedrock, Google Gemini, and Vertex AI.
- [MCP](41-mcp.md): Model Context Protocol servers (tools, resources and
  prompts over stdio or Streamable HTTP) and clients, including MCP tools in
  `llm` conversations.
- [Vector Search and RAG](24-vectorstore-rag.md): in-memory and SQLite-backed
  vector stores with similarity search, plus retrieval-augmented-generation
  helpers (chunking, indexing, retrieval, prompt-context assembly).
- [Local Models](25-onnx-transformers.md): offline WordPiece tokenization, ONNX
  model inference, and on-device sentence-transformer embeddings (experimental;
  needs ONNX Runtime and the `--allow-onnx` flag).

### Numbers and science

- [ndarray](30-ndarray.md): N-dimensional numeric arrays - elementwise
  arithmetic with broadcasting, zero-copy views, reductions, linear algebra,
  and seeded random generation.
- [dataframe](31-dataframe.md): columnar data frames - typed columns with null
  masks, expression filtering, grouping and joins, and CSV/JSON/SQL IO; numeric
  columns bridge to ndarray.
- [stats](32-stats.md): probability distributions as objects - pdf, cdf, ppf,
  moments, and seeded sampling for 12 distributions (normal, uniform,
  exponential, gamma, beta, chiSquared, studentT, f, lognormal, weibull,
  binomial, poisson) - plus hypothesis tests, confidence intervals, and
  linear regression.
- [physics](33-physics.md): physical constants as zero-argument functions (speed
  of light, gravitational constant, Planck, Boltzmann, Avogadro, and more) and
  `convert` for unit conversion across length, mass, time, and temperature.
- [complex](34-complex.md): complex number type with constructors (`of`,
  `fromPolar`), a full method set (`re`, `im`, `abs`, `arg`, `conj`, `neg`,
  `exp`, `sqrt`, arithmetic), and operator overloads (`+`, `-`, `*`, `/`, `**`,
  unary `-`, `==`).
- [geo](35-geo.md): geodetic calculations on the sphere - great-circle distance
  (Haversine), initial bearing, midpoint, and destination point. Coordinates in
  decimal degrees; distance unit is km by default.

### Images

- [Image](27-image.md): portable native raster-image module (PNG, JPEG, GIF,
  WebP decode; PNG/JPEG/GIF encode); load, create, resize, crop, rotate, draw
  shapes and text, composite, and encode with no system library required.
- [Barcodes and QR Codes](39-barcode.md): QR, Data Matrix, Aztec, PDF417,
  Code 128/39/93, EAN, UPC-A, ITF and Codabar rendered as images.

### Operations and extensions

- [Logging](17a-logging.md): structured logging to stdout, stderr, files,
  streams, syslog, or custom handlers.
- [Observability](17-observability.md): metrics, tracing, and profiling.
- [Reflection And Testing](18-reflect-test.md): runtime metadata, docblocks,
  decorators, function/class/module reflection, and class-based testing.
- [Errors](../08-errors.md#the-errors-module): the `errors` module for
  creating, wrapping, and inspecting errors and stack traces.
- [Environment and Extensions](19-env-ext.md): dotenv, external extension
  processes, extension protocol calls, and binary frame handling.
- [Foreign Function Interface](22-ffi.md): in-process calls into C-ABI shared
  libraries (libtorch, libsqlite, libcurl, ...) with capability gating.
- [systemd Integration](26-clib-systemd.md): sd_notify readiness protocol
  (READY, WATCHDOG, STATUS) and structured journald logging. Linux only.

Generated source API pages are available under the API section of the site. They
are useful for quick exported-signature lookup, but the module reference pages
above are the primary documentation because they include behavior notes and
examples.

## Resource Handles

A native function that opens a resource returns an opaque handle of its own
type. A handle is created only by the runtime: it has no numeric value, cannot
be built from or cast to an `int`, and is accepted only by the functions of
its own kind. Passing anything else throws `TypeError`, for example
`io.read expects io.FileHandle, got int`. Annotate a handle with its type or
use `let`; `typeof` reports the bare name.

| Created by | Type |
|------------|------|
| `io.open` | `io.FileHandle` |
| `db.open`, `db.begin`, `db.prepare` | `db.ConnectionHandle`, `db.TransactionHandle`, `db.StatementHandle` |
| `http.listen` | `http.ServerHandle` |
| `http.stream` handler argument | `http.StreamHandle` |
| `websocket.connect`, `websocket.upgrade` handler argument | `websocket.WebSocketHandle` |
| `web.new` | `web.AppHandle` |
| `sys.start` | `sys.ProcessHandle` |
| `net.listenTcp` | `net.ListenerHandle` |
| `net.connectTcp`, `net.accept`, `net.listenUdp`, `net.dialUdp`, `net.dial` (the `handle` key) | `net.SocketHandle` |
| `net.serve` (the `handle` key) | `net.NetServerHandle` |
| `watch.start` | `watch.WatcherHandle` |
| `trace.start` | `trace.SpanHandle` |
| `ext.load`, `ext.connect` | `ext.ExtensionHandle` |
| `amqp.dial`, `amqp.channel` | `amqp.AmqpConnectionHandle`, `amqp.AmqpChannelHandle` |
| `kafka.writer`, `kafka.reader` | `kafka.KafkaWriterHandle`, `kafka.KafkaReaderHandle` |

A handle type can be used wherever a type goes: as an element type
(`list<io.FileHandle>`, `dict<string, db.ConnectionHandle>`), in a union
(`io.FileHandle|string`), for a variadic parameter (`io.FileHandle ...handles`),
and as a field, return or type argument. It matches handles of its own kind
under any alias of its module, so `list<fsx.FileHandle>` after
`import io as fsx;` accepts `io.open` results:

```gb
import io;

func closeAll(io.FileHandle ... handles): int {
    for (handle in handles) {
        io.close(handle);
    }
    return handles.length();
}

list<io.FileHandle> open = [io.open(io.tempFile("a"), "w"), io.open(io.tempFile("b"), "w")];
io.println(open instanceof list<io.FileHandle>);
io.println(closeAll(...open));
```

`geblang check` reports a handle used as another type when the handle's type
is known before the program runs. See "Static Checks" in the tooling chapter
for which cases those are.

The class-based wrappers (`file.File`, `streams.IOStream`, `db.Connection`,
`proc.Process`, `sockets.Socket` and the rest) hold the matching handle in
their `handle` field.

## Import And Resolution Notes

Native modules are always available in a normal Geblang binary. Source modules
resolve from the bundled stdlib, package roots, and `GEBLANG_STDLIB`.

Built-in module names (native and stdlib) are reserved: a program or package may
not declare a module with one of these names, and built-in names always resolve
to the built-in identically on both backends. Use `import geblang.X` to refer to
a built-in explicitly. See "Reserved built-in module names" in the Modules and
Packages chapter for details.

Prefer explicit aliases when a module name would otherwise be noisy or collide
with local names:

```gb
import web.http as wh;
import async.io as aio;
import testing.assertions as assert;
```

Top-level code in source modules runs when the module is imported. Stdlib
modules avoid side effects except where the module is explicitly about host
integration, such as environment or extension loading. Application modules
should follow the same rule: export functions/classes for reusable behavior and
keep executable startup code in scripts or command entry points.
