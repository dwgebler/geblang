# Release Notes Archive

Release notes for versions 1.44.0 through 1.53.3, kept for history. Earlier
versions are in the repository's git history. These are not part of the
published documentation site. For current
releases see the [release notes](18-release-notes.md).

## 1.53.3

### Added

- A [Security](17a-security.md) chapter lists, by attack, what is protected
  by default, the options that change it and what is left to your program.
- `reflect.reaches` ([Reflection](17-reflection.md)), YAML `<<` merge keys
  ([YAML](stdlib/07-data-formats.md#yaml)), `serverName` in HTTP client `tls`
  dicts ([TLS (HTTPS)](stdlib/14-http-net.md#tls-https)), and JWT `issuer` and
  `audience` checks ([JWT](stdlib/12-security.md#issuer-and-audience)).

### Changed

- Breaking: a repeated YAML mapping key is a `ParseError`, as in JSON and
  TOML; pass `{"allowDuplicateKeys": true}` to keep the last value
  ([Duplicate keys](stdlib/07-data-formats.md#duplicate-keys)).
- Breaking: options and `tls` dicts in the HTTP client and server, `net`,
  `sockets`, `websocket`, `redis`, `smtp`, stomp messaging, `ssh`, `crypt` and
  JWT functions raise `ValueError` for an unknown key instead of ignoring it,
  so a misspelled TLS, JWT or limit option no longer weakens a check
  silently. See [HTTP](stdlib/14-http-net.md#http) and each module's page.
- Breaking: wrong-typed and out-of-range values, and negative timeouts, raise
  `ValueError` in those modules and in `web`, `messaging` (including a
  stomp header with CR, LF or NUL), `db`, `metrics`, `trace`,
  `process`, `net.setDeadline`, `ext.callWithOptions`, `pcre.compile`,
  `browser.launch`, `http.shutdown`, `kafka.read` and database timeouts and
  pool options, where they were ignored or raised `RuntimeError`. `smtp.send`
  raises `IOError` or `TlsError` for network failures.
- Breaking: `geblang check` and compilation reject more code that fails when
  it runs: bad arguments to same-module, overloaded and nested functions,
  constructor-less subclasses and imported generic statics, bad calls on
  Geblang-written standard library classes, a class where an instance is
  expected, unknown methods on nullable values, `Type` value members, unknown
  built-in type statics and `.type` on undeclared names. See
  [Static checks](12-tooling-examples.md#static-checks).
- Breaking: a function declared in a top-level or `init` block is local to
  it on the VM too; using a nested function before its declaration, or
  assigning to its name, is a compile error
  ([Nested functions](05-functions-callables.md#nested-functions)).
- `web.session` cookies get `Secure` for `https` requests; the `crypt` page is
  now titled "Security modules".

### Fixed

- On the VM, an imported module's top level can pass its own classes,
  functions, closures and method values to another module that constructs,
  calls or reflects on them before the import finishes. These calls failed
  with `module <name> is not loaded`; the evaluator already allowed them.
- A `Request` passed to a server or `web` router handler has every declared
  field. A field with no value, such as `routePath` on an `http.listen`
  request, reads `null` and can be assigned; assigning it failed with
  `Request has no field`. Reading `req.query` on a router request without a
  query string gives `null` instead of the `query` method.
- A bare builtin type name such as `Request` keeps meaning the builtin when an
  imported module declares a class of the same name. The checker resolved it
  to the imported class and reported valid code, such as assigning
  `req.routePath` or calling `req.isSecure()`, as an error, which also stopped
  the program from running. The module's own class is still reached as
  `module.Request` or through `from module import Request`.
- HTTP handlers running in the default per-request isolation no longer slow
  down as a program imports more modules. A server importing 300 modules
  handled about 40% fewer requests per second than one importing none; the
  gap is now under 20%.
- `http.shutdown` no longer waits for connections that have not started a
  request. A client holding such a connection open, as browsers and HTTP
  clients often do, could make the drain run out its deadline and throw a
  `TimeoutError` even with no request in flight.
- HTTP: a bound-method handler typed `Request` gets a `Request` on the VM, a
  non-dict `headers` raises `ValueError`, `http.server` answers `404` for `..`
  in a request dict, and `sockets` and `ssh` errors name the called function.
- Tooling: corrected `geblang dap` and `lsp` exit statuses, `geblang fmt`
  comments in empty and one-line bodies, lists and dicts, and editor hover on
  nested function calls. `geblang check` accepts a call as a generic argument,
  statics through a held class and `lib.Num.type`, resolves an imported
  module's imports from its directory and reports a bad call once.
- Nested functions can call later siblings and shadow outer names. The
  evaluator and VM agree on calls on function values, primitives and enums
  (`__invoke`, unknown methods with named arguments), `.type` and `Type`
  members, imported aliases as type arguments, and names used before their
  declaration runs (an enum above `enum Color` compiles again). See
  [Type introspection](17-reflection.md#type-introspection).

### Security

- Parsing: decimal exponents in JSON, XML, YAML and TOML are capped in total,
  and text converts to `decimal` only in plain notation. Each item here is
  described in the [Security](17a-security.md) chapter.
- HTTP servers: a response without `Content-Type` is `text/plain` or
  `application/octet-stream`, with `nosniff`; an encoded `/` or `\`, a literal
  `\` or an encoded dot path segment gets `400`; behind a trusted proxy,
  `X-Forwarded-Proto` and `X-Forwarded-Host` use the rightmost entry.
- Network clients: `blockPrivateNetworks` refuses non-public addresses on
  redirects and through proxies, and `http.get`, `post`, `postJson` and
  `request` take an options dict; `tls` blocks take `minVersion`.
  `http.newClient({"proxyFromEnv": false})` sends requests directly; it still
  used `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY`.
- Files: `web.http.serveFile` takes a `root`; `archive.extract` and
  `path.real` handle Windows junctions; MCP template values and upload and
  mail attachment names carry no path parts or control characters, and the
  Anthropic client strips line breaks from upload names and types.
- crypt: hashes over the cost limits are refused, JWT `allowedAlgs` keeps the
  key-type pin, and empty and PEM HMAC secrets are refused.
- Toolchain: fetched packages and bundle entries stay in their folder;
  `geblang.yaml` `permissions:` cover only the project's files, as
  `geblang doctor` shows; `dap` and `lsp` limit header and body size;
  `GEBLANG_PPROF` refuses wildcard addresses; VM recursion through a nested
  function stops at the call depth limit.

## 1.53.2

### Added

- Message queues gain `nack(message, requeue = true)`: RabbitMQ redelivers or
  dead-letters, SQS makes the message visible again or deletes it, STOMP sends
  `NACK`, and Kafka commits past a rejected message (requeue raises the new
  `messaging.NotSupportedError`). Received messages carry `redelivered` and
  `deliveryCount` where the broker reports them, and `amqp.nack(channel,
  deliveryTag, requeue = true)` is added. A throwing `consume` or
  `consumeUntil` handler now nacks its message with requeue before the error
  propagates. A handler may ack or nack its own message; the loop then leaves
  it settled.
- `amqp.publish` takes a `messageId` option and `amqp.get` returns
  `messageId`. The RabbitMQ and STOMP queue drivers set a random message id on
  publish (STOMP as the `geblang-message-id` header) and report it as the
  received message's `id`, so the id stays the same across redeliveries.
  `StompQueue.publishWithId(payload, messageId)` publishes with an id you
  choose.
- `sys.executable()` returns the absolute path of the running executable: the
  `geblang` binary, or the program binary built by `geblang build`.

### Changed

- The warning for a local named like a stdlib module is gone. `geblang check`
  now warns only when a local typed `any` (or of an unknown type) hides a
  module the file imports and is used like that module (`json.parse(text)` on an `any json` parameter).

- Each pass of a `for-in` loop now has its own loop variable, so a closure
  created in the body keeps the value from its pass: closures made in
  `for (n in [1, 2, 3])` return 1, 2 and 3 instead of 3 each time. C-style
  `for` loops are unchanged.

- `geblang check` reports a condition whose type is a built-in that is never
  `bool` (`if (count)` with an `int`, `while (items)` with a list, `!name`,
  `assert(count)`, a comprehension filter) as an error, so a program containing
  one no longer starts. The right operand of `&&` and `||` is reported as a
  warning. `any`, union and class-typed conditions are not reported.

### Fixed

- `assert` with a condition that is not a `bool` now raises `TypeError`
  ("assert condition must be bool, got int") on both runtimes; the
  evaluator raised `AssertionError` and the VM a `!` error. A non-string
  message reports the same error on both.
- A comprehension `if` filter that is not a `bool` now raises `TypeError` on
  the evaluator, as it does on the VM; the evaluator dropped the element.
- A shadowing declaration whose initializer reads the outer binding of the
  same name, such as `int s = s.length();` where `s` is a `string` parameter,
  no longer fails `geblang check` and `geblang run` with `int has no method
  length`. The initializer sees the outer binding, as both runtimes do.
- A closure assigned to a local variable can call itself through that
  variable, as it already could at the top level. `let fact = func(int n):
  int { ... fact(n - 1) ... };` inside a function failed to compile with
  `unknown bytecode function fact`.
- `profiler.snapshot`, `delta`, `memory`, `peak` and `cpu`, and the
  functional `store` API (`store.new`, `get`, `set`, `incr` and the rest), now
  work on the VM when read as values (`let f = profiler.snapshot;`), imported
  with `from profiler import snapshot`, or called with named arguments.
  `dir(profiler)` and `dir(store)` list these functions on the VM too.
- A number with a huge exponent, such as `1e999999999` in JSON or a string
  cast `as decimal`, could take minutes of CPU. Exponents are now limited to
  -10000..10000 (`ParseError` in parsers, `ValueError` in casts, a compile
  error in source).
- Converting text with more than 10000 digits to a number (`as int`,
  `as decimal`, `toInt`, `isInt`, JSON, YAML and XML parsing) now raises
  instead of taking minutes of CPU; `Request.queryInt` returns `null` for it.
  Source literals are not limited.
- `xml.parse` could exhaust memory or crash on a deeply nested or very large
  document. Whole-document parsing now rejects nesting deeper than 512 levels
  and more than `maxNodes` elements (option, default 1000000) with
  `ParseError`; `xml.reader` and `xml.stream` are unchanged.
- A few kilobytes of deeply nested TOML could take seconds to parse or
  exhaust memory. TOML key paths and nesting deeper than 128 levels are now a
  `ParseError`.
- `image.load` and `image.loadBytes` allocated whatever size an image header
  claimed, so a tiny file could exhaust memory. Images over 50000000 pixels
  now raise `ValueError` before decoding (`opts.maxPixels` changes the
  limit); `image.blank` and `resize` have the same limit.
- `pcre` matches now time out after 2 seconds with `TimeoutError` instead of
  backtracking indefinitely; `pcre.compile(pattern, flags, {"timeoutMs": n})`
  sets a different limit (`0` for none).
- `markdown.renderHtml`, `parse` and `stripText` slowed down sharply on
  deeply nested lists or blockquotes. Nesting beyond 100 levels now raises
  `ValueError` (`renderHtml` takes `opts.maxNesting`).
- Extreme integer arguments crashed the process, even inside `try`:
  `repeat`, `padStart`, `padEnd` and `center` with a width near the int64
  limits, `1 << 9223372036854775807`, `list.windowed` with a huge step, and
  `ndarray` shapes whose element count overflows. They now raise
  `ValueError`. Any remaining internal fault ends the program with
  `uncaught RuntimeError: internal error: ...` and exit code 1.
- Values sized by an integer argument could exhaust memory. `repeat`,
  `padStart`, `padEnd`, `center`, format-spec widths, `template` rendering
  and `ndarray` results over 1 GiB, `list.fill`, `range`, `zrange` and
  `range.toList` results over 67108864 elements, and `<<` and `**` results
  over 67108864 bits now raise `ValueError`.
- `json.parse`, `tryParse`, `validate`, `validateDetailed` and `parseAs` accept
  `maxValues`, making a document with more values a parse error.
  `Request.json()` on `http.serve` / `http.listen` applies the new server
  option `maxBodyValues` (default 1000000, `0` unlimited).
- `http.serve` / `http.listen` write connection-level errors (TLS handshake
  failures and similar) to standard error by default instead of discarding
  them; an `onError` callback still replaces the default.
- `net.serve` and `sockets.serve` accept `maxConnections` (default 10000,
  `0` unlimited); further clients wait to be accepted until a connection
  closes.
- On `http.serve` / `http.listen`, an open WebSocket or stream response no
  longer holds a `maxConcurrent` slot. The new `maxStreams` option (default
  10000, `0` unlimited) caps open WebSockets and streams; one more gets 503.
- `web.cache.MemoryCacheStore` and `memoryCacheStore` default to a capacity of
  10000 entries instead of unlimited. An explicit capacity of `0` is still
  unlimited and now removes expired entries every 1024 writes.
- `http.requestStream` now raises `TimeoutError` when a streamed body sends
  nothing for `idleTimeoutMs` (default 300000), and `nextEvent()` raises
  `IOError` when one event's data exceeds `maxEventBytes` (default 8 MiB).
  `llm` streaming errors keep at most 1 MiB of the server's error body, and
  the `mcp` HTTP client raises `IOError` for a response body over 64 MiB and
  applies a default `timeoutMs` of 300000.
- The `stomp` messaging driver now honours `receive(timeoutMs)`, bounds
  connecting and frame reads with `timeoutMs` (default 30000), and raises
  `IOError` for a frame over `maxFrameBytes` (default 16 MiB) or with more
  than 100 headers.
- `smtp.send` no longer waits forever on a silent server: `timeoutMs`
  (default 30000) bounds connecting and the whole session and raises
  `TimeoutError`, and a server reply over 1 MiB raises `IOError`.
- `redis` replies nested more than 128 arrays deep crashed the program with
  an uncatchable error; they now raise `IOError`, as does a reply line longer
  than 64 KiB.
- `streams.readAll(src, chunk, maxBytes)` raises `IOError` past `maxBytes`
  (default 64 MiB, `0` for no limit). `ssh` `exec(command, opts)` takes
  `maxOutputBytes` (default 64 MiB) and `timeoutMs`. A line read from a child
  process's stdout or stderr longer than 1 MiB raises `IOError`, as on
  network streams.
- Closing a `stomp` queue or topic whose connection had already dropped raised
  `IOError`; it now closes quietly.
- `proc.spawn` returned `stderr` as a raw handle instead of the documented
  `streams.IOStream`, so `p.stderr.readLine()` and the other stream methods
  failed. It is now an `IOStream` (still `null` in pty mode).
- Writing a dict or set from several async tasks, or from a `shareHandler`
  server's concurrent requests or connections (`http.serve`, `http.listen`,
  `net.serve`, `sockets.serve`), could abort the process with
  `concurrent map writes`. Each dict and set operation is now serialised
  while tasks or shared servers run. A read-modify-write sequence still needs
  a lock.
- Changing a list from an async task, a `shareHandler` server's requests or
  connections, or an `http.serve` / `http.listen` `onError` callback while
  other code read or changed the same list could crash with an internal
  error or lose elements. Each list operation is now serialised while tasks,
  shared servers or a server with an `onError` callback run.
- Source nested tens of thousands of levels deep took seconds to parse.
  Expressions and blocks nested more than 1000 levels deep are now a syntax
  error.
- Recursion through `await` or nested generators ignored the call depth limit
  and could exhaust memory and abort the process. A task or generator body
  now continues the depth of the call that started it, so the recursion stops
  with the usual `FatalError`.
- An uncaught error that passed through several `await`s printed each
  repeated frame on its own line under `--runtime=evaluator`; repeated
  frames are now collapsed as they are on the VM.
- Async tasks, generators and callback runs start with much smaller buffers:
  recursion through `await` or generators to the call depth limit peaks at
  about a sixth of the memory it did, and each open stream or parked worker
  costs less.
- With `--disable-vm`, recursion through deeply nested blocks and method calls
  raises the call depth limit error instead of exhausting the process stack,
  and plain recursion to the limit uses about half the memory.
- A caught or stored error thrown again from a callback, a dunder, a generator
  or task body, a decorated function or another module keeps the stack trace of
  its first throw on both runtimes; it no longer gains the rethrow path, and an
  error class instance's trace no longer grows with each rethrow.
- `stackTrace()` on a trace with repeated frames returns the same capped
  expansion and `toString()` output on both runtimes, and an error trace that crosses a `__string` or
  iterator chain is built in linear time.
- An isolated `http` or `net` handler copies a module variable the first time
  the request reads or writes it instead of copying every variable when the
  request starts, so a large variable the handler never uses no longer adds
  time or memory to each request.
- With `--disable-vm`, an isolated handler enforces a module variable's
  declared type on assignment, as the VM does.

## 1.53.1

### Added

- `http.serve` and `http.listen` take `webSocketAllowedOrigins`, a list of
  origins such as `https://app.example.com` whose browser pages may open
  WebSocket connections. Upgrades from the server's own host and from clients
  that send no `Origin` are accepted as before; other origins are still
  refused with 403. A malformed entry raises an error when the server starts.
- `llm.conversation(...).run(input, {"stream": true})` sends each model call
  through `chatStream` and reports reply text and reasoning to `onEvent` as
  `text` and `thinking` events while the tool loop runs. A stream that fails
  partway leaves the history as it was before that turn.

### Fixed

- `yaml.stringify`, `toml.stringify`, `xml.stringify`, `msgpack.encode` and
  template rendering crashed the process on a value that contained itself;
  they now throw a catchable error, as `json.stringify` does, and refuse
  values nested more than 512 levels deep.
- `msgpack.decode` could be made to allocate gigabytes by a few bytes of input
  claiming a huge array or map; lengths are now checked against the input and
  nesting is limited to 512 levels.
- `schema.validate` no longer recurses forever when a schema and the value
  both refer to themselves.
- Comparing, copying, freezing, keying or storing a value nested millions of
  levels deep (such as a very long chain of objects) crashed the process. These
  now raise `maximum nesting depth exceeded` past 100,000 levels, and printing
  such a value marks the cut with `[...]`.
- A `__string` or other special method that re-enters itself thousands of
  levels deep uses less than half the memory it did on the VM.
- A generator stepped with `next()` or `done()` and then dropped without
  `close()` kept its body and its memory forever, so a server that did this per
  request grew until it ran out of memory. Once nothing refers to the
  generator its memory is reclaimed; its cleanup still runs only on `close()`
  or when a `for-in` loop leaves it.
- With `shareHandler: true`, the callback of an `http.stream` response or a
  WebSocket upgrade now shares the handler's state on the evaluator, as it
  already did on the VM. Before, the evaluator ran it on a private copy, so a
  connection joined to a shared list or hub was never seen by the rest of the
  program.
- A server's `onError` callback now shares program state on the evaluator, as
  on the VM, so a counter or buffer it updates is visible to the program.
- `page.route` accepts a function handler on the VM; it used to fail with
  "Page.route: (urlPattern, handler) expected". On both backends the handler
  shares program state, so values it records are visible after the page loads.
- `freeze.deep` no longer crashes the process on a value that refers back to
  itself (two instances that point at each other, a list or dict that
  contains itself); the frozen result keeps the same shape.
- A set or dict copied by `freeze.deep` now finds the instances it holds:
  `freeze.deep({item}).contains(item)` used to be `false`.
- `freeze.deep` now freezes dict keys as it freezes set elements; an instance
  used as a key stayed mutable, so the result was not deeply frozen. Two
  distinct instances that become equal keys once frozen raise `ValueError`
  instead of one being dropped.

## 1.53.0

### Added

- Server requests carry `rawPath`, the path as the client sent it and still
  percent-encoded, beside the decoded and cleaned `path`: `/a/%2e%2e/b` has
  `path` `/b` and `rawPath` `/a/%2e%2e/b`. It is the `rawPath` field of
  `http.Request`, the `rawPath` key of the request dict, and `rawPath()` on
  `web.http`'s `Request` and `Context`. Use it to detect encoded tricks, for
  logging, or to verify signatures over the URL as sent; keep routing and file
  access on `path`.
- `net.IpSet.entries()` lists the unexpired entries, sorted by address.
- A package's `tests/` directory is a module root for code that starts there:
  `tests/fixtures.gb` declares `module tally.tests.fixtures;` and test files,
  test helpers and scripts under `tests/` import it by that name. Programs
  that start in `src/`, and `geblang build`, cannot see it.

### Fixed

- On the VM, calling a module's alias of a native class through the module,
  such as `shop.Reply("denied", 403)` where `shop` declares
  `export type Reply = http.Response;`, raised "is not callable". It now
  constructs the class, as on the evaluator.
- A module that both from-imports a class or enum and exports a type alias for
  it (`from leaf import Widget;` with `export type Widget = leaf.Widget;`) no
  longer makes values built through the alias fail their own type: returning,
  assigning or storing `facade.Widget("a")` or `facade.Shade.Dark` where
  `facade.Widget` or `facade.Shade` is declared was rejected as
  "cannot return facade.Widget from ... returning facade.Widget".

## 1.52.1

### Security

- `geblang -m http.server` no longer serves a file through a symlink that
  resolves outside the served directory; such requests get 404. Symlinks that
  stay inside the directory still work.
- Behind a trusted proxy, an `X-Forwarded-For` entry with a port
  (`198.51.100.7:4711`, `[2001:db8::7]:4711`) was skipped, so `clientIp` came
  from an address further left, which the client controls. Such entries are
  now read as the client address, and an entry that is not an address stops
  the walk at the nearest trusted proxy instead of being skipped. A client
  behind a proxy that appends ports could otherwise get past IP allowlists,
  bans and rate limits.

### Fixed

- `geblang -m http.server` decoded the request path a second time, so a file
  whose name contains `%` (such as `a%41.txt`) could not be served, and a name
  containing `?` was cut short. Directory listings now percent-encode their
  links, so names with spaces, `#` or `%` link correctly.

### Added

- `http.server.handler(root)` returns a request handler that serves files under
  `root`, for use with `http.serve` or `http.listen`.

## 1.52.0

### Changed

- On the bytecode VM, an assignment or `++`/`--` used as a statement no longer
  pushes its value only to discard it. Loops that update counters and
  accumulators run 13 to 20% faster, and many call-heavy loops about 10%
  faster. Cached bytecode from earlier releases is recompiled once.
- A loop condition comparing an int local with an int module variable
  (`for (int i = 0; i < n; i++)` with `n` declared at the top level) is now a
  single VM instruction, making such loops up to 15% faster.
- Calling a function value or closure (`let f = add; f(1, 2)`) enters the
  function directly on the VM, about 20 to 25% faster per call.
- Method calls on objects of the calling module, including bound method values
  and inherited methods, enter the method with fewer checks, 3 to 6% faster.
- Constructing objects through their own or a parent constructor enters the
  constructor with fewer checks, about 4% faster.
- Field defaults are copied into a new object in one step after the class's
  first construction, making construction of objects with many defaulted
  fields up to 20% faster.
- Field reads and writes reuse the field position found at each access site,
  making object construction about 5% faster.
- An `instanceof` check that keeps seeing objects of the same class answers
  without walking the class hierarchy again, about 20% faster.
- Repeated calls to functions and methods of another module enter the callee
  with fewer checks, 4 to 6% faster.

## 1.51.2

### Security

- The bytecode cache moved from `.geblang-cache/` in the working directory to
  a per-user directory (`geblang/bytecode` in the user cache directory, mode
  `0700`). Each entry carries a MAC under a per-user key, bound to the source
  file's real path, and an entry that fails the check is recompiled. Before,
  anyone who could write to a project's directory could plant bytecode that ran
  in place of the source, and a cache copied with a checkout was trusted. A
  shared or foreign-owned cache directory disables caching. `geblang cache
  clean` removes the per-user cache; old `.geblang-cache/` directories are no
  longer read and can be deleted. When the user cache directory is missing or
  unusable, the cache and the extracted standard library use a private
  `geblang-<uid>` directory under the system temp directory; if that is
  unusable too, the standard library goes to a temporary directory removed on
  exit, caching is off, and `geblang doctor` says so.
- A `stdlib/` directory in the working directory or any of its parents no
  longer replaces the standard library, and the embedded standard library is
  extracted only into a directory private to the current user.
- `geblang install` checks out the commit recorded in `geblang.lock` instead of
  whatever the tag or branch points to now; `geblang install --update`
  resolves every dependency again and re-pins it. A `geblang.lock` that cannot
  be parsed, or a locked commit that is not a commit id, stops the install.
- `geblang install` rejects dependency names that could leave `vendor/` (such
  as `../x`) and git URLs starting with `-`, and passes URLs to git after `--`.
- `web.http` `Request.cookies()` keeps the first of two cookies with the same
  name, as `Request.cookie(name)` already did, so an injected later cookie can
  no longer replace the real one.
- `DatabaseCacheStore.set` writes with an upsert, so concurrent writers of one
  key no longer fail on the primary key.
- Behind `trustedProxies`, when every address in `X-Forwarded-For` is a trusted
  proxy, `clientIp` is the leftmost address in the header, or the peer's address
  if none parse. It used to be the first entry unchecked, so a client inside a
  trusted range could set its IP to any text.

### Added

- `db.driver(conn)` returns a connection's driver name (`"sqlite"`,
  `"postgres"` or `"mysql"`), as `Connection.driver()` does.
- `auth.withCsrf` and `forms.withCsrf` take an optional `token`, so a page can
  store the CSRF token it rendered into the form. The token must be one
  `csrfToken` issued for this secret.
- `metrics.get(name, labels)` reads one label set of a labelled metric.
- `ndarray.NDArray`, `ndarray.Series`, the `dataframe`, `html` and `hnsw`
  handle types and `random.Generator` can be named in type annotations.
- The `DatabaseCacheStore` and `DatabaseSessionStore` `install()` methods
  create MySQL-compatible tables on MySQL.

### Changed

- Every native function, method and class in the editor catalog was checked
  against both runtimes. Wrong parameter names, optional parameters, arities
  and result types were corrected, phantom functions and methods that do not
  exist were removed, and imprecise `any` results were narrowed, so hover,
  completion and `geblang check` now match what the code does.
- `process.run` and `process.start` accept a command followed by its arguments
  (`process.run("echo", "a")`), as documented. A call to a function with
  several signatures is typed by the signature its arguments select, so
  `http.request(method, url, body)` is a `Response`.
- The `sys.process*` handle functions are in the editor catalog and checked by
  `geblang check`.
- `geblang check` now types native call results: a built-in module function
  (also through a `from` import) or a method on a built-in class whose result
  cannot go into a typed variable, field, return or parameter is an error, as
  is a `void` native's result in a non-nullable target. Method results, built-in
  method results and calls into other modules passed as arguments are checked
  too. Such code already failed with `TypeError` when the line ran; nullable,
  `any` and `let`-bound results are unchanged.
- `io.writeBytes` through a handle is documented as returning the byte count,
  and `reflect.setField` as returning the instance, as both always did.
- `random.Generator` values report `Generator`, not `Random`.
- The `config.parse` docs no longer list `xml`, which was never supported.

### Fixed

- `as int`, `toInt()` and `math.floor`, `ceil` and `round` converted floats
  beyond the int64 range to `-9223372036854775808`; they now return the exact
  integer, and raise `ValueError` for NaN and infinity.
- `for (any x in items)` failed with `cannot assign int to any x`.
- `metrics.get` read `0` for metrics declared with `counter`, `gauge` or
  `histogram`, `snapshot` left them out, and `reset` kept their values.
- An undeclared label key in a metrics call named the wrong key in its error.
- `reflect.hasDecorator(C, "immutable")` returned false on the VM for an
  `@immutable` class imported from another module, or looked up with
  `reflect.class(name)` or `reflect.classes()`.
- A function returned by a native inside a dict printed as `<func <closure>>`
  on the VM instead of `<func>`.
- Closing a process's stdin twice raised an error.
- On the VM, a deferred single-argument `io` call other than `print` and
  `println` corrupted the caller's pending value.
- Assertions called on a directly constructed `test.Test` failed on the VM.
- `collections.length`, `isEmpty` and `contains` rejected `bytes` on the VM.
- The default `random` generator and `random.Generator` handles raced when
  shared by concurrent tasks.

## 1.51.1

### Added

- `geblang test` accepts several files and directories in one run. They run
  in the order given, a file reached twice runs once, and each path finds its
  own `KNOWN_DIVERGENCES.md`.
- `geblang test --filter pattern` selects tests by `Class.method`, or by a
  class or method name when the pattern has no dot. `--class` and `--method`
  now take patterns too, and `--class` can repeat. Patterns are
  case-insensitive globs with `*` and `?`. A run whose filters select no tests
  fails with `no tests matched the filters`.
- `test.run` takes a `filter` option of `Class.method` patterns, and its
  `methods` option now takes case-insensitive patterns. A class with no
  selected tests is not constructed, so its `setupClass` does not run.

### Changed

- An HTTP handler that returns a resource handle such as an `io.FileHandle`,
  directly or as the response `body`, now gets a `500` with the reason on
  stderr; the body used to be the text `<FileHandle>`. Serve files with
  `web.http.serveFile(path)`.
- PostgreSQL options dicts default `sslmode` to `prefer` instead of
  `disable`, matching `postgres://` URLs. Pass `"sslmode": "disable"` to keep
  plaintext connections.
- The process-control docs state that `--allow-process-control` guards only
  `setuid`, `setgid`, `kill` and `signal`, and is not a sandbox: `sys.run`
  can still run programs such as `kill`.
- Calling a function in another module with a list or dict whose element
  types are scalars (such as `list<int>` or `dict<string, string>`) no longer
  scans the whole collection on every call; a 10,000-element list argument went
  from about 14 seconds to under 0.2 seconds per million calls.
- An overriding method must return a type compatible with the method it
  overrides: the same type, a subclass, the non-null form of a nullable type,
  or a member of a union, and anything when the parent returns `any` or
  `void`. Returning a different type, `any` or no declared type under any other
  typed parent is now a compile-time error reported by `geblang check`, `run`,
  `test` and `build`.
  The rule covers static methods, generic parents, parents and interfaces from
  other modules, and interface default methods.
- A class implementing an interface method may now return the non-null form of
  a nullable return type, or any type for an `any` return.
- Breaking: resource handles are opaque typed values, not `int`. `io.open`
  returns an `io.FileHandle`; `db.open`, `db.begin` and `db.prepare` return
  `db.ConnectionHandle`, `db.TransactionHandle` and `db.StatementHandle`;
  `http.listen` returns `http.ServerHandle` and an `http.stream` handler
  receives an `http.StreamHandle`; `websocket.connect` and a
  `websocket.upgrade` handler give a `websocket.WebSocketHandle`; `web.new`
  returns `web.AppHandle`; `sys.start` returns `sys.ProcessHandle`;
  `net.listenTcp` returns `net.ListenerHandle`, the `net` connect, accept
  and UDP functions return `net.SocketHandle`, and `net.serve` puts a
  `net.NetServerHandle` under `handle`; `watch.start` returns
  `watch.WatcherHandle`; `trace.start` returns `trace.SpanHandle`;
  `ext.load` and `ext.connect` return `ext.ExtensionHandle`; `amqp` and
  `kafka` return `amqp.AmqpConnectionHandle`, `amqp.AmqpChannelHandle`,
  `kafka.KafkaWriterHandle` and `kafka.KafkaReaderHandle`. The `handle` field
  of `file.File`, `streams.IOStream`, `proc.Process`, `sockets.Socket`,
  `sockets.Listener`, the `ssh` and `ffi` classes, and the native `db`,
  `http`, `process`, `onnx` and `browser` classes holds a handle of the
  matching type.
  Migration: replace `int h = io.open(...)` with `io.FileHandle h = ...` or
  `let h = ...`, and do the same for the other handles, including fields,
  parameters, return types and `as int` casts. A handle has no numeric value:
  it cannot be compared with a number, used in arithmetic or cast to `int`.
- Each handle type names its module (`io.FileHandle`) in annotations,
  `instanceof` and casts, and `typeof` reports the bare name (`FileHandle`).
- A native function that takes a handle accepts only its own handle type and
  throws `TypeError` for anything else, for example
  `io.read expects io.FileHandle, got int`. `geblang check`, `run`, `test` and
  `build` report a statically typed mismatch before the program runs:
  `cannot assign io.FileHandle to int h`.
- `net.closeListener` accepts only the handle from `net.serve`. Passing a
  `net.listenTcp` listener was silently ignored and left the listener open;
  it is now a `TypeError`. Close such a listener with `net.close`.
- The `json`, `csv`, `yaml` and `xml` readers, `json.write`, HTTP client
  request bodies and the `cli.withContext` stream options accept an
  `io.FileHandle`. An object is read as a file when its `handle` field holds
  one, whatever its class. An HTTP request body given as a file handle or
  stream wrapper is left open for the caller to close.

### Security

- A number can no longer address an open resource. File, database, server,
  socket, process, WebSocket, extension and other handles were plain `int`
  values taken from one small sequential counter, and every function that
  took a handle accepted any integer. A value from input (a JSON field, a
  query parameter, a YAML or database value, a cast) passed where a handle
  was expected could therefore read, write or close a file, connection or
  process the program had open. Handles are now opaque values that only the
  runtime can create, and an `int` is rejected everywhere a handle is
  expected.
- With `authenticate`, an `mcp` HTTP session answers only requests that
  authenticate to the same value as the request that opened it. Another caller
  holding the `Mcp-Session-Id` could use, cancel requests on, or delete the
  session; it now gets `404`.
- `db.Connection` options dicts pass each value to the driver as a single
  value. A PostgreSQL password or database name containing `key=value` text
  could change the host or port, and a MySQL database name containing `?`
  could add driver parameters such as `allowAllFiles`. The same holds for a
  percent-encoded `?` in a `mysql://` URL database name.
- The file session and file cache stores create their directory with mode
  `0700` and their files with mode `0600`. They were world-readable, and a
  session file is named after its session id, so another local user could
  list the ids and take over sessions. An existing directory is not changed.
- `net.cidrContains` matches an IPv4-mapped IPv6 address (`::ffff:10.0.0.1`)
  against its IPv4 form, as `net.IPSet` already did. An allow or deny check
  built on it could be bypassed by writing an IPv4 address in mapped form.
- YAML aliases may expand to at most 100,000 values per document. A
  300-byte document of nested aliases could otherwise make `yaml.parse` or
  `yaml.reader` exhaust memory and kill the process.
- With FFI disabled, the `ffi` memory and symbol functions (`alloc`,
  `readBytes`, `writeBytes`, `cString`, `structGet`, `bytesView` and the
  rest) throw `PermissionError`. Only `dlopen` was gated, so a script could
  read and write any process memory, including the launch-flag settings,
  without `--allow-ffi`. `sizeOf` and `structSize` stay available.
- `crypt.jwtVerify` pins a public key given as `bytes` to its algorithm
  family, as it already did for a string. A bytes PEM key (for example from
  `io.readBytes`) defaulted to HMAC, so a token signed with the public key as
  the HMAC secret verified, and genuine RS/ES/EdDSA tokens failed. PEM keys
  for `jwtSign` and the other PEM functions may now also be bytes.
- `json.reader`, `csv.reader`, `yaml.reader` and `xml.reader` (and their
  `stream` functions) no longer treat a bare `int` as an open file handle, so
  a number from input can no longer make them read a file the program has
  open. Read files with `io.open(path, "r")`, `streams.open(path)` or
  `file.open(path)`.
- A dict passed to `ext.call` is sent to the extension as a handle only when
  the engine created it from an extension result. Before, a dict with a
  `$ext_handle` key built from data could reference an arbitrary extension
  object, on the evaluator only. A handle's `$ext_handle` entry is now an
  opaque value.
- An HTTP server response with a status outside 100-999 is answered with
  `500` instead of dropping the connection, so a handler that echoes a client
  number as its status can no longer be made to cut connections.
- `smtp.message` and `smtp.send` reject a line break in `replyTo` and in any
  other address, a custom header name that is not a valid field name, and an
  attachment `contentType` that is not a valid media type.
  Either could add headers such as `Bcc` from caller data. Headers are written
  in a fixed order.
- The `redis` client sends each argument's length in bytes. It counted
  characters, so a key or value containing multibyte UTF-8 was misframed, and
  text after it could run as a separate Redis command.
- `messaging.stomp` sends `content-length` in bytes and reads a body with a
  `content-length` in full. A multibyte payload containing a NUL could
  otherwise smuggle a second frame to another destination, and a large body
  could arrive truncated. Connection options containing CR, LF or NUL are
  rejected.
- An HTTP server response whose `body` is an `int` is sent as text. Before, an
  integer equal to the handle of a file the program had open (`io.open`)
  streamed that file to the client. The evaluator did this for any integer,
  so a handler returning a client-supplied number could disclose a file; the
  VM did it only when the value was the handle itself.
- An HTTP client request body that is an `int` is rejected with
  `body must be string, bytes, or IOStream (got int)` instead of being read as
  an open file handle and uploaded. Use `withBodyFile(path)`,
  `io.open(path, "r")`, `streams.open(path)` or `file.open(path)` to send a
  file.

### Fixed

- Handle types work inside other types: `list<io.FileHandle>`,
  `dict<string, db.ConnectionHandle>`, `set<...>`, unions such as
  `io.FileHandle|string`, variadic `io.FileHandle ...handles`, fields and type
  arguments accept handles of their kind, and `instanceof list<io.FileHandle>`
  matches. These were rejected, and unions behaved differently on the VM and
  the evaluator.
- Editor completion, hover and `geblang check` now show the types these functions
  really return: the `uuid` functions return UUID strings, and `uuid.v3` and
  `uuid.v5` take the namespace as a UUID string (check rejected one before);
  `collections.take` returns a generator, `collections.partition` returns
  `[matching, rest]`; `re.find`, `re.match` and their `Pattern` methods,
  `io.readLine`, `io.stdinReadLine`, `crypt.jwtVerify`, `reflect.class`,
  `reflect.interface` and `reflect.location` can return null;
  `errors.stackTrace` returns an `errors.StackTrace`; `io.buffer`, `io.memory`
  and the standard streams return `IOBuffer` / `IOStream`; `IOStream.lines()`
  and `Socket.lines()` return generators; `SSHClient.upload` and `download`
  return the bytes transferred; and `Channel.recv`, `Channel.tryRecv` and
  `Option.orNull` are nullable.
- `errors.StackTrace` and `errors.Frame` can be written as types, for example
  `errors.StackTrace trace = e.stackTrace();`.
- On the VM, a native type written with an import alias of its module
  (`import datetime as dt; dt.Instant now = dt.nowInstant();`) is accepted in
  declarations, parameters, fields, typed collections and `instanceof`. The VM
  rejected it with "cannot assign datetime.Instant to dt.Instant" while the
  evaluator accepted it.
- On the evaluator, `reflect.class`, `reflect.interface`, `reflect.function`,
  `reflect.module` and `reflect.classes` work through an import alias
  (`import reflect as r; r.class("User")`) and as function values
  (`let find = reflect.class;`). They failed with "requires evaluator context"
  or "unknown function", while the VM ran them.
- `geblang check` reports a handle passed to a parameter of another type in
  your own functions, methods and constructors, directly or through a `let`
  (`takesInt(io.open(path, "r"))`), and a function from another module whose
  declared handle return is assigned to another type
  (`int n = helper.openFile(path)`). Both failed only when the program ran.
- An error in an `http.stream` handler is logged to stderr as
  `http.serve: stream handler error: ...`. It was discarded, so a failing
  stream ended with an empty body and no log line.
- A PostgreSQL options-dict password or database name containing a quote,
  backslash or space now authenticates; it was split into separate settings.
- `messaging.sqs` `receive()` returns the message body as it was published.
  It returned the XML-escaped text, so a body containing `&`, `<`, `>` or
  quotes, including any JSON payload, arrived corrupted.
- `yaml.reader` accepts an anchor used by more than one alias, and its last
  event after a failure is the `error` event. Before, a reused anchor was
  reported as a cycle and the reader stopped after the first event without
  delivering the error.
- On the evaluator, `ffi` libraries and permissions now carry into async
  tasks and callbacks: a library opened outside a task can be called inside
  it, and `ffi.dlopen` inside a task honours `--allow-ffi`.
- Errors for interface implementations and duplicate overloads are reported in
  source order. Their order, and so the first error `geblang run` shows, could
  change from run to run and differ between the VM and the evaluator.

## 1.51.0

### Changed

- An `int` value now converts to `float` or `decimal` wherever a single value
  of that type is expected: parameters (including defaults and variadic
  arguments), returns, typed variables, fields, and type parameters bound to
  `float` or `decimal`. Previously only integer literals converted and an `int`
  variable was a `TypeError`. Collection elements stay strict: an `int` pushed
  into a `list<decimal>` is still a `TypeError`, and `list<int>` is still not a
  `list<decimal>`. An overload taking the `int` as-is still wins, a
  `float | decimal` target still needs a cast, and an `int` outside float range
  is rejected rather than becoming infinity. Typed callables follow the same
  rule for parameters: a function taking `decimal` fits `func(int): void`. A
  function returning `int` still does not fit `func(): decimal`, and a method
  returning `int` does not satisfy an interface method declared `float` or
  `decimal`. `geblang build --native` reports a diagnostic for an `int` value
  converted this way; integer literals still convert natively.
- A local declared with a type parameter, such as `T held` or `?T held`, is
  checked against the parameter's binding when it is assigned: in a
  `Box<decimal>` method, `T held = "s";` is now a `TypeError`, and an `int`
  converts to the bound `decimal` or `float`. Such locals were not checked.
- Functions, closures that capture local variables, and bound methods passed
  to list, set, dict and string methods such as `map`, `filter`, `reduce`,
  `sortBy` and `search` run faster on the VM: a capturing closure about six
  times faster, a bound method about twice as fast.
- Calls to built-in methods on strings, lists, dicts and other primitive
  values, such as `list.push`, are faster on the VM.
- Constructing objects is faster on the VM: subclasses that call `parent(...)`
  construct about 14% faster, and a list, dict or set field default the
  constructor replaces from its parameters before anything else runs is no
  longer copied first.
- Objects store their declared fields in a fixed per-class layout on the VM,
  so constructing an object is about 15-20% faster and reading or writing a
  field is cheaper.
- Malformed input to `parse` or `parseAs` in `json`, `yaml`, `toml` or
  `xml`, to `csv.parse` or `csv.parseDict`, to `dataframe.fromJson`, or to a
  request or response `json()` throws `ParseError` with `line`, `column` and `offset`.
  `ParseError` now extends `RuntimeError`, so `catch (RuntimeError e)` still
  catches these failures.
- `llm.openai`: `chat` against `https://api.openai.com` uses the Responses
  API, the only way current OpenAI models accept tools. Requests are stateless
  (`store: false`). A custom `endpoint` keeps Chat Completions; the `api`
  option (`"responses"` or `"chat"`) chooses explicitly.
- Responses API results include `blocks`, the reply's output items. Send them
  back as `{role: "assistant", blocks}` to carry the model's reasoning into
  the next turn; `toolCalls` and `{role: "tool"}` messages still work.
- OpenAI `usage.inputTokens` counts uncached input only; cached input is
  reported as `cacheReadTokens`, and `totalTokens` includes it.
- `llm.anthropic` defaults to API version `2026-10-21`. That version rejects
  `temperature` and `topP`, so the client throws if either is set; set
  `apiVersion: "2023-06-01"` to keep using them.
- Anthropic and Bedrock `chat` results include `blocks`, the reply's content
  blocks. Sending them back as `{role: "assistant", blocks}` keeps signed
  thinking blocks intact across tool turns.
- `llm` HTTP errors raise `llm.LlmError`, a `RuntimeError` subclass with
  `status`, `errorType`, `retryable`, `retryAfterMs`, `requestId` and `body`.
  `catch (RuntimeError e)` still catches them.
- `llm` clients retry 408, 409, 429, 5xx and refused or reset connections,
  twice by default, with exponential backoff that honours `retry-after`. Set
  `maxRetries: 0` to turn this off. Timeouts are not retried.
- `llm` usage always has `inputTokens`, `outputTokens`, `cacheReadTokens`,
  `cacheWriteTokens`, `reasoningTokens`, `totalTokens` and `raw` (the
  provider's usage object). Anthropic cache reads and writes, and OpenAI
  reasoning tokens, are now reported.
- `llm` `chatStream` reads streams as standard server-sent events, with a
  blank line ending each event. A server that separates events with single
  newlines is no longer understood.
- The bundled Claude Code skill and the single-page agent reference
  (`AGENTS.md`) are rewritten for this release. They cover every
  standard-library module, add signature cards for the most used modules and
  recipes for common tasks, link each topic to its manual page, and correct
  error classes and examples that did not work. Their examples now run on both
  backends in the test suite.
- `web.http` cookie helpers (`withCookie`, `withCookieOptions`, `deleteCookie`,
  and the `Response` wrapper's `cookie` / `cookieOptions`) add `SameSite=Lax`
  unless `sameSite` is set, and raise `ValueError` for a name that is not an
  RFC 6265 token, a value containing `;`, `,`, whitespace, `"`, `\` or control
  characters, a `path`, `domain` or `sameSite` containing `;` or control
  characters, or a non-integer `maxAge`. Encode cookie values yourself.
- `web.session.withSession` signs an expiry into the session token (`ttl`,
  default 3600 seconds) and sets the cookie with `Path=/`, `Max-Age`,
  `HttpOnly`, `SameSite=Lax`, and `Secure` when the optional `request` is
  HTTPS. `session` reads an expired token, or one written by an earlier
  release without an expiry, as no session.
- `web.auth` CSRF tokens expire (`ttl`, default two hours) and can be bound to
  a value such as the session id: `csrfToken`, `withCsrf` and `verifyCsrf`
  (and the `web.forms` wrappers) take optional `ttl` and `binding` arguments.
  `verifyCsrf` rejects tokens without an expiry, including ones issued by an
  earlier release.
- `web.middleware.cors` and `corsCredentials` take an optional `maxAge` sent
  as `Access-Control-Max-Age` on preflight answers. `corsCredentials` raises
  `ValueError` for origin `"*"`.

### Added

- `mcp` module: Model Context Protocol servers and clients. A typed function
  becomes a tool with its input schema, description and output schema taken
  from its signature and doc comment; a parameter typed `mcp.Context` reports
  progress, sends log messages and sees cancellation. Servers also offer
  resources, URI templates and prompts, speak the `2026-07-28` and
  `2025-11-25` protocol revisions, and serve over stdio (`serveStdio`) or
  Streamable HTTP (`httpHandler` to mount on a route, `serveHttp`), with
  bearer-token authentication and protected-resource metadata.
  `mcp.connect` connects to a server as a child process or by URL, and
  `client.llmTools()` hands its tools to an `llm` conversation.
- `reflect.functionName(fn)` returns the declared name of a function or
  method, and `null` for an anonymous function.
- `llm` request options translated per provider: `effort`, `thinking`,
  `cache`, `toolChoice`, `stop` and `responseFormat`. An option a provider
  cannot honour throws before the request is sent.
- `llm` `extra` (deep-merged into the request body) and `headers` (extra
  request headers, signed on Bedrock) reach the provider unchanged.
- `llm` `timeoutMs` can be set per call, overriding the client's.
- `llm` `chatStream` returns the same result as `chat` (`toolCalls`, `blocks`,
  thinking, usage), so streaming works with tools. The callback still receives
  text; the new `onEvent` option receives typed events (`text`, `thinking`,
  `tool_input`, `block_start`, `block_stop`, `usage`).
- `llm.bedrock` `chatStream` streams Claude models through
  `InvokeModelWithResponseStream`.
- `llm.bedrock` chats with every Bedrock chat model: Claude models keep the
  Anthropic Messages schema, and other models (Nova, Llama, Mistral, Cohere
  and others) use the Converse API, including tools, cache points, images
  and streaming. The `api` option (`"messages"` or `"converse"`) chooses
  explicitly.
- `llm.bedrock` finds AWS credentials without `accessKey` and `secretKey`:
  environment variables, the shared `~/.aws` files (`AWS_PROFILE` or the
  `profile` option), ECS container credentials and EC2 instance metadata
  (IMDSv2). Temporary credentials are renewed before they expire, and
  `region` falls back to `AWS_REGION`, `AWS_DEFAULT_REGION` and the profile.
- `llm.bedrock` `inferenceProfiles()` lists inference profiles, and an error
  for a bare model id that needs one names the profile ids to use.
- `llm.openai` accepts no `apiKey` with a custom `endpoint`, for local
  OpenAI-compatible servers; no `Authorization` header is sent then.
- `llm.anthropic` `countTokens`, Message Batches (`submitBatch`,
  `batchStatus`, `batchResults`, `cancelBatch`) and the Files API
  (`uploadFile`, `fileInfo`, `listFiles`, `deleteFile`, `downloadFile`).
  Batch requests are translated like `chat`, and batch results come back
  in `chat`'s shape. `llm.bedrock` `countTokens` counts Claude requests.
- `llm` tools with a `type` (server tools such as web search, web fetch and
  code execution, or OpenAI's hosted tools) are sent unchanged. Results
  carry the code execution `container` id, and the `container` option sends
  it back when resuming a `"pause_turn"` reply.
- `llm.tools` derives tool definitions from functions: a JSON Schema from the
  parameter types and defaults, descriptions from the doc comment and its
  `@param` lines, and `@llm.tool(name, description)` to override them (also
  under an import alias).
- `llm.conversation(client, opts).run(input)` runs the model and the tools
  it calls until it is done: arguments are validated and converted to the
  declared types, failures go back to the model as error tool results, and
  `maxTurns`, `stopWhen`, `onEvent` and a `price`/`maxCost` budget control
  the loop. History and usage carry across runs.
- A conversation tool dict can carry a `handler`, a
  `func(dict<string, any> args): any` that receives the validated arguments
  dict unconverted, for tools described only by a JSON Schema.
- `llm.fake` is a scripted `Client` for tests (`llm.textTurn`,
  `llm.toolTurn`) that records every request.
- A `{role: "tool"}` message with `isError: true` is sent as a failed tool
  result (`is_error` on Anthropic, `status: "error"` on Converse).
- `models()` includes `contextWindow` and `maxOutputTokens` where the
  provider's listing has them (Anthropic, and the context window from
  OpenAI-compatible servers that list it).
- `llm` `azure` provider for Azure OpenAI: the v1 API by default, deployment
  paths and Chat Completions with `apiVersion`, and an API key or a
  Microsoft Entra ID token (a string, or a function called per request). Endpoint and key fall back to
  `AZURE_OPENAI_ENDPOINT` and `AZURE_OPENAI_API_KEY`.
- `llm` `gemini` provider for the Gemini API: chat and streaming, function
  tools with thought signatures kept in `blocks`, `toolChoice`,
  `responseFormat`, `effort` and `thinking`, image analysis, embeddings, and
  `models()` with context and output limits.
- `llm` `vertex` provider for Vertex AI: Claude models in the Anthropic
  Messages format (with `countTokens`) and other models through
  `generateContent`. Credentials follow Application Default Credentials
  (service account keys, `authorized_user` files, the gcloud file and the
  metadata server), renewed before they expire.
- `llm.LlmError.errorType` holds Google's error status (such as
  `RESOURCE_EXHAUSTED`).
- `http` `StreamResponse.nextEvent()` reads server-sent events as
  `{event, data, id}`, and `nextAwsEvent()` reads AWS event-stream messages as
  `{headers, payload}`, verifying their checksums.

- Typed callables: a function type can spell out its signature,
  `func(int x, string sep): bool`, anywhere a type goes. Functions, arrows,
  bound methods, `__invoke` objects, stdlib functions and native built-ins
  passed, assigned or returned there are checked against it statically and at
  run time, with `instanceof` and `as` using the same rule. A mismatch names
  the passed function's signature: `got func(string): int`.
- An untyped arrow takes its parameter types from a signature-typed slot in
  the same module: an argument, a typed variable or field, a parameter
  default, a `return`, a collection write and an element of a collection
  literal.
- Parentheses group part of a type: `(func(int): int) | string`,
  `A & (B | int)`, `(int | string)[]`, `?(int | string)[]`. An alias of a
  function type can be a union member (`IntFn | string`); it was read as a
  function returning `int | string`.

### Fixed

- A typed declaration whose dict literal spreads another dict, such as
  `dict<string, int> copy = {...counts};` or `list<dict<string, int>> l = [{...d}];`,
  was rejected as if the spread source were a single value. Each spread source
  is now checked against the declared dict type.
- An untyped arrow passed to a list callback such as `map` or `filter` is
  typed when the element type contains `any`, as in `list<dict<string, any>>`,
  or is a union such as `list<int | string>`. These were rejected with
  "arrow parameter needs a type here".
- `reflect.parameters` and `reflect.returnType` resolve imported type aliases
  the same way on the VM and the evaluator. The evaluator reported a
  `from`-imported alias of a class, interface or enum by its local name, and
  the VM reported an imported alias in a return type unresolved.
- An untyped arrow passed to `reduce`, `scan` or `zipWith` is typed when the
  other argument is passed by name, in either order:
  `xs.reduce(initial: 0, combine: (sum, x) => sum + x)` was rejected.
- The body of an arrow whose parameter types are inferred is now checked before
  the program runs, as it is when the types are written: `geblang check`
  accepted `[1].map((n) => n.upper())` and the error appeared only at run
  time, after earlier statements had run.
- An untyped arrow passed to a list method called on the result of another
  list method is typed: `xs.sorted().map((n) => n * 2)` and
  `xs.filter((n) => n > 1).map((n) => n + 1)` were rejected. List methods that
  return the receiver's elements, such as `filter`, `sorted` and `push`, keep
  the element type, so assigning the result to a list of another type is also
  an error before the program runs.
- `llm` AWS credentials treat an empty `accessKey`, `secretKey` or
  `sessionToken` option as not set, so resolution goes on to the environment,
  shared files and instance roles instead of signing with empty keys.
- On API version `2026-10-21`, Anthropic and Vertex AI clients also throw
  before sending when `extra` sets `temperature`, `top_p` or `top_k`; the
  API answered those with HTTP 400.
- `llm.anthropic` `models()` reads every page of the listing; it returned
  only the first 20 models. Entries now include `createdAt`.
- `llm` no longer throws away a reply that stops partway through a tool call.
  The reply keeps its text, usage and blocks; the call's `arguments` is `{}`
  and `invalidArguments` holds the raw text. A conversation answers such a
  call with an error result instead of running the tool.
- On the VM, an error raised by a native class method kept its class but
  lost fields such as `line` or `fields`.
- A function or lambda passed to a list method such as `map`, `filter` or
  `sortBy` ran several times slower than it should in any module that
  declares a class with methods. It now takes the same fast path as in a
  module without classes.
- `llm.bedrock` signs model ids containing `:` (such as
  `meta.llama3-70b-instruct-v1:0`) and ARNs correctly; AWS rejected their
  signatures.
- `llm.openai` `chatStream` follows `chat`'s API choice: on
  `https://api.openai.com` it streams from the Responses API, which current
  models require for tools.
- `llm.openai` sends `maxTokens` to `https://api.openai.com` as
  `max_completion_tokens` (Chat Completions) or `max_output_tokens`
  (Responses); `max_tokens` failed with HTTP 400 on current models. Custom
  endpoints still receive `max_tokens`.
- OpenAI `chat` results include `refusal` when the model declines.
- `llm` `chatStream` reports usage: Anthropic from its stream events, OpenAI
  on `https://api.openai.com`. It was always zero.
- `geblang test` runs test classes declared with `export`. They were skipped
  without a warning, so a file of exported test classes reported no tests.
- An object whose class, a parent class, or its interface type declares
  `__invoke` is accepted as an argument for a `func`, `function` or `callable`
  parameter. Passing one to a function, constructor or method was rejected at
  compile time and by `geblang check`, though it worked as a variable or field.
  On the VM an overload set with both a `func` parameter and the object's class
  now reports the call as ambiguous, as the evaluator already did.
- On the VM, a call to `io.println`, `io.print` or `io.stdoutWrite` used as a
  value, such as an arrow body `(x) => io.println(x)` or
  `return io.println(x)`, failed with "stack underflow" from its second
  call. It now yields `null`, as on the evaluator.
- An untyped arrow passed to a list method is typed when the list comes from
  a method of a class declared in the same module, such as
  `shelf.add("a").all().map((s) => s.upper())`, including through a `let`
  holding the result and inherited methods. It was rejected.
- An untyped arrow over a field of a generic class instance, such as
  `box.items.map((s) => s.upper())` on a `Box<string>`, takes the field's type
  with the instance's type arguments filled in; it failed at run time with
  "expects T". On a generic class written without type arguments it is now
  an error asking for the type.
- A field initializer of a generic class resolves the class's type parameters
  against the instance being built: a function such as
  `func ident = (T item) => item;` checks its argument against `T`, and
  `5 instanceof T` uses the binding, including in inherited and imported
  ancestors. The evaluator rejected every argument with "expects T"; the VM
  accepted any argument and treated `instanceof T` as true.
- In a type that mixes `&` and `|`, `&` binds tighter on both runtimes, as
  documented: `A & B | int` means `(A & B) | int` for parameters, returns,
  fields, variables, collections, `instanceof`, `match` patterns, aliases and
  generic constraints (`<T implements A & B | C>` now accepts a `C`). The
  evaluator read it as `A & (B | int)`, and a call to such a function imported
  from another module was rejected at compile time.
- A union type at the start of a statement, such as `int | string v = 5;`,
  declares a variable. It was a syntax error.
- In a generic method that declares its own type parameter with the same name
  as its class's, such as `func probe<T>(...)` in `class Holder<T>`, the body's
  `list<T>` locals, `instanceof T`, `Wrap<T>(...)` and closures now use the
  method's `T` under `geblang test --runtime=evaluator` and `--disable-vm`, as
  they already did on the VM.
- `web.middleware.cors` and `corsCredentials` answer a CORS preflight
  (`OPTIONS` with `Access-Control-Request-Method`) with `204` and the CORS
  headers; it got the router's `405` or `404` unless an `OPTIONS` route
  existed.
- `web.session.RedisSessionStore.load` rejects a session-id cookie that is not
  a 64-character lowercase-hex id before building the Redis key, and reads a
  stored value that is not a JSON object as no session instead of throwing.
- `web` routing adds `routePath` to each request: the path the router matched
  on, with no trailing slash (except for `/`). A middleware guard written
  against `routePath` also covers `/admin/` and `/admin//`, which the router
  already matched to `/admin`. The raw `path` is unchanged. It is
  `req.routePath` on `http.Request` and `routePath()` on `web.http`'s
  `Request` and `Context`.

## 1.50.1

### Fixed

- `complex.Complex`, `stats.Distribution`, `strbuilder.StringBuilder`,
  `secureRandom.SecureRandomSession`, `http.StreamResponse`, `onnx.Session`
  and `browser.Browser`/`Context`/`Page` can be used as type annotations;
  before, each was rejected with `has no exported type`.
- The editor catalog now names the `strbuilder` handle `StringBuilder`, its
  runtime type, and types the low-level `websocket` connection as the `int`
  handle it is; `web.websocket.Connection` is the connection class.
- `geblang check` reports a call to a method that `process.Result`,
  `process.Process` or an `http` client object does not have, for example
  `r.ok()` instead of `r.isOk()`. Results of `process.run`, `process.start` and
  the `http` constructors are typed as those classes.
- On the VM, calling a missing method on a native result object reports
  `unknown method Result.ok` instead of the misleading `unknown class Result`.
- A native class type written through an import alias (`p.Result` after
  `import process as p;`) is the same type as `process.Result` in
  `geblang check`.
- `sys.homedir()` follows `HOME` (`USERPROFILE` on Windows), like other tools,
  and falls back to the account's home directory only when it is unset.
- `geblang check` and `geblang fmt` skip `vendor/` and hidden directories when
  walking a directory; naming one directly still includes it. An unknown
  `geblang fmt` option is now an error instead of being read as a file name.
- A bundled binary rebuilt in place removes its previous extraction from the
  temp directory on its next start, instead of leaving it for 30 days. Each
  extraction records the path of the binary that last used it; one still
  locked by a running instance is kept.
- A bare name in a `match` case that holds a value (a constant, variable,
  parameter, static constant or imported constant, as in `case RED` or
  `case report.REQUEST_CHANGES`) now matches by equality like a literal. It was
  previously read as a type name and never matched. Unions and or-pattern
  alternates follow the same rule, so `case RED | GREEN` and
  `case "x" | RED | GREEN` work, and a class used as an alternate after a
  literal (`case "x" | Shape`) now matches its instances.
- A `case` name that is neither a type nor a value, or an enum variant the enum
  does not declare, is now an error in `geblang check`, `run`, `test` and
  `build`. It previously compiled and silently never matched.
- A variant with a payload named without a call (`Result.Ok`) is now its
  constructor function on the VM, as it already was on the evaluator; it
  previously failed with "requires arguments".
- An unknown escape in a double-quoted string, such as `\x1b`, `\u0000` or
  `\d`, is now a compile error that suggests `\u{...}` or `\\`. It was
  previously kept as literal backslash text, so code that looked right was
  silently wrong. Single-quoted strings are unchanged.
- `\0` (NUL) and `\'` now decode as documented; they were previously kept as
  backslash text.
- `\$` is now a literal `$` that never starts an interpolation, so `"\${x}"`
  is the text `${x}`. A `\${...}` in a string that also interpolated
  elsewhere was previously interpolated with a stray backslash.
- A string with a bad escape now reports one error instead of a cascade of
  follow-on parse errors.
- A `?:` condition now narrows its branches when the result is assigned,
  returned, yielded or written to a field, so
  `string base = (xdg != null) ? xdg : "/fallback";` is accepted, and so is
  `(name == null) ? "anonymous" : name`. Both were previously rejected as
  `cannot assign ?string to string`.
- `x is null` and `x is not null` now narrow a nullable variable exactly like
  `x == null` and `x != null`, in `if`/`else`, early-return guards and `?:`.

- `cli.style` now throws `ValueError` for an option it cannot apply: an
  unknown colour, an unknown option key, or a style flag that is not a bool.
  A numeric colour or a misspelt key was previously ignored silently.
- `assertThrows` and `assertThrowsOf` accept a class as the callable on both
  backends, asserting that constructing it throws, and both reject a
  non-callable first argument with the same error. On the VM a non-callable
  or a class previously made the assertion pass without running anything; the
  evaluator rejected classes.
- `geblang check` rejects a non-string message argument to `assertThrows` and
  `assertThrowsOf`, such as `assertThrows(ValueError, fn)` with the arguments
  swapped.
- `cli.style` accepts the documented `"default"` colour for `fg` and `bg`; it
  previously threw.

### Added

- `geblang fmt` accepts directories and formats every `.gb` file under them at
  any depth. `geblang fmt --check` lists unformatted files without changing
  them and exits 1 if there are any.
- `cli.isTerminal(stream)` checks `"stdout"`, `"stderr"` or `"stdin"`; with no
  argument it still checks stderr.
- `cli.parseArgs`, `cli.command` and `args.parse` accept attached short-option
  values (`-cVALUE`, `-n5`, `-c=VALUE`) and grouped short flags (`-vx`,
  `-vcVALUE`). These tokens were previously treated as positional arguments.
- `\e` escape for ESC (code point 27), the same as `\u{1B}`.
- `cli.style` `fg` and `bg` accept a 256-colour palette index (`0`-`255`) or a
  `"#rrggbb"` 24-bit colour, as well as a colour name.

## 1.50.0

### Changed

- Long-running programs return memory sooner. Idle VMs kept for
  cross-module calls are released after about 10 seconds without use, and
  the background memory sweeper now checks every 10 seconds (was 30) with a
  16 MB threshold (was 64), skips checks while the program is busy
  collecting, and sweeps on the first quiet checks after a burst. On a small
  web app, resident memory 30 seconds after a 50-client burst fell from about
  160 MB to about 56 MB.
- The VM pools keep at most 32 idle wrapper VMs per call shape and 128 idle
  workers per module (were 64 and 256).
- Wrapper VMs for cross-module callbacks and decorated calls share one copy
  of their module's code instead of each holding its own. On a small web app,
  peak resident memory fell from about 225 MB to about 180 MB under 50
  clients and from about 162 MB to about 140 MB under 10, with unchanged
  throughput.
- A run without a bytecode cache releases the parsed imports used by its
  static checks once the program's imports have loaded, about 33 MB on a small
  web app. A later import re-reads what it needs.
- The 32 MB heap reservation shrinks to 16 MB when the program starts an HTTP
  server or TCP listener, and is released once the program's live data passes
  64 MB. A small web app's peak resident memory under 50 clients fell from
  about 365 MB to about 312 MB, at 3 to 5% lower throughput at that load;
  `GOGC` and `GOMEMLIMIT` still turn the reservation off.
- Each module keeps one prepared function table instead of two, about 1.8 MB
  less on a small web app.
- Native module signature tables, Markdown renderers and locale data are
  built on first use instead of at startup. The `geblang` binary is about
  11 MB smaller (76 MB to 65 MB), and a hello-world script allocates 0.8 MB
  less at startup and peaks about 1.7 MB lower in resident memory.
- A binary that uses its embedded standard library no longer copies the
  whole library into memory at startup to check its cache, about 600 KB less
  allocated per run.

## 1.49.1

### Fixed

- A private in-memory SQLite database (`:memory:`, `file::memory:`,
  `mode=memory`, `sqlite::memory:`) no longer loses its tables when
  `maxIdleConns: 0`, `connMaxLifetimeMs` or `connMaxIdleTimeMs` is set, or when
  `configure()` raises `maxOpenConns`. Its pool keeps its single connection
  open and ignores those options.
- In-memory and temporary SQLite databases, private or shared-cache, now honour
  the `foreignKeys`, `txLock`, `cacheSizeKb` and `tempStoreMemory` options on
  every connection. They were silently dropped for private in-memory
  databases. `wal`, `synchronous`, `mmapSizeMb` and `busyTimeoutMs` do not
  apply to these databases and are ignored.

## 1.49.0

### Added

- `http.CookieJar.receiveCookies(url, headers)` stores response cookies from
  header dictionaries, including expiry, deletion, domain, path and Secure
  handling, without making a network request.
- Field, parameter, constructor and return reflection report `valueClass`,
  the class of `V` in `dict<K, V>`, resolved in the declaring module.
- `MissingFieldError`, a `ValueError` raised by `json.parseAs` for omitted
  required fields; `e.fields` lists every missing path, such as
  `["name", "home.city", "stops[0].city"]`.
- JSON parsing functions take an optional options dict:
  `{"allowDuplicateKeys": true}` keeps the last value of a repeated key, and
  `json.parseAs` also accepts `{"allowMissingFields": true}`.
- `geblang check` checks arguments to intersection-typed (`A & B`) parameters:
  a value must satisfy every member, for functions, methods, constructors,
  named arguments, imported calls and aliases.
- `geblang check` keeps generic bindings through method return types, so
  `Basket<Product>().add(...)` stays `Basket<Product>` across chained,
  static, inherited and imported calls and fields typed `T`.
- Built binaries remove extraction directories in the temp path that no run
  has used for 30 days. A directory in use by a running
  instance is never removed.
- `db.connect(url)` and `db.Connection(url)` open a connection from a database
  URL (`sqlite:PATH`, `sqlite:///ABS`, `sqlite::memory:`, `postgres://`,
  `postgresql://`, `mysql://`), and the options dict accepts a scheme URL under
  `url`. Pool options, and SQLite tuning options on `sqlite:` URLs, can be set
  in the URL query; a dict key wins over the URL. URL errors raise `ValueError`
  with the password masked. `postgresql` is accepted as a driver name.
- `sys.unsetenv(name)` removes an environment variable, so `sys.getenv`
  returns `null` and `dotenv.apply` sets it again. Removing a variable that is
  not set is not an error.
- `redis.connect` takes a `tls` option (the `rediss://` connection style):
  `true`, or a dict with `verify`, `caCerts`, `caCertsOnly`, `clientCert`,
  `clientKey` and `serverName`. An unverifiable certificate raises `TlsError`.
  `timeoutMs` now also bounds the connect and TLS handshake.
- `net.connectTcp(address, opts)`, `net.dial` and `sockets.dial` accept the
  same `tls` dict (previously `net.dial` and `sockets.dial` took only
  `tls: true`), and `net.connectTcp` takes `timeoutMs` as a connect timeout.
- `web.session.storeFromConfig` with the `redis` driver and an `address`
  accepts `tls` and `timeoutMs`, passed to `redis.connect`.
- `async.net.connectTcp(address, opts)` takes the same `tls` and `timeoutMs`
  options as `net.connectTcp`.
- The `stomp` / `activemq` messaging driver takes a `tls` option (`true` or
  the `sockets.dial` TLS dict) to connect to a broker's STOMP-over-TLS port.
- The `sqs` and `sns` messaging drivers and the `bedrock` LLM provider take a
  `sessionToken` option for temporary AWS credentials, sent as the signed
  `X-Amz-Security-Token` header. The `sns` driver also takes an `endpoint`
  option.
- `__clone` copy hook: a class may declare `func __clone(): void` or
  `func __clone(ClassName original): void`, run on every object `clone.deep`
  and `deepCopy()` copy, once each and children first, after the whole value
  is copied. The copy is writable inside the hook even when `@immutable`, and
  throwing refuses the copy. `geblang check` rejects other signatures.
- `reflect.resolveClass(scope, typeName)` resolves a class name as written in
  the module that declares a function, method, class or instance: bare,
  `from`-imported, import-alias-qualified (`t.Task`) or module-qualified
  (`app.tasks.Task`). It returns `null` for type syntax such as `Page<t.Task>`,
  primitives, interfaces, enums and unknown names.
  Like a plain reference, it sees a class only once its declaration has run.
- `reflect.typeParameters(target)` returns the type-parameter names a class
  or interface declares, in declared order (`class Pair<V, K>` gives
  `["V", "K"]`), or `[]`; an instance answers for its class. Constraints are
  not included.
- `reflect.parentType(class)` returns the extends clause as written, type
  arguments included (`repository.CursorPage<Item>`), or `null`; the names in
  it resolve with `reflect.resolveClass` using the class as scope.
- `reflect.resolveEnum(scope, typeName)` resolves an enum name with the same
  scopes and name forms as `reflect.resolveClass`, including the rule for
  declarations that have not run yet, or returns `null`.
- `reflect.enumCases(enum)` lists an enum's variants in declared order as
  `{name, value, fields}` dicts (`value` is the backing value or `null`,
  `fields` the payload types as written), and `reflect.enumBacking(enum)`
  returns `"int"`, `"string"` or `null`. Both accept a variant for its enum.
- `json.parseAs`, `yaml.parseAs`, `toml.parseAs` and `xml.parseAs` fill a
  field typed as an enum, a list of one or a dict of one from the backing
  value of a backed enum or the case name of an unbacked one. An unknown
  value raises an error naming the class, field and enum.

### Changed

- `frequencies` and `groupBy` (list methods and `collections` functions)
  return dicts whose keys follow the order each distinct value or key is
  first seen. Keys were previously sorted by an internal key, so
  `[10, 2].frequencies()` gave `{10: 1, 2: 1}` only by string order, and
  mutable instances came out in memory-address order, which could differ
  between runs.

- `json.stringify`, `json.write`, `yaml.stringify`, `toml.stringify` and
  `xml.stringify` write an enum variant as its backing value, or its case
  name when the enum is unbacked, alone or nested in lists, dicts and
  instances; they previously raised `does not support`. A variant carrying
  data still raises, now naming the enum and case.

- `json.parse`, `json.tryParse`, `json.parseAs`, `json.validate`,
  `json.validateDetailed`, `dataframe.fromJson`, HTTP request and response
  `json()` and JWT decoding reject an object that repeats a key. The error
  names the key and points at the repeat.
- JSON numbers follow RFC 8259: a leading zero (`01`), a bare `-`, or a
  missing fraction or exponent digit (`1.`, `1e`) is a parse error, and
  `json.validate` agrees with `json.parse`.
- `json.parseAs` raises `MissingFieldError` when the JSON omits a field that is
  neither nullable nor defaulted, including fields of nested objects and list
  or dict elements.
- `json.stringify` rejects unknown option keys.
- `list.averageBy` always returns a decimal (null for an empty list); float
  keys are averaged as decimals and a non-finite key raises `ValueError`.
- `clone.deep`, `deepCopy()` and `store.Store` snapshots keep an instance's
  immutability: a copy of an `@immutable` or frozen instance is frozen, and
  set-once fields stay locked. Frozen collections still copy unfrozen.
- `geblang test` runs in its own temp directory (`TMPDIR`, and `TMP`/`TEMP` on
  Windows), removed when the run ends, pass or fail. A directory left by a
  killed run is removed by a later run.
- A built binary keeps its bytecode cache in `.geblang-cache/` inside its
  extraction directory instead of the working directory, so running it no
  longer creates `.geblang-cache/` where it is started. The cache is removed
  with the extraction.
- The message for a `sys.exit` that surfaces as an error reads `exited with
  code N` on both runtimes.
- A destructor that calls `sys.exit` during the end-of-program sweep sets the
  exit status, silently, and the remaining destructors still run; the last
  such call wins. A program that already ended non-zero keeps its status.
  Previously the sweep printed a `RuntimeError` and the program exited 0.
- A test class whose constructor calls `sys.exit` fails its tests with
  `constructor: called sys.exit(N)` on both runtimes; the other classes and
  files still run. It used to end the test file and, without `--jobs`, the
  whole run.
- Referring to a module by its own name inside that module reports `module X
  cannot refer to itself by name; call its own functions directly` instead of
  `unknown bytecode name X`.
- A `FatalError`, including exceeding the maximum call depth, skips `catch`,
  `finally`, `with` cleanup, deferred calls and the cleanup of generators an
  interrupted `for-in` loop was walking, on both runtimes. The evaluator ran
  `finally` blocks and deferred calls; the VM ran deferred calls for a thrown
  `FatalError`.
- A test class whose constructor throws fails each affected test with
  `constructor: <error>` instead of ending the test file; `setupClass` and
  `teardownClass` do not run when the shared instance cannot be built.
- Without `--jobs`, a test file that fails to parse, import or run its
  top-level code no longer ends `geblang test`: the other files run and the
  summary is printed, and the run exits unsuccessfully.
- A destructor that calls `sys.exit` at the end of a test file fails that file
  with `destructor for X called sys.exit(N)`; its test results still count and
  the other files run. It used to end the run, or with `--jobs` drop the file's
  results.

- An error or `sys.exit` raised by a generator's cleanup (`finally`, `with`
  cleanup or a deferred call) while it is closed, by `close()` or by a
  `for-in` loop that stops early, propagates from the close or the loop on
  both runtimes instead of being dropped.
- A test file without test classes runs its top-level code, so an error or
  `sys.exit` there fails the file. Only `--class` skips such files.
- Channel `send`, `recv`, `for-in` over a channel and `select` are
  cancellation points on both runtimes. A cancelled task raises
  `CancelledError` there, before any closed-channel result, and never takes or
  hands over a value. `trySend` and `tryRecv` are unaffected.
- Closing a channel no longer waits for a blocked `send`; the blocked value is
  still delivered to a receiver before the channel reports its end.
- Every deferred call of a function runs even when an earlier one throws, on
  both runtimes. The first error is raised once they have all run. An error
  already leaving the function, or a `sys.exit` in progress, takes precedence
  over errors thrown by deferred calls, so the exit keeps its code. A deferred
  `FatalError` still stops at once.
- `geblang test` counts a test file that fails to parse, import, run its
  top-level code or finish as one failed test in the summary's `total` and
  `failed`, and `--format teamcity` reports it as a failed test named after the
  file.
- `dotenv.parse`, `dotenv.load` and `dotenv.loadAndApply` reject a line that
  is not blank, a `#` comment or `KEY=VALUE` (with optional `export `), and a
  key that is empty or contains whitespace, with a `ValueError` such as
  `dotenv: .env: line 3: expected KEY=VALUE`. The line's text is not included.
  A file with such lines, which loaded before with those lines skipped, now
  fails.
- Calls into functions and methods of imported modules, and bound-method
  callbacks passed to list methods such as `map`, `filter` and `sort`, are
  faster on the VM.
- Method and static calls assigned to typed variables, instance field and
  module variable reads, and typed collection casts are faster on the VM.
- Object construction and instance field writes are faster on the VM, most
  for classes whose fields have constant defaults.
- Calls to functions and methods without type parameters, generators or
  variadic parameters enter faster on the VM.
- Programs that import many modules start faster, from a warm bytecode cache
  and on a first run: each imported source file is read and fingerprinted
  once per run, and its import list is collected once. On a first run each
  imported module is also parsed one time fewer, untyped variables that are
  never reassigned compile with less work, and cached modules are checked for
  freshness without decoding them. Editing
  an imported module, or adding one that takes precedence on the search
  path, still invalidates the cached modules that depend on it.

### Fixed

- A transaction whose `begin(timeoutMs)` deadline passed and that the program
  never committed or rolled back no longer fails the program at exit with
  `sql: transaction has already been committed or rolled back` under
  `--disable-vm`. Both runtimes now close it silently and exit 0.
- An untimed connection call (`exec`, `query`, `queryOne`, `begin`,
  `prepare`, `migrate`, and statement calls) that could only get a connection
  held by an open transaction of the same task throws `RuntimeError` naming
  the call and `maxOpenConns`, instead of waiting forever. This covers a
  private `sqlite::memory:` database, which has one connection. Waits that
  another task can end by committing still wait, and timed calls still throw
  `TimeoutError` at their deadline.

- On the VM, a function read back from a `store.Store` (directly, or inside a
  dict or list stored there) accepts named arguments, as on the evaluator.
  `s.set("t", top); s.get("t")(1, y: 2)` raised an error naming a `Store`
  method instead of calling `top`. Defaults, variadics, spreads, parameter
  types and error messages behave as before the round trip, for top-level,
  anonymous, nested and imported functions and method values.
- On the VM, a server handler read back from a `store.Store` and passed to
  `http.serve`, `http.listen` or `net.serve` runs isolated per request, as on
  the evaluator, instead of sharing its captured state across requests.
- On the VM, a named function declared inside another function, passed as a
  value, is accepted as a callback by `http.serve`, `http.listen` (including
  its `onError` option), `net.serve`, `sys.onSignal`, `http.stream`,
  `websocket.upgrade` and `watch.start`, as on the evaluator; these raised
  "handler must be a function" while an anonymous function worked. This
  covers one returned from an imported module or a method, decorated or not.
- On the VM, a reflect error for a class or function passed by name reports
  it as `class` or `func`, as on the evaluator, instead of `reflectTarget`;
  for example `reflect.typeBindings(Box)` now ends in `got class`.
- On the VM, `reflect.isBuiltin` and `reflect.constructors` raise for a
  function or method, as on the evaluator, instead of returning `false` and
  `[]`.
- On `--disable-vm`, a parameter, field or return type written with a
  multi-part module name (`app.tasks.Task` after `import app.tasks;`) now
  reports its `class` from `reflect.parameters`, `reflect.fields` and
  `reflect.returnClass`, as on the VM; it was `null`.
- The `bedrock` LLM provider signs requests for the host it calls, so an
  overridden `endpoint` or `controlEndpoint` (a proxy or VPC endpoint) is
  accepted; it previously signed the regional AWS host and the signature
  never matched. A path prefix on either endpoint is signed too.
- A failed database connection no longer quotes the password. A PostgreSQL
  connection string with a `password=` query parameter, opened with
  `db.connect(driver, dsn)`, could be echoed by the driver's error; any
  password a driver error repeats is now replaced with `xxxxx`. A malformed
  database URL is reported without quoting it, so a password with an
  unescaped `?`, `/` or `#` no longer appears in the message.
- In a double-quoted `.env` value, `\\` is read as one backslash before other
  escapes, so `A="x\\ny"` gives the four characters `x\ny` instead of `x\`
  followed by a newline.
- A SQLite path starting with `//`, or containing `#` or `%`, opens the file
  it names. Such paths were read as URI parts: `//tmp/app.db` failed with
  `invalid uri authority`, and `#` or `%XX` changed the file name.
- The result of a function, method or function literal without a return
  annotation can be passed to typed parameters, assigned to typed variables and
  returned from typed functions, and is checked at run time. Such calls
  previously failed with `no matching overload`.
- On the evaluator, a value of the wrong type for a constructor parameter in
  `json.parseAs`, including `@dataclass` constructors, raises the same
  `TypeError` naming the parameter as the VM.
- On the VM, an error caught inside a bound method passed to `map`, `filter`,
  `sort` or another higher-order method lists every caller frame, as on the
  evaluator. The frames stopped after the method with `<top level>` at line 0
  when the method's class was declared in the module making the call.
- `assertThrowsOf` on the VM accepts a built-in error class value such as
  `ValueError`, and matches parents declared in another module.
- A mismatched argument to an imported single-signature function reports
  `X expects T for parameter 'p', got U`, and class and interface parameters
  of imported functions are checked.
- `sumBy` documentation and editor hints state its result type: `float` when
  any key is a float, otherwise `int` for a whole sum and `decimal` for a
  fractional one.
- A nullable argument passed to a method, static method, constructor or generic
  receiver method is accepted wherever its non-null type is, as for functions;
  only an actual null fails, at run time. A nullable argument for an `any`
  parameter is no longer rejected.
- A method with a single signature reports an argument mismatch in the
  function form, for example `Stack.push expects int for parameter 'item', got
  string`.
- On the evaluator, `clone.deep`, `store.Store` snapshots and collection
  `copy()` keep each instance's class, so `reflect.class(copy) == Class` and
  static fields are shared, matching the VM.
- `?T` accepts null on the evaluator when `T` is bound to a union or
  intersection, such as `Box<int|string>`, in fields, parameters, returns,
  `list<?T>` and `dict<K, ?T>`, matching the VM.
- Static checking of method arguments preserves a receiver's generic bindings,
  including imported and inherited methods, named arguments and nested generic
  types. Known mismatches are rejected before execution instead of waiting for
  a runtime type error.

- Evaluator Store snapshots and `clone.deep` preserve class decorators,
  user-defined class identity and class policies, including on imported and
  inherited classes.
- URL module signatures describe `url.parse` as returning a dictionary and
  `url.stringify` as accepting one, matching their runtime behavior. Use
  `url.URL` for URL objects and method chaining.

- Static checking no longer resolves a class through a native module alias
  to a same-named class in a source module. With `import store as kv;` and
  `import app.store as store;`, `kv.Store` keeps the native class's methods
  in `geblang check`, `geblang run` and `geblang build`; `from store import
  Store` behaves the same. This was a regression in 1.48.0.
- Documentation site search finds terms in level-four subsections and in the
  later parts of long sections.
- `reflect.classes()` on the evaluator (`--disable-vm`, `geblang test
  --runtime=evaluator`) lists every class when two modules declare classes
  with the same name, instead of only one. Both runtimes now return one fixed
  order: the entry file's classes, then each module's in the order the modules
  started loading. The order across imported modules used to vary between
  runs on the VM and was alphabetical on the evaluator.
- A built binary's extraction directory is private to the user (mode
  `0700`). An existing directory at the extraction path that is a symbolic
  link, not owned by the user, or writable by others is no longer reused: the
  program extracts to a fresh private directory instead.
- On the evaluator, a test that calls `sys.exit` fails, as on the VM, and the
  remaining tests still run; previously it passed. Both runtimes report the
  failure as `called sys.exit(N)`.
- On the VM, a `sys.exit` inside a callable passed to `assertThrows` or
  `assertThrowsOf` fails the test instead of counting as the expected throw.
- On the VM, a class extending `test.Test`, directly or through a base class in
  another module, can declare its own constructor, with or without `parent()`;
  it failed with `unknown method X.Test`.
- On the evaluator, `sys.exit` ends the program from a constructor, field
  initialiser, dunder hook, decorator, destructor, deferred call, generator,
  `match` arm, default argument or callback, as on the VM. It was ignored, or
  failed with `cannot assign exit to int`, when its call's result was used.
- `sys.exit` inside a callback that a built-in calls, such as `list.map`,
  `list.sort` or a `__serialize` hook under `json.stringify`, ends the program
  on both runtimes. The evaluator ignored it and the VM raised a catchable
  `RuntimeError` for hooks run by serialisation functions.
- On the VM, `sys.exit` inside a decorator, an `__iter` hook, a destructor run
  by `del` or a function called by `defer` ends the program instead of raising
  a `RuntimeError`.
- A `sys.exit` inside an async function fails its task with `async function
  attempted to exit with code N` on both runtimes; the VM reported `bytecode
  exited with N`.
- On the VM, a deferred closure, bound method or other callable that calls
  `sys.exit` ends the program with that code; it overflowed the stack. A
  deferred closure that throws is caught once instead of running forever.
- On the VM, `finally` blocks and `with` cleanup (`__exit`) run when
  `sys.exit` unwinds through them, before the deferred calls of their
  function, as on the evaluator; `catch` still never catches the exit.
- A generator's cleanup (`finally`, `with` cleanup and deferred calls) runs
  before the loop that stopped early, or the `close()` call, continues, in the
  same order every run on both runtimes. The VM could run it later, in a
  varying order.
- On the VM, exceeding the maximum call depth of 10000 raises the uncaught
  `FatalError` "maximum call depth exceeded (10000)" with the same trace as
  the evaluator. Tail calls and recursion through `__string` and other dunders,
  callbacks, constructors and other modules count toward the limit; they ran
  without bound or hung, and plain recursion reported a `RuntimeError`.
- `Semaphore.acquire` in a cancelled task raises `CancelledError` instead of
  sometimes taking a free permit, on both runtimes.
- On the VM, a runtime error that nothing catches runs the deferred calls of
  the functions it leaves and closes the generators their `for-in` loops were
  walking, as on the evaluator. A `FatalError` still skips them.
- On the VM, an `async func` that contains `yield` returns a generator, not a
  `Task`, as documented; on the evaluator this also holds for a decorated
  async generator.
- On the VM, a `FatalError` raised in an awaited task, including one from
  `async.all`, `tasks.map` or a scope, is reported once instead of twice.
- `geblang test` lists a test as failed, in every output format, when
  `teardownClass` fails after it passed, so the listing agrees with the
  summary counts.
- On the VM, a closure that returns a call to its enclosing function appears
  as `<closure>` in stack traces, and a callback run by a lazy iterator in a
  `for-in` loop keeps the loop's line, matching the evaluator.
- Deep recursion through callbacks or `__string` runs much faster on the VM:
  10000 levels no longer take about 20 seconds.
- On the VM, a function that defers work and ends with `return` of a call to
  itself runs the deferred calls of every call, not only the innermost one.
- On the VM, a deferred call that throws as its function returns no longer
  runs the caller's deferred calls early or crashes a later top-level `defer`.
- On the VM, a deferred closure or other callable value that throws lists each
  caller once in the stack trace, with its line, matching the evaluator in
  `geblang run`, cached runs and built binaries.
- `geblang test` shows the output a test file printed before its top-level
  code failed, ahead of the error, in every format and with `--jobs`.
- `geblang check` counts an import as used when the file looks it up through
  `reflect.function`, `class`, `interface` or `module` with a computed name and
  spells out a `"module.member"` string for it.
- A cached run re-checks a file when a module it imports, directly or through
  other modules, has changed. Before, `geblang run` and `geblang test` could
  pass a file against a stale check and miss an error that an uncached run
  reports, such as a call that no longer matches an
  imported function's parameter types. Caches from older versions are rebuilt
  on first use.
- When an import resolves to a reserved built-in while a project file with
  that module name exists, a missing-member or `from ... import` error names
  the hidden file, for example `browser has no exported member hi
  (src/browser.gb is shadowed by the built-in browser module; rename it)`, in
  `geblang run` on both runtimes, `geblang check` and editor diagnostics.
  `geblang resolve --explain <name>` lists such a file as `shadowed:`.
- `clone.deep`, `deepCopy()` and `store.Store` snapshots of a user error-class
  instance keep its error state: the copy is still an instance of its error
  ancestors, keeps its message and can be thrown.
- A `const` parameter holding an error-class instance can be thrown; the
  frozen copy keeps the error state instead of failing with
  `throw expects Error`.
- A method value copied by `clone.deep`, `deepCopy()` or a `store.Store`
  snapshot is bound to the copy of its receiver on both runtimes. On the VM a
  copied method value used to keep changing the original object.
- `clone.deep`, `deepCopy()` and `store.Store` snapshots copy the payload of
  an enum variant; a list or object carried by a variant was shared with the
  original.
- `clone.deep`, `deepCopy()`, `store.Store` snapshots, `freeze.deep` and
  `freeze.isDeepFrozen` no longer race with async tasks writing the fields of
  the object they read.
- A copy made by `clone.deep` or `deepCopy()` of an object whose class has a
  destructor is destroyed at `del` or program exit like a constructed
  instance; previously only the original ran its destructor.
- On the VM, a magic method supplied by an interface default declared in
  another module now runs for every implementing class: `json.stringify`
  uses its `__serialize`, operators, casts, subscripts, `__get`/`__set`/
  `__call`, `__invoke`, `with`, `for ... in` and `clone.deep` find it, and an
  `__invoke` default makes the instance `callable`. Previously these were
  missed for a class in a different module from the interface.
- On the evaluator, a function or closure copied by `clone.deep` or
  `deepCopy()` shares module variables with the original instead of writing
  to a private copy of the whole module; captured local variables are still
  copied. This matches the VM.
- `clone.deep`, `deepCopy()` and `store.Store` snapshots copy an `ndarray`'s
  storage; a copy used to share it, so `set` on the copy changed the original.
  Views copied together with their array stay views of the copy. A
  `dataframe.Expr` copy no longer shares its literal values.
- An `ndarray` reached by an isolated server handler is copied on write: the
  request shares its storage until it first writes the array, then works on a
  private copy, so a write no longer reaches other requests or the program.
- A closure stored in a `store.Store` is copied like `clone.deep`: the stored
  and returned copies no longer share the local variables it captured with the
  original on the VM.
- `geblang check` and the compile step check the arguments of calls to
  interface default methods, on the implementing class, a subclass or a
  variable typed as the interface, in the same module or across modules;
  `Thing().label(1)` against `func label(string n)` was accepted until it
  failed at run time. Calls through an interface-typed variable are also
  checked against the interface's declared methods.
- A cast dunder with the wrong declared return type (`func __string(): int`)
  on an exported class is rejected by `geblang check`, `geblang run` and the
  evaluator, as it already was on a class that is not exported.
- An interface declaring several default overloads of one name no longer
  makes every implementing class fail to load with "inherits multiple
  defaults ... from Fancy and Fancy". Classes, subclasses and enums inherit
  the whole set in the same module or across modules, and calls, named
  arguments and method values select an overload by their arguments. Two
  unrelated interfaces supplying a default of one name are still rejected.
- An enum implementing two unrelated interfaces from another module that
  both supply a default of one name is rejected when it is defined, as a
  class is; both runtimes used the first default. `geblang check` reports
  these conflicts for classes and enums when the interfaces are declared in
  another module.
- Overloaded methods of an enum declared in another module select by their
  arguments on the VM, which always called the first overload, and a
  named-argument call to an overloaded enum method selects by argument type
  on the evaluator instead of failing with a type error.
- The multiple-defaults error names the interfaces without their module and
  the method with its declared spelling on both runtimes.
- `geblang check` checks calls on enum values: unknown methods and wrong
  arguments to an enum's own methods and inherited interface defaults are
  reported, for enums declared in the same module or imported.
- `geblang check` follows type aliases in `extends` and `implements` clauses
  and in interface `extends`, in one module or imported, so calls to methods
  and interface defaults inherited through an alias are checked. They were
  skipped.
- `geblang check` checks variadic calls to methods, interface defaults and
  imported functions: a wrong-typed tail argument, a named variadic argument,
  or a list spread whose element type cannot fill the tail is reported,
  including when the method is overloaded. Spreads into a function of the same
  module are checked too. Variadic overloads were skipped.
- `geblang check` checks calls through a never-reassigned local holding a
  method value (`let f = obj.m; f(1);`), including static, inherited,
  overloaded, interface-default and imported methods.
- A cast dunder with the wrong declared return type on an enum, or on an
  interface default or abstract method, is rejected like one on a class.
- An enum's cast dunders apply: `as string`, `as int`, `as bool`, `as float`,
  `as decimal` and `as bytes` call the enum's own or inherited `__string`,
  `__int` and so on, and `__string` renders the variant in interpolation,
  `io.println` and `io.print`, on both runtimes. They were ignored.
- On the VM, an isolated server handler now copies bound method values and
  closures read from a `store.Store` that are held in globals, so they act on
  the request's copy of their receiver or captured variables instead of
  carrying state across requests into the program.
- On the VM, an isolated server handler that calls into an imported module
  (functions, methods, static methods, interface defaults, closures, nested
  imports, or tasks it starts) works on a request copy of that module's
  variables and class statics, made on the request's first access; writes no
  longer persist across requests or into the program. Imported code that
  calls back into the entry module uses the request's copy of it too. A module
  first imported inside a request is loaded for that request only, and loaded
  again when the program first imports it.
- On the VM, `reflect.typeParameters` and `reflect.parentType` answer for a
  class declared in the entry script when another module does the reflecting;
  they raised `expects class, got class`.
- On the VM, a generator returned by an imported function, closure or method
  no longer reads the state of the call that created it when it is first
  advanced; that state could already belong to another call, which raced
  when isolated server requests consumed such generators concurrently.
- On the VM, a generator reads module variables as they are at each advance,
  as on `--disable-vm`, instead of as they were at its first advance, and its
  own assignments are visible to the consumer before the next advance. This
  holds for function, closure and method generators, imported ones, ones
  consumed inside async tasks or another module, and ones inside isolated
  server requests, which use the request's copy.
- Changing a list, dict, set or object in place (`push`, `set`, `sort`,
  index or field assignment and the rest), or a variable a closure captured,
  from the program, a task or a generator while an isolated `http.serve`,
  `http.listen` or `net.serve` handler is running no longer races with a
  request copying that state; a request could see a half-written container or
  fail with an index error.
- On `--disable-vm`, an isolated server handler (`http.serve`, `http.listen`,
  `net.serve`) now uses the request's copy of program modules everywhere, as
  the VM does: a closure read back from a `store.Store`, a module first
  imported inside the request that imports an already-loaded module, and an
  imported class constructor (including a subclass calling `parent()`) no
  longer write the program's module variables or see values different from
  the rest of the request.
- An `import` or `from ... import` inside a function, method or block binds
  its name only there. On the VM it no longer replaces a same-named top-level
  function, class, enum or constant (a `func late()` whose body does
  `import late;` failed with `"late" is not declared`), and on
  `--disable-vm` a closure in such a body no longer picks up the same-named
  top-level function instead of the module. `geblang check` no longer
  reports a method missing from a class when a body import shadows the class
  name.
- On the VM, a field typed with an enum from its own module, such as
  `list<Colour>`, `dict<Colour, int>`, `Colour[]` or `Box<Colour>`, accepts
  matching values written from another module; it raised
  `cannot assign list<Colour> to list<Colour> field`.
- `xml.parseAs` reads back the dict fields `xml.stringify` writes, empty or
  not, including dicts of scalars, enums, lists, dicts and classes, and lists
  of dicts; it failed with `cannot assign string to dict<...> field`. An
  untyped `any` or `dict` value with child elements reads as a dict.
- `parseAs` in every format fills a `dict<string, C>` field whose class `C`
  comes from another module with instances of that class, even when the
  calling module declares a class with the same name.
- Enum variants are dict keys and set members by value, including their
  payloads: `[Role.Admin, Role.Admin] as set` has one member,
  `set.contains(Role.Admin)` is `true`, and assigning `d[Role.Admin]` twice
  keeps one key. This applies to set operations, dict lookups, `store.Store`
  keys and list helpers such as `frequencies`, `difference` and `groupBy`.
  The same enum reached through an alias or `from` import is one key; a
  same-named enum from another module stays a separate key.
- `parseAs` in every format hydrates classes and enums at any depth of a
  field's declared type, such as `dict<string, list<Leaf>>`,
  `dict<string, dict<string, Leaf>>`, `list<list<Color>>`, `list<?Leaf>` and
  generic classes like `Box<Leaf>`; it failed with `cannot assign dict to ...`.
  Names resolve in the module that declares the field, whether bare,
  `from`-imported or alias-qualified.
- Decimal fields round-trip through `yaml.stringify` / `toml.stringify` and
  `parseAs`: the writers keep a decimal as quoted text so no digits are lost
  to a float, and `parseAs` in every format reads a string in plain decimal
  notation as a decimal wherever the declared type has one, at any depth. It
  failed with `cannot assign string to decimal field`.
- `toml.parse` and `toml.parseAs` return dict keys in document order; the
  order varied from run to run. Tables created by dotted keys or `[a.b]`
  headers take the position of their first key.
- `toml.parse`, `toml.tryParse` and `toml.parseAs` read arrays of tables
  (`[[name]]`), such as the ones `toml.stringify` writes for a list of dicts
  or class instances; they failed with `unsupported native value`.
- `json.stringify`, `json.write`, `yaml.stringify` and `toml.stringify` write a
  set as an array, with its elements in a stable order; they raised
  `does not support set`. `parseAs` in every format reads an array into a
  `set<T>` field, converting elements to `T` (including enums and classes) at
  any depth.
- Lists, dicts, sets and `@immutable` instances used as dict keys or set
  members no longer collide when their strings contain separator characters:
  `[["a", "b"], ["a,sb"]] as set` has two members, at any nesting depth.
  The same holds for `store.Store` keys, `groupBy` keys and dataframe
  `groupBy` keys.
- Classes that share a name but are declared in different modules no longer
  mix: `@immutable` instances of each are separate dict keys and set members,
  and `==` on the VM and `assertEquals` no longer treat their instances as
  equal. The same class reached through an alias or `from` import is still one
  class.
- `difference`, `intersection`, `frequencies`, `mode`, `differenceBy` and
  `intersectionBy` on lists match class instances by class and field values,
  as `==` does; they matched every instance of a class, so
  `[Box(1)].difference([Box(2)])` was empty. Lists and other values holding
  same-named enums or classes from different modules no longer match each
  other.
- `difference`, `intersection`, `frequencies`, `mode`, `differenceBy` and
  `intersectionBy` match elements exactly as `==` compares them: a class's
  `__eq` (declared, inherited or an interface default, from any module) is
  called, `1`, `1.0` and `1.0 as float` match, `NaN` matches nothing, and
  cyclic values match when `==` says they are equal.
- On the VM, a field whose type a module writes with a `from`-imported class
  (`from shapes import Point;` then `Point origin;`, including renamed
  imports, `list<Point>`, `dict<string, Point>`, `?Point` and static fields)
  is checked against that class when code in another module writes the field.
  It was resolved in the writing module, so a same-named class from that
  module was accepted and the declared class rejected.
- Writing a list, dict or set to a collection field declared in another
  module, including an inherited field, reports the first offending element
  on both backends, for example `cannot assign list to list<a.Role> field
  SubBox.roles (element at index 0 is b.Role)`. The VM reported
  `cannot assign list<b.Role> to list<a.Role> ...` without the element.
- Storing a list, dict, enum value or `@immutable` instance that contains
  itself as a dict key or set element raises `ValueError: cannot use a value
  that contains itself as a dict key or set element` on both backends; it
  overflowed the stack. Looking one up finds nothing.
- Module values from `reflect.module` compare with `==` and key dicts and sets
  by the module they name, on both backends: the same module reached through
  `import m;`, `import m as alias;` or another module's import is one key.
  On `--disable-vm` each import form was a separate key, and on both backends
  `==` was `false` for two import forms of one module.
- A `TypeError` for a value whose class or enum shares its name with the
  declared type, but comes from another module, names both types with their
  modules: `collect expects set<a.Role> return, got set<b.Role>` instead of
  `expects set<Role> return, got set<Role>`. This covers returns, yields,
  parameters (including the element named in a collection mismatch), field
  writes on the class's own and inherited fields and typed variables, with
  identical text on both backends. A name already written with its module
  stays as written.
- Explicit type arguments resolve where they are written. `lib.Box<Q>(q)`
  binds `T` to the caller's `Q` even when `lib` imports a different class
  named `Q`; the VM rejected the caller's `Q` and `--disable-vm` accepted any
  class named `Q`. This covers constructors, generic functions, generic and
  static generic methods, inherited generic classes, aliases, nested
  arguments such as `list<Q>`, bindings forwarded through another generic and
  inferred bindings, on both backends. Types written inside a generic
  declaration still resolve in its own module, and mismatch messages name
  both modules when the names collide, for example
  `Holder expects Q for parameter 'item', got lib.Q`.
- An inferred type parameter nested inside another generic type matches at
  any depth. `func wrapList<T>(T x): Holder<list<T>>` called as
  `wrapList(Q(1))` failed with `expects Holder<list<T>> return, got
  Holder<list<Q>>` on both backends; returns, parameters, yields, fields,
  methods, static methods, constructors and generic interfaces such as
  `Source<list<T>>` are covered, in one module or across modules, and
  `geblang check` no longer reports `takes expects Holder<T> for argument 2,
  got Holder<Q>` for an inferred `T`. A different shape, such as a
  `Holder<set<Q>>` where `Holder<list<T>>` is declared, is still rejected.
- A list, dict or set stored in a field declared as a class type parameter
  takes the element types the instance binds on the VM, as it did on
  `--disable-vm`. After `any h = wrapList<Q>(Q(1))` (returning a
  `Holder<list<Q>>`), `h.item.push(R(1))` raises `cannot push R to list<Q>`
  on both backends; the VM accepted it. Nested collections, inherited
  fields and classes from another module are covered.
- `v instanceof T` with `T` bound to a class, interface or enum matches by
  module identity on both backends, like every other `instanceof`: a
  same-named class from another module no longer matches, while the bound
  class reached through an alias or `from` import still does. A generic
  declared in another module reads the binding as the caller wrote it, and
  composite targets such as `list<T>`, `T[]`, `?T`, `T | int` and
  `dict<string, T>` follow the same rule; the VM re-read a bound name in the
  generic's own module, so `lib.isListT<Q>([lib.Q(1)])` was `true`.
- A `geblang build` binary runs its entry module as the program, as
  `geblang <file>` does, so types declared there read the same on every path:
  `reflect.typeBindings`, `typeof`, `dump` and messages such as
  `cannot cast H to Q` show `Q` where the built binary showed `app.Q`. A file
  run as the program and the same file imported as a module now have separate
  `.geblang-cache` entries, so neither can serve the other's compiled code.
- `==` on a list, dict or instance that holds itself several times, such as a
  list pushed into itself three times, finishes promptly on both backends; it
  took time exponential in the nesting and appeared to hang. `assertEquals`,
  `contains`, `indexOf` and the list set operations are covered too, and
  comparing ordinary nested values is slightly faster.
- Printing a list, dict, set or enum value that contains itself shows `[...]`,
  `{...}` or `set{...}` where it repeats, identically on both backends. Before,
  a self-reference printed `"<cycle>"` only after 30 levels of nesting, and
  `dump` and the REPL never finished.
- `instanceof` against a collection of classes (`list<C>`, `set<C>`,
  `dict<K, C>`, `C[]`, and nullable, union or nested element types) compares
  the classes by module identity on both backends. The class matches however
  it is spelled (module alias, `from` import or type alias) and a same-named
  class from another module does not. A `list<DQ>` built from
  `from lib import Q as DQ` failed `instanceof list<lib.Q>`; an untagged
  `[Q(1)]` of the local `Q` passed `instanceof list<DQ>` on `--disable-vm`
  while the VM rejected it, and a list of `lib.Q` passed `instanceof list<Q>`
  on both.
- A local declared `list<T>`, `dict<K, T>`, `set<T>`, `T[]` or a nested
  collection of `T` inside generic code takes the type `T` is bound to, on
  both backends. In `wrap<Q>(q)`, `list<T> xs = [q]` now rejects a later
  `xs.push(R())` with `cannot push R to list<Q>`, and assigning a list with
  the wrong elements raises `type error: cannot assign list to list<T>
  (list<Q>) (element at index 0 is R)`; both were accepted. Functions,
  methods, static methods, constructors, closures, generators, loop
  variables and generics from another module are covered.
- Type errors for a field or a generator yield declared with a type
  parameter name the bound type after the declared one, on both backends:
  `cannot assign int to T (Q) field Pair.first` and
  `gen expects T (Q) yield, got int`, where they read `T field` and
  `T yield`. A same-named class from another module is shown with its
  module. Parameter and return messages already named the bound type and are
  unchanged.
- Awaiting a cancelled task always raises `CancelledError`, as documented.
  When the task's body caught the cancellation and returned, the await could
  return that value instead.
- The `stomp` / `activemq` messaging driver closes its socket when the
  broker's reply to CONNECT is not a valid `CONNECTED` frame. The socket was
  left open, and closing it at program exit could fail the program with a TLS
  close error.
- Closing a TLS connection the peer already reset (`net.close`,
  `sockets.Socket.close`, WebSocket and SSH connections) no longer raises
  `IOError` "failed to send closeNotify alert": the connection is released.
  `net.close` also returns normally for a connection already closed through
  its stream. Other close errors still raise.
- Handles a program leaves open are closed best effort when it ends, on both
  runtimes: a close that fails there, such as rolling back a transaction that
  SQL already ended, no longer fails `--disable-vm` runs or the evaluator lane
  of `geblang test`. The VM already ignored it.
- A function registered by one async task and called from another, such as a
  route handler added while requests are dispatched, no longer races on the
  VM's call-depth bookkeeping.
- On the VM, assigning a nullable (`?int`) or union (`int|string`) value
  from a same-module function call or a nullable variable to a narrower typed
  variable checks the value, as on the evaluator. `y = f()` with `int y` and
  `f(): ?int` kept `null` instead of raising `TypeError`. `geblang check` now
  reports such a reassignment, and a declaration from a call with untyped
  arguments, as `cannot assign ?int to int y`.
- Running a module file directly (`geblang app.gb`, or a binary built from
  it) calls its exported `main` after the code below its `init` block, as
  `-m` and imports already did. `main` ran at the end of the `init` block, so
  bindings declared below it were not yet defined.
- Under `--disable-vm`, a call to overloads that differ by parameter type and
  all return a nullable or union type (`pick(int): ?int`,
  `pick(string): ?int`) selects the overload from its arguments when the
  result is assigned to a narrower variable (`int y = pick(a)`), as on the
  VM. It raised `no matching overload`; the assignment now checks the
  returned value.
- `null` is accepted wherever an alias of a nullable non-union type is
  written, including alias chains and imported aliases. After
  `type MaybeInt = ?int;`, `func f(): MaybeInt { return null; }`, a
  `MaybeInt` field or variable initialized to `null`, and a `null` parameter
  default no longer fail with `cannot return null` or `cannot assign null`.
- `geblang -m app` (and `geblang run -m app`) runs a module whose exported
  `main` takes no parameters, as running the file directly and
  `geblang build --entry` already did. It failed with
  `no matching overload for __geb_module.main`. An `int` result is still the
  exit code.
- `geblang check` reports a nullable or union result of a same-module
  function called with named arguments (`int y = f(a: 1)`, `y = f(a: 1)`),
  and a union-typed variable or parameter written to a narrower typed
  variable (`int e = u` with `u` an `int | string`), as
  `cannot assign int | string to int e`. `let` targets and results of
  imported functions stay unchecked until run time.
- A failed cast names a value or element from another module by its module
  when its type shares its name with the cast target:
  `cannot cast list to list<Part>: [0] is lib.Part, not Part` (it read
  `[0] is Part, not Part`), and `cannot cast lib.Part to Part`. The program's
  own types read bare in a direct run, from the cache and in a built binary;
  under `geblang -m app` they read `app.Part`, as in every other message.
  Write messages whose declared type is spelled with a module, such as
  `T (app.Part)` under `-m` or an import alias `donor.Shade`, now name the
  value's module too: `cannot assign other.Shade to donor.Shade field
  Palette.shade`, where it read `cannot assign Shade to donor.Shade ...`.
- Under `--disable-vm`, a script's function and method signatures, and field
  types of classes declared before the type they name, reject a same-named
  class, interface or enum from another module, as on the VM: a `lib.Part`
  passed to `func takes(Part p)` raised no error.
- Overload selection matches classes by the module that declares them: with
  `f(Part p)` and `f(any p)`, a `lib.Part` argument selects `f(any p)` where
  it was reported as an ambiguous overload. This was wrong on the VM for a
  top-level overloaded function called with `any` arguments or through a
  function value, and under `--disable-vm` in a script.
- A parameter mismatch on a nullable type keeps its `?` when both modules
  are named under `--disable-vm`: `expects ?app.Part`, where it read
  `expects app.Part`.
- Each `[]` suffix on a type adds a list level, so `int[][]` is
  `list<list<int>>` and `int[][][]` is three levels deep, in casts,
  declarations, parameters, returns, fields, generic arguments, aliases,
  nullable types and union members. `[[1]] as int[][]` raised
  `[0] is list, not int`, `[[Part()]] as Part[][]` was rejected, and
  `int[][] x` did not parse. `geblang fmt` keeps the suffixes as written.
- Under `--disable-vm`, a message naming a `T[]` element or type argument
  spells it as `list<T>`, as on the VM: `cannot push int to list<list<int>>`
  for a `list<int[]>`, and `Box expects list<int> ...` for a `Box<int[]>`.
- A list literal passed to a parameter, return, declaration or field typed
  with an imported `T[]` alias (`lib.Grid`, a from-imported or relayed alias,
  or one inside a nullable, union or `list<...>`) is accepted as it is for
  `lib.Part[]`, with its elements checked at runtime. The program was
  rejected when it loaded with `expects lib.Grid for parameter 'g', got list`.
- A call to another module's function, constructor or method typed with
  that module's own `T[]` alias takes a list: `lib.take([p])` for
  `take(Grid g)` was rejected when the program loaded, and by
  `geblang check`, with `expects lib.Part ..., got list<any>`.
- On the VM, `x instanceof lib.Grid` for an imported `T[]` alias matches a
  list of `T`, as under `--disable-vm`; it was always `false`.

## 1.48.0

### Added

- HTTP request options accept boolean `followRedirects` (default `true`). Set
  it to `false` to receive the first redirect's status, headers and body
  without requesting its destination. Request options override client
  defaults.
- New `maxConnections` option for `http.serve` / `http.listen` caps open TCP
  connections. A connection over the cap waits in the listen backlog until an
  open connection closes. The default is 0 (unlimited).
- `sockets.serve(host, port, handler, opts)` accepts the `net.serve` options
  (`maxConcurrent`, `queueSize`, `onOverload`, `ipBlocklist`). New
  `idleTimeoutMs` option for `net.serve` / `sockets.serve`: a read or write
  that makes no progress for that long raises `TimeoutError`. It is off by
  default.
- `websocket.connect(url, headers, opts)` and `web.websocket` `connect(url,
  opts)` / `connectWithHeaders(url, headers, opts)` take client limits.
  `maxMessageBytes` defaults to 1 MiB; this is a behaviour change, since
  larger messages used to be accepted. `writeTimeoutMs` defaults to 10000.
  `idleTimeoutMs` and `pingIntervalMs` are off by default.
- New `store.regenerate(response, data, options, request?)` on
  FileSessionStore, RedisSessionStore and DatabaseSessionStore saves under a
  new session id and atomically deletes the previous record.
- New `session.regenerate(store, response, data, options, request?)` rotates
  the session id for any store. On a store without `regenerate` it calls
  `clear` and then `save`.
- db: rows can be mapped onto classes. `rows.mapTo(User)` returns a list of
  instances, `rows.as(User)` returns a cursor view whose `row()`, `first()`,
  `get()`, `all()` and `for-in` yield instances, and `queryOne(User, sql,
  args...)` returns the first row as an instance or `null`. This works on
  `Connection`, `Transaction` and `Statement`.
- db: `Transaction.queryOne` and `Statement.queryOne` return the first row (or
  `null`) and release the cursor immediately, like `Connection.queryOne`.
- db: a column such as `created_at` maps to a field `createdAt`. An exact
  field name also matches and is tried first, `@Column("name")` overrides
  both, and unknown columns are ignored. A missing column for a non-nullable
  field without a default throws `ValueError` naming the class, the field and
  the columns tried.
- db: mapped values convert to the declared field types: int, float, exact
  decimal, bool (including 0/1 and true/false text), string, bytes,
  `datetime.Instant` (from driver timestamps, ISO text and Unix seconds),
  backed enums by value, plain enums by name, nullable types, and lists, dicts
  and classes from JSON text columns. A value that cannot convert throws
  `TypeError` naming the column and the field.
- db: mapped instances are built the same way as `json.parseAs`, using
  `__deserialize` when the class defines it. Classes declared in other modules
  and inherited fields are supported.
- parseAs spreads a list into a variadic constructor parameter, and uses no
  elements when the key is absent.
- `web.session.SessionStore` is a documented interface (`load`, `save`,
  `regenerate`, `clear`) implemented by every built-in session store.
- `web.session.memorySessionStore(ttl, maxSessions, cookieName,
  sweepIntervalSeconds)` keeps sessions in process memory, safe across
  concurrent requests, with TTL expiry, periodic sweeping, `sweep()` and
  `size()`, and oldest-first eviction at `maxSessions` (default 10000);
  sessions are not shared between processes.
- `web.session.cookieSessionStore(keys, ttl, cookieName, maxBytes)` keeps the
  whole session in an AES-256-GCM encrypted cookie with the expiry inside; a
  list of 32-byte keys supports rotation, and a session over `maxBytes`
  (default 4096) raises `ValueError` instead of being truncated.
- `web.session.storeFromConfig(config)` builds a file, memory, Redis, database
  or cookie session store from a `{driver, ...}` dictionary and rejects
  unknown drivers and options with a `ValueError` naming them.

- Destructors can carry decorators (`@d func ~C() {}`). They run in member
  order, wrap the destructor called at `del` and at exit, are kept by
  `geblang fmt`, and are reported by `reflect.method(classOrInstance, "~C")`.

- `++` and `--`, prefix and postfix, work on instance fields, static fields
  (including inherited and imported ones) and list or dict elements, with the
  same rules, decorators, magic hooks and errors as `+= 1` / `-= 1`. The
  receiver and index are evaluated once.

- Enum methods accept decorators and doc comments like class methods. A
  callable decorator wraps the method, and inside the wrapper `next(...)` runs
  the original body with `this` bound to the receiving variant, for direct
  calls, named arguments, method values, `reflect.method`, interface dispatch,
  async methods (still one Task), generator methods and imported enums.
  Metadata decorators are readable with `reflect.decorators`. Enum method
  decorators run once, in member order, when execution reaches the enum.
- redis: new pub/sub support. `client.publish(channel, message)`;
  `client.subscribe(channels...)` and `client.psubscribe(patterns...)` return
  a `redis.Subscription` that supports `next(timeoutMs)`,
  `consumeUntil(handler, shouldStop)`, for-in iteration,
  `subscribe`/`psubscribe`/`unsubscribe`/`punsubscribe`, `count()` and
  `close()`. Messages are `{channel, pattern, message}` dicts. A subscribed
  client refuses normal commands until its subscription is closed.
- New http client options connectTimeoutMs (DNS, connect and TLS handshake)
  and readTimeoutMs (waiting for response headers, then each wait for body
  data), for requestWithOptions, requestStream, http.newClient (client
  defaults), Client.request and Client.requestAsync. Both raise TimeoutError
  with a message naming the option; timeoutMs remains the overall cap, and 0
  turns a limit off.
- New `headerValues(name)` returns every value of a header as a list<string>,
  as received. It is available on http client and server `Response`,
  `StreamResponse`, server `Request`, the `web.http`
  `Request`/`Response`/`Context` wrappers, and as
  `web.http.headerValues(response, name)`.
- `crypt.hmac(algorithm, secret, message)` and `crypt.hmacBytes(...)` compute
  an HMAC with SHA-1, SHA-256, SHA-384 or SHA-512, as hex or bytes.

### Changed

- database row dicts now keep the result-column (SELECT) order on every query
  path and driver, so `row.keys()` matches `rows.columns()`. Before, keys came
  back sorted alphabetically. When two columns share a name, the row has one
  key, in the first column's position, holding the last column's value.
- a handler error's stack trace and source excerpt are sent in the 500
  response body only when the server sets `debug: true`. `GEBLANG_DEBUG` now
  writes the full trace to the server's stderr only and never to clients.
- `http.serve` / `http.listen` now take a `maxConcurrent` slot before reading
  the request body. The cap now also bounds how many request bodies are
  buffered at once. A slow upload holds its slot for at most
  `readBodyTimeoutMs`.
- Streamed responses (`http.stream`, `web.sse.streaming`) now apply
  `writeTimeoutMs` to each write and flush. A client that stops reading makes
  `streamWrite` / `streamFlush` raise `TimeoutError` instead of pinning the
  handler. Pauses between writes are not limited.
- The HTTP client keeps only `Accept`, `Accept-Language`, `Content-Type`,
  `Referer` and `User-Agent` once a redirect leaves the original host or port,
  or goes from https to http. `Authorization`, `Cookie`, `Proxy-Authorization`
  and custom headers are not forwarded. Same-origin redirects and
  `followRedirects: false` are unchanged.
- `tls.autoCert` without `autoCertCacheDir` now refuses to start when there is
  no per-user cache directory, instead of storing ACME keys in a shared
  temporary directory.
- web.session: session cookies now default to `HttpOnly` and `SameSite=Lax`
  (alongside `Path=/` and `Max-Age=<ttl>`). Explicit `httpOnly`, `sameSite`,
  `secure`, `path`, `domain` and `maxAge` options still win, and the options
  dict passed in is no longer modified. Behaviour change.
- Decorator names now resolve by exact case on the bytecode VM, matching the
  evaluator and call sites: `@Post` beside a function `post` stays metadata
  instead of failing with "no matching overload"; this applies in every
  decorator position and to imported and aliased decorators.
- The default `readBodyTimeoutMs` for `http.serve` / `http.listen` is now
  15000 (was 60000), limiting how long a slow uploader can hold a concurrency
  slot; raise it for long uploads.
- web.session stores now keep the session id across saves:
  `store.save(response, data, options, request)` overwrites the record behind
  the request's id in place, so parallel requests carrying the same cookie
  keep the session. A new id is issued only when there is no live record
  behind the id: no cookie, an unknown id, or an expired session.
- `auth.login` now rotates the session id through `session.regenerate`, so a
  pre-login session id never survives sign-in. `auth.logout` deletes the
  record, and the next save starts a new id.
- `reflect.decorators(target, name)`, `reflect.hasDecorator` and
  `reflect.decorator` now match decorator names exactly, case included.
  `reflect.hasDecorator(f, "get")` is now false for `@Get`.
- top-level function decorators now run in source order with the module's
  other top-level statements, so a decorator can read module variables
  declared above the function. The function itself is still hoisted; calls and
  function values taken before its declaration use the undecorated function.
- a function passed into another module and handed back (returned, read back
  from where that module stored it, or found in a returned list or dict) is
  the original function: `is` holds on both sides and reflection sees the
  original. Calls still run in the declaring module.

- Behaviour change: a subclass inherits every parent method overload it does
  not override. An override replaces only the parent overload with the same
  parameter signature; the others stay callable through the subclass, a
  parent-typed value, named arguments, spreads and `reflect.method`, across
  modules too. Static methods follow the same rule.
- Behaviour change: when overloads declared on different classes of a
  hierarchy all accept a call, the most-derived class's overload is chosen
  instead of raising "ambiguous overload". Two matching overloads of the same
  class are still ambiguous.
- Inside a generic class created without type arguments, including a raw
  subclass such as `class Sub<T> extends Box<T>`, `v as T`, `v as ?T` and
  `v as list<T>` return the value unchanged instead of raising
  `cannot cast X to T`, and `v instanceof T` is true for any non-null value.
  Bound class type parameters and generic function or method type parameters
  still check.
- Interface default methods resolve the interface's type parameters through
  the implementing class: with a raw implementer `v as T` behaves like `any`;
  a bound implementer checks and names the bound type
  (`cannot cast P to int`), including for defaults declared in another module.
- Interface default methods are inherited through the whole interface
  hierarchy. A sub-interface's own default replaces its parent's; conflicting
  defaults from unrelated interfaces still require an override.
- A class or interface may extend or implement one declared later in the same
  module on both runtimes. Using a class before its own declaration still
  raises "not declared".
- A class can extend, and a class, interface or enum can implement, a type
  named through a type alias (same-module, imported, from-imported, or an
  alias of an alias). An alias of a parameterized class carries its type
  arguments, and `reflect.parent` / `reflect.interfaces` report the target.
- `v instanceof any` is true for every value, including null, and
  `v instanceof ?T` is true when `v` is null or `v instanceof T`, for
  primitive, class, interface, enum, generic, union, alias and type-parameter
  targets. Match type patterns such as `case ?int n` follow the same rule.
- Match type patterns (`case T n`) and list-pattern element types
  (`case [T a]`) resolve type aliases and keep `?` and type arguments, the same
  as `instanceof`.
- A nullable alias of a union or intersection (`type MaybeNum = ?Num;` with
  `type Num = int | float;`) accepts null wherever it is used, including through
  alias chains and imported aliases. Its expanded type is shown as
  `?int | ?float` in error messages and reflection, and `reflect.fields`
  reports `nullable: true` for such fields.
- Interface type arguments pass through interface `extends` clauses: with
  `interface Titled<A> extends Holder<A>`, `class C implements Titled<int>`
  binds `Holder`'s `T` to `int` for inherited defaults, through aliases,
  several parent interfaces and imported interfaces.
- Fields declared on a parent interface are added to classes that implement a
  sub-interface, in the same module or across modules, and appear in
  `reflect.fields`. Conflicting field types anywhere in the interface hierarchy
  are a compile-time error, also reported by `geblang check`.
- A failing return check names the bound type
  (`Box.get expects int return, got string`) for generic class methods,
  interface defaults, closures and generic functions called with type
  arguments. An unbound `T` is still shown as `T`.
- `geblang check` also checks the project modules a file imports, directly or
  transitively, and reports their errors at their own file and line, once per
  module. Circular imports between project modules are reported at the import
  that closes the cycle. Stdlib modules and package dependencies are not
  descended into.

- A generic interface type such as `Holder<string>` checks its type
  arguments against the implementing class's `implements` clause, through
  parent classes, interface `extends` clauses, aliases and module boundaries,
  at declarations, parameters, returns, fields and casts. A raw implementer is
  accepted. `instanceof`, match type patterns and `geblang check` agree.
- Inside a class body, static initialisers and member decorators run in
  declaration order on both runtimes, and the class decorator runs last with
  the finished class. The class name is bound only after its decorators run.
- `reflect.method(instance, name)` returns a function on both runtimes: it
  renders as `<func name>`, has typeof `func`, takes named arguments, and
  `reflect.doc` and `reflect.parameters` report the method.
- The bytecode cache directory is keyed by the `geblang` binary's build ID as
  well as its version, so a different build recompiles instead of loading
  bytecode another build produced. `geblang cache clean` removes all of them.
- `reflect.method(Class, name)` returns a callable unbound method that takes
  the receiver as its first argument (positional or named arguments after it),
  dispatches on the receiver, and raises a `TypeError` for a receiver of the
  wrong class. `reflect.function("name")` returns the function itself,
  rendered as `<func name>`.
- `geblang check` checks call arguments wherever a call appears (initialisers,
  arguments of other calls, returns, conditions, `${...}` interpolation,
  constructor arguments, closures) and reports each mismatch at the argument's
  line and column. It also compares generic interface type arguments across
  modules, and types constructor calls and enum variants from other modules.
- An enum implementing a generic interface (`enum E implements Holder<int>`)
  keeps its type arguments: declarations, parameters, returns, casts,
  `instanceof` and match patterns compare them like a class, and inherited
  interface defaults see `T` bound.
- A callable decorator on a static field is a write barrier: it runs on the
  field's initialiser (in member order) and on every later write, including
  compound assignment, writes from methods, through subclasses and from other
  modules. Metadata decorators are unchanged.
- `reflect.location` of a function, method, static method or destructor whose
  decorator returns a new callable reports where that callable was written, on
  both runtimes and across modules.
- `geblang check` checks method existence, arity and argument types on
  receivers typed with module-qualified, aliased or from-imported class names,
  including methods inherited from classes in other modules. A call whose
  arguments fit no overload is reported as an argument mismatch, once.
- The evaluator (`--disable-vm`, `geblang test --runtime=evaluator`) rejects
  statically known errors before running, such as a type error in a function
  that is never called, with the same message and position as the VM, for the
  entry file and every imported module.
- A decorator argument must be a literal, a literal list/dict/set, a type or a
  function. Anything else (for example `@scaled(boom())` or `@scaled(xs[3])`)
  is a compile-time error in every decorator position, on both runtimes and in
  `geblang check`; field decorators no longer drop such arguments silently on
  the VM.
- A module-qualified decorator (`@mod.name`) is metadata only and is never
  applied. `geblang check` warns (`warning[decorator]`) when it names a
  decorator function of that module; import the function with `from` to apply
  it.
- `geblang check` reports a function or method result that can never fit the
  typed target it is written to (a field, field initialiser, typed local or
  declared return), within one module or across modules, and a field
  initialiser whose value does not fit the declared type. A mismatch is
  reported once even when the statement spans several lines.
- `reflect.location` of an overloaded function is `null` on both runtimes, and
  `reflect.function` and `reflect.class` match names case-sensitively on the
  VM.
- `geblang build --native` (experimental): lists and dicts are shared by
  reference exactly as in the interpreter, so a mutation through an
  assignment, parameter, return value, field, closure capture or collection
  element is visible through every other name. A typed list or dict used where
  a wider element type is declared shares the same collection, and writes
  through the wider name keep the original element type.
- Test assertions (`assertEquals`, `assertTrue`, `fail`, `assertThrows`,
  `assertThrowsOf` and the other `test.Test` assertions) raise `AssertionError`
  instead of `RuntimeError`. `AssertionError` extends `Error` but not
  `RuntimeError`, so a `catch (RuntimeError e)` around an assertion no longer
  hides a failing test, and `assertThrowsOf(fn, "RuntimeError")` no longer
  accepts a failed assertion inside `fn`. Wrong-argument usage errors are still
  `RuntimeError`.
- `geblang check` warns (`swallowed-assertion`) when a test assertion sits
  inside a `try` whose catch clause would also catch `AssertionError`.
- Imports are loaded before a module's or script's top-level code runs,
  wherever the import appears, so a module that fails to load stops the
  program before any top-level output on both runtimes.
- `geblang build` fails with the module name and position, and writes no
  binary, when a bundled module has a static error.
- `reflect.location` is null for an overloaded method or static method,
  however it is reached, as for overloaded top-level functions.
- Calling any method on null, including `toString`, `toInt`, `toBool` and the
  other conversion methods, raises `RuntimeError`
  `cannot call method NAME on null` on both runtimes; use `x as string` or `?.`
  when a value may be null.
- Method values and static method values of an overloaded method
  (`let f = obj.m;`, `let g = Cls.s;`) select the overload on each call like a
  direct call, including inherited and cross-module overloads, named
  arguments, spreads, defaults, callbacks such as `list.map`, and values from
  `reflect.method` / `reflect.staticMethod`. Previously they bound only the
  first overload. `reflect.parameters` and `reflect.returnType` describe the
  first overload.
- `geblang check` reports a static field or method used through a typed
  instance, with the same message the runtimes raise.
- `geblang run` and `geblang test` include the line and column on
  static-analysis errors (`line L:C: ...`, prefixed with `module NAME:` for an
  imported module).
- Exported module variables are live bindings: reading `module.name`, an
  aliased module, or a name brought in with `from module import name` returns
  the exporting module's current value on both runtimes, in cached runs and in
  built binaries, instead of the value at import time. Exported collections
  keep their identity until the module reassigns them.
- A decorated function always applies the wrapper's own parameter types after
  its declared signature matches, on both runtimes, including for overloads,
  method values, `reflect.method`, static methods and imported functions.
  Previously the evaluator skipped this check.
- `reflect.decorators`, `hasDecorator` and `decorator` on an overloaded method
  or static method report only the first overload's decorators, however the
  value is obtained, matching `reflect.parameters`.
- Postfix `x++` evaluates to the old value on both runtimes (the evaluator
  returned the new value), and prefix `++x` / `--x` are supported.
- `geblang check` warns (`unset-field`) when a class with a constructor has a
  non-nullable class, interface or enum field with no initialiser that no
  constructor assigns, and reports `++` or `--` on something that is not a
  variable, field or index as an error.
- Reassigning a `const` is a compile error on both runtimes and in
  `geblang check` (`cannot assign to constant "k"`), for `=`, every compound
  assignment, `++`/`--` and destructuring assignment, in every scope.
  Previously the VM silently allowed the write.
- Reassigning a name brought in by `from module import name` (plain or `as`
  alias) is a compile error on both runtimes and in `geblang check`
  (`cannot assign to imported name "name"`). A from-imported list, dict, set
  or instance is the exporting module's own object: mutating it through the
  imported name updates the module's value. Previously the evaluator froze
  imported objects and the VM let the importer rebind the name.
- Compound assignment (`+=`, `??=` and the other `op=` forms) on a field,
  static field or list/dict element evaluates the receiver and the index once.
- An assignment, compound assignment or prefix `++`/`--` used as a value
  yields the value actually stored in a field with a callable decorator (after
  the decorator ran) on both runtimes.
- Callable decorators on instance fields also run on the field's initialiser,
  literal or computed, each time an instance is created, as decorators on
  static fields already did.
- A decorator may return a named nested function or a bound method value on
  the VM, as it already could on the evaluator.
- Names bound by a const destructuring (`const [a, b] = ...`,
  `const {x} = ...`, `const a, b = ...`) are constants: reassigning one in any
  form is a compile error on both runtimes and in `geblang check`, and their
  values are frozen like a plain `const`. `geblang fmt` keeps the `const`.
- Writing, compound-assigning or incrementing a member a module does not
  export reports `m has no exported member x`, the same error as reading it,
  on both runtimes and in `geblang check`.
- A static-analysis error inside an imported module shows its line and column
  on both runtimes (`module NAME: line L:C: ...`).
- `export` on a destructuring declaration exports every bound name (list, dict
  and bare forms). Exported `let` names read live like other exported
  variables; `export const` names stay constant and frozen.
- A top-level destructured name that repeats an existing top-level declaration
  is a compile error (`"a" is already declared in this scope`) on both runtimes
  and in `geblang check`.
- `geblang check` and the compile step check named-argument method calls,
  static and instance, against every overload in the class chain, including
  ones inherited from other modules. A call with an unknown parameter name, a
  missing argument, or argument types no overload accepts reports
  `no matching overload for Class.method: got (name: type, ...)` at the call;
  an argument typed `any` is checked by name only.
- Calling a decorated `async` function or method returns one Task that
  resolves to the wrapper's result on both runtimes, for functions, methods,
  static methods, nested functions, method values, `reflect.method` values and
  imported callables. Inside a wrapper, `next(x)` gives the original body's
  plain value, so `return next(x) + 1;` works; `await next(x)` still works. A
  wrapper that returns a value without calling `next` gives a Task resolving to
  that value. Previously the evaluator returned the wrapper's raw result and
  passed a Task as `next(x)`.
- `geblang check` and the compile step check named arguments in calls to
  functions and constructors imported from another source module
  (`mod.f(x: 1)`, aliased modules, `from`-imported names), and the fixed
  parameters of named calls to variadic functions and methods. A call no
  overload binds by name reports `no matching overload for mod.f: got
  (name: type, ...)` before the program runs; arguments typed `any` are checked
  by name only.
- Uncaught-error traces label every frame of a decorated call after the
  decorated function, however many decorators are stacked: the outermost
  wrapper reads as the call would (`Class.m` for a method, `m` for a function)
  and inner wrappers and the original body read `m`, on both runtimes,
  including statics, enum methods, async callables and imported members.
- `geblang check` and the compile step check arguments against union,
  nullable union and alias-of-union parameter types, positional or named, for
  method calls and for functions, constructors and methods imported from
  another module.
- `geblang check` and the compile step check static method calls on a class
  imported from another module (`C.make(...)` after `from m import C`,
  `m.C.make(...)`, aliased modules), including statics inherited across
  modules and calls to a static the class does not declare.
- Method calls, static method calls, calls to methods inherited from an
  imported class, and object construction are faster on the VM (roughly 15 to
  40% in micro-benchmarks).
- A type alias, class, interface or enum can no longer use a built-in type
  name (string, int, float, decimal, bool, bytes, list, dict, set, range,
  void, any, null, callable, func, function, iterable, generator), and neither
  can a type parameter. Such a declaration is a compile error at the name, for
  example `cannot use built-in type name "string" as a type alias name`.
  Previously `type string = decimal;` silently changed what `string` meant.
  Type alias and type parameter names are checked in any letter case; class,
  interface and enum names such as `Range` or `String` are still allowed.
- Method calls through `this` or a variable typed as a class from the same
  module, calls to single-overload static methods, repeated calls to plain
  methods, and `instanceof` tests against a class, interface or enum from the
  same module are faster on the VM (roughly 40 to 55% in micro-benchmarks).
- An integer literal reached through `?:`, `??` or a match arm converts to a
  `float` or `decimal` parameter, return, field or declaration exactly like a
  bare literal on both runtimes, including methods called through `this`,
  inherited methods, `any` receivers, named arguments and overload selection.
- Extending or implementing a class or interface that another module does not
  export, directly or through an exported type alias, is rejected on both
  runtimes and by `geblang check` (`parent class "mod.Hidden" is not
  declared`).
- A class, interface or enum named like a built-in type in another letter case
  (such as `Set`, `Null` or `Callable`) is matched only by its own instances,
  and built-in values only by the lower-case name, in `instanceof`,
  parameters, returns, fields, casts, collections and match patterns, on both
  runtimes. Classes named `Null`, `Any` or `Void` can be used as types.
- Compiling the same program always produces byte-identical bytecode, and
  interface default methods are attached in source order.
- Faster startup when bytecode is not yet cached: each imported module is
  parsed once for cross-module analysis instead of once per importer, and
  module path resolution, stdlib path discovery and `geblang.yaml` parsing are
  cached for the life of a `run`, `test`, `check` or `build` command (a large
  framework import cold-starts about 2x faster; the REPL and editor tooling
  still see new files immediately).
- Typed collection parameters, returns and casts are cheaper: a dict built by
  native code no longer has its keys re-sorted on every check, and
  `list<any>`, `set<any>`, `dict<any, any>` and `dict<string, any>` no longer
  check each element. Results and error messages are unchanged.
- Reading an exported variable that its module only sets during
  initialization costs the same as reading an exported const; variables the
  module reassigns later are still read live.
- Calls into imported modules are faster on the VM (an `alias.fn(...)` call or
  a method call on an imported class instance costs about 15 to 25% less),
  calling a function or closure stored in a variable is about 2x faster, and
  calling a same-module method stored as a value is about 4 to 5x faster.
- `instanceof iterable`, `instanceof iterable<T>`, `case iterable` match
  patterns and `as iterable` accept exactly the values an `iterable` parameter
  accepts (lists, sets, dicts, strings, ranges, generators and classes with
  `__iter` or `__next`), on both runtimes.
- `web.session` `MemorySessionStore` and `web.cache` `MemoryCacheStore`
  (including the bounded cache) time expiry and sweeps on the monotonic clock,
  so a system clock adjustment no longer lengthens or shortens a session or
  cache entry. The Redis, file, database and cookie stores keep Unix-time
  expiry.
- `reflect.methods` lists enum method names, including adopted interface
  defaults, with their declared spelling instead of in lower case, and accepts
  an enum variant, listing its enum's methods.
- Calls into another module are much faster on the VM: a caller now reuses a
  worker for each module it calls and passes arguments without boxing.
  `alias.fn(...)` calls are about 3x faster; method calls on imported
  instances, methods inherited from an imported class, interface defaults,
  static methods and function or closure values from another module are about
  2.5 to 5x faster. A module function that writes a module global no longer
  makes the next call recopy all of that module's globals.
- Object construction is faster on the VM (per-class facts such as the class
  value, abstractness, field initialiser plan and single-constructor match are
  computed once): about 25% for a simple class.
- `dir()` reports class and instance member names with their declared
  spelling instead of in lower case; `dir(Enum)` lists the variants, `values`,
  `fromName` (plus `from` and `tryFrom` on a backed enum) and the methods, and
  `dir(variant)` lists `variant`, `fields` (plus `value`) and the methods.
- `reflect.method(Enum, name)` returns the method unbound: it takes a variant
  of that enum first, then the method's arguments.
- `__call` and `__callStatic` can receive named arguments. Declare
  `(string name, dict<string, any> named)` for named-only calls and
  `(string name, list<any> args, dict<string, any> named)` for mixed calls, as
  overloads beside the existing `(string name, list<any> args)` form. Calls
  are routed by shape; a hook with no `dict` parameter still rejects named
  arguments, and the error names the form to declare.
- Built-in error classes (`Error`, `RuntimeError`, `TypeError` and the rest)
  are class values: they can be stored, passed to functions and other
  modules, compared, used as set members and dict keys, and called with the
  same message rules as calling them by name. `reflect.class("RuntimeError")`
  returns the class.
- `range(n)` is accepted and equals `range(0, n)`, inclusive: `range(3)` is
  `[0, 1, 2, 3]`.
- A `catch` clause can name an interface: it catches a user error whose class
  implements the interface (directly, through a parent class or an extended
  interface), including across modules. Built-in errors never match a user
  interface.
- `reflect.location` reports the `module X;` name for declarations in the
  program being run, the same under `geblang run`, `geblang test` and
  `geblang build` binaries; scripts without a `module` declaration still
  report `""`.
- New `reflect.interface(name)` returns an interface by name, resolved like
  `reflect.class`; it returns null when nothing matches and raises
  `reflect.interface "X" is T, not interface` for other kinds.
- Enums keep their docblocks and source positions: `reflect.doc`,
  `reflect.docs` and `reflect.location` answer for an enum and an enum
  variant, in the same module and across modules.
- `geblang check` checks modules imported inside functions, methods and
  blocks; such imports never count as an import cycle.
- Bytecode caches from earlier builds are recompiled automatically.
- Header dicts passed to http.response hold one entry per header; when two
  keys differ only in case, the later one wins, keeping its spelling.
- web.withHeader on a dict response now replaces a differently-cased existing
  entry and stores the name as spelled in the call.
- Each cookie is sent to the client as its own Set-Cookie header line. A
  response's headers dict holds Set-Cookie as a string for one cookie and as a
  list<string> for several.
- HTTP client responses and `StreamResponse.headers()` no longer comma-join
  repeated Set-Cookie headers; several cookies arrive as a list<string>. Other
  repeated headers keep their comma-joined string.
- Repeated Cookie request headers are now joined with "; ", so `cookie()` and
  `cookies()` find every cookie.
- `web.http` `header()` / `headerValue()` return the first value when a header
  has several.
- Faster direct function calls: when the compiler can prove an argument
  already has the parameter's type, the runtime check for that argument is
  skipped. This covers literals, constructor calls, and typed variables or
  parameters that are never reassigned. Such calls are up to about 30% faster.
  Wrong-typed values still raise the same TypeError.
- Calling a static method through an import alias (`alias.Class.method(...)`)
  no longer looks the class up on every call, and calls into imported modules
  do less per-call bookkeeping when the called module creates no objects with
  destructors.
- Warm start of programs with many nested imports is faster: loading a module
  from the bytecode cache no longer inspects the goroutine stack (about 7% on
  a large framework import).


- `geblang check` (and run, test and build) rejects arithmetic and bitwise
  operators over primitive types the runtime rejects, such as `"n=" + 5`,
  `"ab" * 2`, `true + true` or `1.5 & 1`, when both operand types are known,
  including compound assignment.
- Destructuring into existing typed variables (`[a, b] = v`, `a, b = x, y`,
  `{name} = d`) checks each value against the variable's type on both runtimes
  and in `geblang check`, as a plain assignment does. An int literal widens to
  a float or decimal target; a missing dict key assigns null.
- `geblang check` reports a wrongly typed value written through an index into
  a typed list or dict (`names[0] = 1` on a `list<string>`), and a wrongly
  typed element written by `push`, `insert`, `extend`, `set.add`, `dict.set`
  and similar methods, including through fields and inherited fields. Int
  literals are not widened into float or decimal collection slots, matching
  the runtime.
- `geblang check` checks each branch of a `?:` or `??` value on reassignment,
  `??=` and as a call argument, as declarations already did.
- `geblang check` accepts any value typed `any` written to a typed variable,
  union, inferred `let` or return, leaving the check to run time, and treats
  an untyped `let` that received an `any` value as `any` afterwards.
- `geblang check` reports the parse errors of an imported package module at
  that module's file and line, and of a same-module test file's module, and
  the language server reports an import that reaches a module that does not
  parse.
- Bitwise operators on a float or decimal operand raise `TypeError` on both
  runtimes; the evaluator raised `RuntimeError`.
- Native module functions and built-in value methods, including the built-in
  error methods on error subclasses, accept only list spread: a dict spread
  raises `spread argument must be a list` on both runtimes. User-defined enum
  methods accept dict spread to named arguments.
- A dict, set or list literal spread of the wrong source type raises the same
  `RuntimeError` on both runtimes; objects with an `items()` method are no
  longer dict spread sources.

### Fixed

- On the evaluator, a subclass method whose parameter names a class or
  interface through another module's exported `type` alias now overrides the
  parent method, as it already did on the VM. Calls to it no longer fail with
  "ambiguous overload".
- `geblang test` reports semantic errors in a test file, such as using `io` or
  `sys` without importing it. The test runner's own imports previously hid
  them, so a file `geblang check` rejected could still pass.
- `io.stdout()` and `io.stderr()` handles write to the program's original
  streams. Redirecting stdout or stderr to such a handle while already
  redirected no longer crashes the process with a stack overflow; output sent
  to it reaches the terminal.
- `geblang check` and the runtimes accept native-function arguments typed by a
  generic type parameter again (`math.abs(x)` with `T x`); the static argument
  check had rejected them.
- An async (non-generator) call is typed as `Task` of its declared return
  type: `Task<int> t = work(1);` is accepted, including for overloads, while
  `int x = work(1);` and a `Task<string>` for an `int` result are reported by
  `geblang check`.
- On the VM, test classes run `setup`, `teardown`, `setupClass` and
  `teardownClass` hooks inherited from a base class in another module, as on
  the evaluator.
- `math.min`, `math.max` and `math.clamp` accept strings in static checking,
  as they always did at runtime; `net.joinHostPort` accepts an int port
  (0-65535).
- Handle-taking `io` functions still accept a `streams.IOStream` in place of
  its handle, but `io.print` / `io.println` print the stream object itself on
  every runtime. `io.close(stream)` on a `streams.IOStream` marks it closed,
  so a later `stream.close()` does nothing.
- `datetime.fromUnixMillis` no longer overflows past the year 2262; every
  int64 millisecond value, including negative ones, maps to the correct
  instant.
- Decimal database parameters bind as their exact decimal text instead of
  being rounded to 10 places; a repeating decimal such as `1 / 3` is rounded
  to 20 fractional digits.
- The placeholder binder no longer applies MySQL backslash escapes inside
  backtick identifiers, ignores a PostgreSQL `$` that continues an identifier
  or has no closing tag, and treats `E'...'` as an escape string only when `E`
  stands alone, so placeholders after these constructs bind correctly.
- JWT `exp` / `nbf` checks no longer overflow with a leeway on extreme claims,
  and fractional NumericDates never widen the valid window (`exp` rounds down,
  `nbf` rounds up).
- `crypt.passwordHash` raises `ValueError` when `cost` is given without an
  `algorithm`; pass `"algorithm": "bcrypt"` to use a bcrypt cost.
- Archive entry names with a component ending in `.` or a space, containing
  `:`, or naming a Windows device (`CON`, `PRN`, `AUX`, `NUL`, `COM1`-`COM9`,
  `LPT1`-`LPT9`, with or without an extension) report `safeName` false and are
  refused by `archive.extract` and the streaming writer on every platform.
- A cancelled task raises `CancelledError` at an `await` (or `async.await`) of
  a plain non-task value too, so a loop of such awaits stops.
- `jobs` workers claim due work with an indexed `run_at_ms` range lookup
  again; the clock-rollback-safe check for immediate and zero-delay retry jobs
  runs only when nothing is due.
- `geblang lsp` and `geblang dap` reject wildcard `--host` values (`0.0.0.0`,
  `::` and other unspecified forms) and ask for a concrete interface address.
- `geblang build --native` (experimental) supports `json.stringify` with the
  `indent` and `sortKeys` options.
- Cancelling a task interrupts `Mutex.lock`, `RWMutex.lock` / `rlock` and
  `WaitGroup.wait` with `CancelledError`. An abandoned lock wait never
  acquires the lock later, and cancelling a group wait preserves its count.
- `metrics.toPrometheus` raises `ValueError` identifying an invalid metric
  name without changing stored data or emitting malformed exposition.
- Undefined functions produce one source-located diagnostic. Single-signature
  generic argument errors explain invariance and show expected and actual
  types. Nested-call argument errors name the rejecting outer function.
- Primitive method calls validate statically known callback signatures and
  argument types, including callback/initial-value order for `reduce`.
- Reflection errors for a non-function export include its requested name on
  both runtimes, including import aliases and names read from variables.
- Union parameters contextually type integer literals: prefer `int` when
  accepted, otherwise use the sole `float` or `decimal` alternative. When both
  are possible, use an explicit cast. Integer variables retain their type.
- Behind `trustedProxies`, an `X-Forwarded-For` / `-Proto` / `-Host` header
  sent on several lines is read as one comma-separated list, so a
  client-supplied first line cannot hide the address a proxy appended.
- `web.sse` treats CRLF, CR and LF all as line breaks in `data` bodies and
  comments, so every line becomes its own field. An event name or `id`
  containing CR or LF throws `ValueError`.
- A dotted decorator name such as `@Tag.mark` is always metadata on the VM
  too; previously it could call a static method of the same name.
- `geblang check` no longer counts a decorator whose case differs from an
  imported name as a use of that import, so the unused-import warning now
  reports it.
- Session store `clear` also deletes any session id set earlier on the same
  response.
- `json.parseAs`, `yaml.parseAs` and `toml.parseAs` on the VM now use a
  constructor parameter's default when its key is absent, matching the
  evaluator. Previously they failed with `missing field`.
- parseAs now matches keys to constructor parameters by their declared names
  on the VM (`userId` reads `userId`), and a default can refer to earlier
  parameters on both runtimes.
- Db row mapping (`Rows.as`, `mapTo`, `queryOne(Class, ...)`) needs columns
  only for required constructor parameters. A defaulted constructor parameter
  with no column takes its default.
- Db row mapping reads class metadata once per class, so repeated
  `queryOne(Class, ...)` calls are faster, and mapping is safe from concurrent
  tasks and request handlers.
- A decorator that returns its target unchanged now works on the bytecode VM
  in every position (function, method, static method, constructor, class),
  including when the decorator is imported with `from m import f` or an alias.
- Class and member decorators now run on the bytecode VM when the class
  declaration is reached, in source order with top-level variable
  initialisers, also when a module runs on import. They can read module
  variables declared above the class, as on the evaluator.
- The bytecode VM now raises the catchable `"Name" is not declared` error when
  code reaches a class or enum before its declaration has run (construction,
  static member access, use as a value), matching the evaluator; `instanceof`
  against such a class is `false`.
- A subclass override decorated with a forwarding wrapper such as `func(any
  ...args)` now replaces the parent method on the evaluator instead of failing
  with `ambiguous overload`, matching the VM.
- A module's decorators now run once per declaration on the VM; calls into the
  module from other modules, async tasks and concurrent request handlers reuse
  the decorated results instead of running the decorators again.
- `reflect.class` given a value that is not a class, instance or name string
  now raises `reflect.class expects class, instance, or name string, got
  <type>` on both runtimes.
- A decorated top-level function used as a value now calls the decorated
  function on the VM, matching the evaluator.
- a method of a generic class whose parameter or return type names a generic
  class through an import alias, such as `bx.Box<T>`, now accepts the matching
  instance once `T` is bound, on both backends. A same-named class from
  another module is still rejected.
- a class value from the entry file passed to a parent constructor, a parent
  method or a decorated function in another module keeps its identity.
  `reflect.fields` and decorator reflection there now see the right class.
- Calling an inherited overload through a parent-typed variable or parameter
  no longer fails with a TypeError on the VM, and `geblang check` no longer
  reports "no matching overload" for a call an inherited overload accepts.
  Inherited overload errors name the receiver's class on both runtimes.
- On the VM, an imported class that extends a class from another module now
  inherits default methods from a cross-module interface it implements.
- Implementing an imported class or extending an imported interface, directly
  or through an alias, raises "is not an interface" / "is not a class" on the
  VM as it did on the evaluator, and `geblang check` reports it statically.
- On the evaluator, calling methods on a raw generic instance no longer binds
  its type parameter; `reflect.typeBindings` stays `{}` as on the VM.
- A subclass that renames an inherited type parameter
  (`class Sub<X> extends Box<X>`) leaves the parent's parameter unbound when
  created raw and binds it through every level when given type arguments.
- A class or interface whose `extends` chain loops back on itself, including
  through a type alias, is rejected before the program runs with
  `inheritance cycle: A -> B -> A`. Previously the VM and `geblang check` could
  hang.
- Errors and stack frames raised inside an interface default method inherited
  from another module name the implementing class rather than the interface.
- Interface defaults reach classes across chains of several modules (a class
  extending an imported class that implements an interface from a third
  module) on the VM, through method calls, named arguments, method values and
  `reflect.method`. A class's own interface defaults take precedence over a
  method on an imported parent class.
- Method values of inherited interface defaults (`let f = obj.method;`) work on
  the VM.
- Fields from imported interfaces are type-checked on write and listed by
  `reflect.fields` on the VM.
- On the evaluator, errors and stack frames from enum methods and the
  interface defaults an enum inherits name the enum (`Mode.typed`).
- On the evaluator, a class extending one declared later in the module no
  longer runs the later class's static initialisers and method decorators
  early; they run in source order, as on the VM.
- On the evaluator, `extends` and `implements` clauses may name a type alias
  of a class or interface declared later in the module.
- Fields an interface declares, directly, through interface `extends` or from
  an imported interface, can be assigned from outside the class, including
  compound assignment. Writes are type-checked at run time and by
  `geblang check`.
- Enums can call default methods of imported interfaces and their ancestors
  from any module, with named arguments; stack frames inside the default name
  the enum. `reflect.method(variant, name)` returns the method bound to that
  variant.
- Reading a method off an enum variant without calling it
  (`let f = Status.Active.describe;`) gives a function bound to that variant,
  for own methods and inherited interface defaults.
- On the VM, calling a method on an enum variant declared in the main script
  from inside an imported module no longer runs the wrong function.
- `v instanceof A & B` and an intersection alias are true when the value
  satisfies every member, including nullable aliases, mixed unions and imported
  aliases. Match type patterns agree, and `geblang check` no longer reports a
  false error after narrowing to an intersection.
- `geblang check` resolves a generic class's type arguments through `extends`
  clauses, so `Box<int> b = Pair<string, int>()` with
  `class Pair<A, B> extends Box<B>` is accepted and `Box<string>` is rejected.
- `clone.deep` of an interface keeps its source location, default methods and
  fields.
- `geblang build --native` (experimental): type aliases used as generic type
  arguments (`list<Id>`, `dict<Name, Id>`, `Id[]`) are resolved; an alias of a
  union or intersection used as a type argument reports a diagnostic instead of
  failing in the Go build.
- Static initialisers can refer to their own class by name on both runtimes:
  earlier statics are visible, literal statics hold their value from the
  start, and computed statics read as null until their initialiser runs.
- A field decorator that cannot accept its arguments, or throws, raises its
  own error and error type on both runtimes, with a single stack frame.
- `reflect.function("name")` and `reflect.method(Class, name)` are callable on
  the VM, and `reflect.function(value)` accepts user functions there.
- An enum value can be cast to an interface it implements, including a parent
  interface, on both runtimes, and a default returning `list<T>` works on
  enums.
- `geblang check` no longer rejects a class whose local interface extends an
  imported generic interface as unrelated to that interface.
- Diagnostics for expressions inside `${...}` interpolation point at their real
  source column.
- `geblang build --native` (experimental): list and dict literals take the
  declared element type, so `list<any> xs = [1, 2]`, `list<int | float>` and
  union aliases such as `list<Num>` build and run, including nested literals,
  arguments, returns, assignments and field defaults.
- Collection element checks honour generic interface arguments:
  `list<Holder<int>>` (and dict, set, `T[]` and nested shapes) accepts
  classes, subclasses, extending-interface implementers and enums that bind
  `int`, rejects ones that bind another argument, and accepts raw implementers.
- A generic interface imported with `from ... import` (plain or aliased) is no
  longer wrongly rejected by the VM's compile-time argument, return, field and
  declaration checks.
- `reflect.location` works on cached modules and built binaries; it returned
  null there for functions and classes reached by name.
- Calling a method from `reflect.method` or `reflect.staticMethod` with bad
  arguments raises the same errors as calling the method value: a
  per-parameter `TypeError`, `Class.m missing argument x`, or
  `Class.m expects at most N arguments, got M`.
- `geblang build --native` (experimental): an existing typed list or dict can
  be passed where a wider element type such as `list<any>` or
  `dict<string, any>` is declared, as an argument or a typed local's initial
  value, when the receiving name is only read. Other such uses get a build
  diagnostic instead of a Go compile failure.
- Negative number decorator arguments such as `@range(-1, 5)` work on the
  evaluator as well as the VM.
- A call that both omits a required argument and passes a mistyped one,
  including a field decorator write or a call through `any`, reports the
  missing argument on both runtimes.
- Generic interfaces imported with `from m import Holder as RH` keep their
  type arguments: `RH<int>` rejects a class implementing `RH<string>` on the
  VM, and `instanceof RH<string>` and `match` cases on aliased generic
  interfaces match on both runtimes.
- Zero-argument `dir()` in a script runs on the evaluator fallback and is
  reported by `geblang check` as a `vm-unsupported` warning instead of a
  compile error.
- An enum implementing a generic interface with default methods no longer
  fails with an unbound `list<T>` return error on the evaluator fallback path.
- `geblang build --native` (experimental): static fields are supported,
  including reads, writes and compound assignment from methods, static
  methods, functions, closures and other modules, inherited statics, and the
  interpreter's declaration order. List mutation through a parameter or a call
  result, negative list indexes, and arguments to functions in other modules
  build. Forms the native build cannot reproduce faithfully are build
  diagnostics.
- Reading, assigning or calling a static member through an instance gives the
  same error on both runtimes, naming the form to use:
  `Config.level is a static field; read it as Config.level`.
- `list.removeAt` with an out-of-range index reports `list index out of range`
  on both runtimes, and non-int index errors from `removeAt` and `insert` read
  `index must be int, got <type>`.
- `geblang check` reports a line and column for every semantic error,
  including reassignment type mismatches, duplicate overloads, missing
  interface methods and failed generic constraints.
- `geblang build --native` (experimental): a missing typed dict key reads as
  null, and classes, interfaces and enums imported from another module build.
- On the VM, static field writes are no longer lost when the writing code runs
  through a decorated member, a generator or async method, a deferred call, a
  callback run by a native function such as `list.map`, or, across modules,
  through named arguments or a `parent()` constructor or method chain.
- On the VM, `assertThrows` and `assertThrowsOf` run their callable when the
  test class extends a `test.Test` subclass imported from another module.
- Calling a method that a built-in type does not have reports
  `unknown method TYPE.NAME` on both runtimes whatever the argument count, and
  reading a missing member of a built-in value as a field reports
  `TYPE has no field NAME`.
- On the evaluator, calling an overloaded enum method positionally selects the
  matching overload.
- Values returned by `reflect.method` accept named arguments for overloaded
  methods and can be passed to native callbacks such as `list.map`.
- Static method calls on a subclass find overloads it inherits from a parent
  class declared in another module.
- `toString()` works on lists, dicts, sets and ranges on both runtimes and
  returns the same text as `as string`.
- `string.matchesRegex`, `splitRegex` and `replaceRegex`, `list.concat`,
  `list.chunk` and `list.windowed` raise the same method-named argument errors
  on both runtimes (for example `string.matchesRegex expects a string
  pattern`).
- A static call that matches no overload, where some overloads come from a
  parent class in another module, raises `no matching overload for
  Class.name` on both runtimes, and `reflect.staticMethod` of an overloaded
  static renders as `<func name>` on both.
- `++` and `--` on a decimal or float variable work on the evaluator, and
  `geblang fmt` keeps the space in `- -x`.
- On the VM, writes a module's own functions made to that module's globals are
  no longer lost between calls (string-literal appends such as
  `label += "b"`, and `++`/`--` used as a statement).
- On the evaluator, `from m import items` no longer freezes the module's own
  list or instance, so the module's later mutations work.
- Reading, writing, compound-assigning or incrementing an instance field that
  does not exist raises `C has no field x` on both runtimes.
- When no inherited static overload accepts the arguments, the error names the
  class the call went through (`no matching overload for B.s`), including
  through a class held in `any`, static method values and
  `reflect.staticMethod`.
- On the VM, reading a name after writing it through `__set` calls `__get`
  instead of failing with `has no field`.
- A method decorator that returns a bound method value keeps that method's own
  receiver as `this`, and the decorated method's body still sees the instance
  it was called on, on both runtimes.
- Overloaded static methods inherited from a class in another module work
  through every call form on a local subclass (direct, through `any`, named
  arguments, spread, static method values and `reflect.staticMethod`); a
  failed selection names the class the call was made on, once, with the
  method's declared case.
- Functions, methods and closures may refer to names bound by a top-level
  destructuring declared later in the file, as with a plain `let`.
- A method decorator that returns a bound method value passes the decorated
  call's instance to the original method body when the wrapper is async or a
  generator, or calls the body from an async function or generator it starts,
  including across modules.
- A named-argument static call that neither a class's own overload nor one
  inherited from a class in another module accepts reports
  `no matching overload for <Class>.<method>` on the VM, as on the evaluator.
- Awaiting an async function or method whose decorator returns an async
  wrapper (a bound method, closure, nested function or static method, from any
  module) gives the wrapper's final value on the VM instead of a nested Task.
- Calling a `reflect.method` value of an async method returns a single Task on
  the evaluator, so awaiting it gives the method's value.
- A named-argument call to a static method compiles and runs when only an
  overload inherited from a class in another module accepts the names.
- Inside the wrapper of a decorated nested async function, `next(x)` returns
  the body's value on the VM instead of a Task.
- Assigning an overloaded decorated async function's call to a `Task` variable
  no longer reports "no matching overload" on the evaluator.
- On the evaluator, calling a generator or async enum method no longer gives
  its variant as `this` to the next call, such as a bound method value.
- `reflect.function` accepts a method reflected with `reflect.method` on the
  VM, as on the evaluator, and rejects any other value with
  `reflect.function expects function, got <type>` on both runtimes.
- A module imported under two names (`import shapes; import shapes as geo;`)
  names itself in call errors the way the call was written, on both runtimes.
- Async methods with two or more stacked decorators imported from other
  modules keep their receiver on the VM instead of failing with
  `method receiver is not available`.
- On the evaluator, `reflect.method` and `reflect.staticMethod` values of a
  decorated method call through the decorator chain like a direct call, and
  `reflect.parameters` and `reflect.returnType` report the declared signature.
- A wrong argument type passed to a decorated method, static or enum method
  raises a `TypeError` naming the member (`C.two expects string for parameter
  'label', got int`) on both runtimes.
- On the VM, a method call compiled before a subclass declared later in the
  same file that overrides the method ran the base class method instead of
  the override. This had been the case since 1.0.4.
- A method, static or constructor call compiled before a later overload in the
  same class body picked the wrong overload on the VM, or failed with a type
  error; an integer literal passed to a method where a subclass declared later
  adds an int overload now selects that overload.
- Constructors, static methods and parent methods declared after the code that
  calls them, including calls with named arguments, compile and select the
  right overload on both runtimes, and calling a generic function before its
  declaration no longer fails with `expects T`.
- A class named like a built-in type in another case, such as `Set` or
  `List`, is accepted as a parameter, return, field, collection element and
  cast type on the VM.
- A method wrapped by an async decorator from another module, called by many
  tasks at once, no longer sometimes runs against another task's instance, and
  the related data race is fixed.
- A decorated method's original body kept by an imported decorator and later
  called from an async task with no receiver no longer picks up the receiver
  of an unrelated decorated call, and a cross-module function reached through a
  callback from an async task no longer runs with another call's state.
- On the VM, an integer literal passed to a float or decimal parameter widens
  when a module calls a method on an instance of an importing module's
  subclass, an inherited interface default, or a static method inherited from
  another module, and named arguments to such methods bind by name instead of
  by position.
- `reflect.methods` and `dir` on the VM list the interface defaults a class,
  instance or enum adopts, including defaults from interfaces in other modules.
- On the VM, a function or closure handed out during a decorated method call
  and later called from an async task no longer runs with that method call's
  receiver.
- On the VM, a decorated method's original body kept by a decorator and called
  from inside an unrelated decorated method's call no longer runs with that
  other call's instance as `this`; it throws for want of a receiver, as on the
  evaluator. A decorated method called from inside another decorated method's
  call runs its original body with its own instance.
- Calling a missing method on a class that extends `test.Test` reports
  `unknown method Class.name` on the VM instead of `unknown class Test`, and a
  missing method called with named arguments reports `unknown method` on the
  evaluator too.
- A call that reaches `__call` or `__callStatic` with named arguments raises
  the same error on both runtimes:
  `X.name is handled by __call, which does not accept named arguments`.
  Previously the VM dropped the names from a static call.
- A callable decorator on a constructor wraps construction on the VM as it
  already did on the evaluator: the wrapper receives the bound arguments,
  calling the original runs the constructor body, and construction still
  returns the instance. The automatic parent constructor runs before the
  wrapper, and a decorated constructor that calls `parent(...)` itself no
  longer also runs the parent's no-argument constructor on the evaluator.
- Editor completion and hover show the correct result types for
  `reflect.methods`, `reflect.staticMethods`, `reflect.interfaces`,
  `reflect.interfaceParents` and `reflect.parent`, and `reflect.exports` as
  taking a module value.
- A class's own `__call` no longer shadows a method inherited from an imported
  parent class or an imported interface default on the VM.
- An integer literal passed to a function value now widens to a `float` or
  `decimal` parameter on the VM, as a direct call does, including imported
  functions and overload sets held in variables.
- A module-global assignment made before a throw is kept on the VM however the
  call was dispatched.
- Interface defaults and methods inherited from imported parents can be called
  from async tasks and generators on the VM.
- A parent constructor reached through `parent(...)` runs its own automatic
  parent constructor on the evaluator, as on the VM; a user-defined error
  subclass also runs its parent's no-argument constructor.
- Decorated constructor overloads are chosen by their declared signature on
  the evaluator (also in `parseAs`), so they are no longer reported as
  ambiguous and a decorated constructor that needs arguments is skipped by the
  automatic parent search.
- Reading and writing class static fields from concurrent tasks is no longer
  a data race on the evaluator. A read-modify-write such as `+= 1` is still not
  atomic.
- An interface default method inherited from another module runs in that
  module's scope on the evaluator, as on the VM: it reads and writes that
  module's globals and calls its functions and imports.
- Fixed a data race when the main script defined or decorated classes while
  other threads were calling its functions, for example from server handlers.
- An error class that declares no constructor runs the nearest ancestor
  constructor that takes no arguments, on both runtimes, and keeps the fields
  its ancestors declare. Its optional message (positional or `message:`)
  replaces one the ancestor set with `parent(msg)`, also when the class is
  constructed from another module on the VM.
- A class that extends an error class from another module, directly or
  through several modules, is an error class on the VM too: it can be thrown,
  caught by any ancestor and checked with `instanceof`, and keeps inherited
  fields and messages.
- An error class without its own constructor accepts the optional message,
  positionally or as `message:`, even when it or an ancestor declares fields.
- Passing more than one argument to an error class without its own
  constructor raises `X expects zero or one argument` on both runtimes; the
  evaluator used to ignore the extra arguments.
- Calling a class held in a variable, list or parameter accepts named
  arguments, defaults, overloads and dict spread as calling it by name does;
  the VM used to reject named arguments.
- Named arguments to an error class that declares a constructor bind on the
  evaluator.
- An error class that declares a constructor gets its message only from
  `parent(msg)`; the evaluator no longer uses a string argument the
  constructor does not pass on.
- The optional message of an error class without its own constructor must be
  a string: any other value, including null, raises
  `X message must be string` on every call shape, and `geblang check` reports
  it when the type is known. Another argument name raises
  `X has no parameter name`.
- Spread and dict spread work when calling a user error class without its own
  constructor by name on the VM.
- `parent(msg)` and `parent(message: msg)` into an error class without its own
  constructor set the message, after that class's ancestors' no-argument
  constructors run. `parent(...)` into a built-in error class applies the same
  checks: a non-string message or more than one argument raises an error
  instead of being ignored.
- Spread arguments to built-in error classes work on the VM:
  `RuntimeError(...["msg"])` and `RuntimeError(...{"message": "msg"})` set the
  message, and a wrong type, too many arguments or another name raise the
  documented errors on both runtimes.
- `parent(...args)` expands list and dict spreads on the VM for every kind of
  parent, including overloaded constructors and error parents.
- Spreading an empty list into a class with no constructor passes no
  arguments on both runtimes instead of raising on the evaluator.
- On the VM, `reflect.class("Name")` returns the class itself: it can be
  called with positional, named and spread arguments, equals the class, and
  works with `typeof`, `instanceof` and every reflect call.
- `reflect.class` and `reflect.function` given the name of something else
  raise `reflect.class "X" is T, not class` (or `not function`) on both
  runtimes; a variable holding a class resolves to that class.
- Exports can be called through a module value from `reflect.module`,
  including with named and spread arguments, on both runtimes.
- `==`, `!=`, set membership and dict keys treat function values the same way
  `is` does, so `reflect.function("helper") == helper` is true, including for
  imported functions, overload sets and `reflect.staticMethod` results.
- On the VM, `reflect.function` and `reflect.class` given a name computed at
  run time resolve it as they do the literal name, including non-exported
  top-level functions, and they see local variables and parameters as on the
  evaluator. A `"prefix.name"` lookup whose prefix is not a module raises
  `reflect lookup "x.y": x is not a module` on both runtimes.
- `reflect.function` no longer finds a function another module does not
  export: it returns null by bare, computed or qualified name on both
  runtimes. A module still finds its own non-exported functions.
- `reflect.staticMethod(K, "name")` of an overloaded static is the same value
  as `K.name`; an inherited overloaded static compares equal to the parent's
  on the VM, as on the evaluator.
- `reflect.parentClass` returns a built-in error parent as its class value:
  `reflect.parentClass(AppErr) == RuntimeError`, and the walk continues
  through the built-in hierarchy to `Error`.
- `reflect.function` and `reflect.class` by name skip a top-level variable
  that has not been declared yet, so `any ov = reflect.function("ov");` finds
  an imported `ov` on the VM, as on the evaluator.
- Error values reflect as instances of their error class: `reflect.parent`,
  `reflect.parentClass`, `reflect.class`, `reflect.methods`, `reflect.fields`
  and the other class-or-instance reflect calls answer for the error's class.
- When several loaded modules export the same function name, a bare-name
  `reflect.function` picks the module whose name sorts first alphabetically,
  as `reflect.class` does, instead of depending on import order or chance.
- Values of user error classes are instances of their class: methods (own,
  inherited, interface defaults, from imported error classes), `this`, field
  assignment, method values, overloads, named arguments, static methods,
  magic methods such as `__string`, `@immutable` and destructors work on
  errors before they are thrown and after they are caught, in any module.
  Previously calling a method declared on an error class failed.
- A `catch` clause binds the same error instance that was thrown, so field
  changes made before a rethrow are kept; the rethrown error keeps the stack
  trace of its first throw.
- `getMessage()`, `getClass()`, `stackTrace()`, `frames()` and
  `hasStackTrace()` are available on user error classes too, and a class may
  override them.
- `reflect.getField`, `reflect.setField`, `reflect.typeBindings`, `dir` and
  `json.stringify` accept user error values as they accept other instances,
  and `reflect.method` binds the method to the error. A user error value used
  as a set member or dict key is keyed by identity, like other instances.
- `errors.wrap` keeps the wrapped error's class ancestry, fields and methods,
  so `catch` clauses, `instanceof` and `errors.is` match it as they match the
  original.
- `reflect.constructors`, `reflect.staticMethod`, `reflect.doc` and
  `reflect.docs` accept an instance and answer for its class on both
  runtimes, and reflection on instances of classes from another module gives
  the right answer on the VM instead of `[]` or null.
- Running, testing or building a program whose imported module has a syntax
  error reports that module's parse errors as `file:line:col` lines and
  stops, instead of a misleading error at the call site; `geblang build` no
  longer produces a binary that fails at launch. Load errors for modules
  imported inside a function name the file, line and column.
- Union catch types such as `catch (IOError | TypeError e)` catch only errors
  matching one of their arms; previously they caught every error.
- `reflect.doc`, `reflect.docs`, `reflect.interfaceMethods` and
  `reflect.interfaceParents` raise for an interface name string on the VM, as
  on the evaluator; pass the interface itself.
- `catch (any e)` and `catch (?any e)` catch every error a plain `catch`
  catches, including as a later clause; `FatalError` is still never caught.
- Type and other static errors in imported modules are reported before the
  program runs, as `file:line:col: message`, by `geblang run`, `geblang test`
  and `geblang build`. Errors from lazily imported or cached modules name the
  file.
- When an imported module does not parse, `geblang check` reports only its
  parse errors, without misleading follow-on errors in the importing file.
- An interface can extend an interface brought in with
  `from module import Name`, with or without an alias, on both runtimes.
- `catch (Alias e)` matches an aliased from-imported error class or interface
  on the VM.
- An interface that extends an imported class is rejected on the VM and by
  `geblang check` with `"Name" is not an interface`, as on the evaluator.
- redis: commands no longer fail with TimeoutError when issued more than 5
  seconds after connecting. Each command now gets its own I/O deadline, set
  with `redis.connect(address, {timeoutMs})` (default 5000, 0 disables it).
- redis: a command that times out or loses its connection part-way through a
  reply now closes the client; later calls raise a clear 'connection is
  closed' error instead of misreading the stream. `close()` can be called more
  than once.
- redis: an error reply nested inside an array reply is now read to the end
  before it is raised, so the next command's reply is not corrupted.
- http.Response header names are now case-insensitive and stored once,
  spelled as most recently set: withHeader replaces a header whatever casing
  it was set with before, and headers(), header(), toDict() and the response
  written to the client no longer carry a stale duplicate (for example
  withHeader("HX-A", "1").withHeader("HX-A", "2") now yields only
  "HX-A": "2"). Headers received over the network keep Go's canonical names.
- Assigning to a variable inside a branch narrowed by `instanceof`, a null
  check or an early-return guard is now checked against the variable's
  declared type, not the narrowed one: `any v = x; if (v instanceof string) {
  v = null; }` and `?string s; if (s != null) { s = null; }` are accepted.
- After such an assignment the variable takes the assigned value's type for
  the rest of that block, and goes back to its declared type after nested
  blocks, closures and loops that assign it, so a later method call is checked
  against the right type.
- Reassigning `null` to an `any` variable or parameter is accepted by `geblang
  check`, matching declarations, fields and both runtimes.
- Setting several cookies on a response now keeps all of them:
  `withHeader("Set-Cookie", ...)`, `web.withHeader` and the `web.http` cookie
  helpers (`cookie`, `cookieOptions`, `withCookie`, `withCookieOptions`,
  `deleteCookie`) add the cookie and replace only an earlier cookie with the
  same name. Previously only the last cookie was kept.
- `geblang build` is reproducible: building the same program twice produces
  byte-identical binaries, and an error in an imported module is always
  reported in the same form.
- On the VM, a `let` later assigned a value from an `any` source checks and
  dispatches on the value actually stored, not its first inferred type.
- On the VM, an `http.listen` or `http.serve` callback closure whose first
  parameter is typed `Request` receives a Request object instead of a dict.
- VM operator errors name the operator (`unsupported operands for +: int and
  string`) instead of an opcode number.
- Classes exported by native modules, such as `http.Request(dict)`,
  `net.IpSet()` and `re.Pattern()`, can be called on the VM directly, through
  `from ... import` or as a stored value.
- The VM no longer assumes a call's result type from a top-level function or
  class of the same name when a local, parameter or loop variable shadows it,
  and a local named like a class is called as that local.
- Destructuring into existing variables on the VM no longer leaves values on
  the stack, which could corrupt a later call.
- Destructuring a list that is too short, or a value of the wrong shape,
  raises the same `RuntimeError` on the VM as on the evaluator (`cannot
  list-destructure T`, `cannot dict-destructure T`), including loop and
  comprehension binders.
- Calling a value that is not callable, or an interface exported by a native
  module, raises `X is not callable` before evaluating the arguments on the
  VM, as on the evaluator.
- A call to a missing native module member raises `unknown function
  module.name` on both runtimes, naming the module canonically when it was
  imported under an alias.
- `web.http` `Request.cookies()`, `cookie()`, `query()` and `form()` keep
  values that contain `=` or `?`.
- The evaluator supports `**` with a decimal operand, and gives the VM's
  messages for decimal `//` by zero and a negative int exponent.
- A fault inside a multi-line statement reports the line of the faulting
  sub-expression on both runtimes.
- A fault inside a generator or async task shows the frames and line of the
  code that resumed it, and a fault in top-level code carries a `<top level>`
  frame at its line.
- Errors caught inside implicitly called dunders, decorated functions and
  methods, higher-order callbacks, imported functions and constructors, test
  methods and an exported `main()` list every caller frame on the VM, with no
  line 0 frames, matching the evaluator.
- Stack traces on the VM no longer show an extra `<closure>` frame for
  comprehensions or spread literals.
- List `contains`, `indexOf`, `lastIndexOf`, `remove`, `unique`, `search`,
  `uniqueBy` and `containsBy`, dict `search`, the `in` operator and
  `collections.contains` compare through a class's `__eq` on both runtimes,
  and an error thrown by `__eq` reaches the caller.
- Error methods (`getMessage` and the rest) can be taken as method values, run
  under `defer` on the VM, and an override declared in another module is no
  longer shadowed by the built-in on the VM.
- A deferred method value of a built-in value checks its named arguments on
  the VM.
- The reference manual describes the nested collection write barrier
  correctly.

## 1.47.1

### Added

- `io.isReadable(path)` and `io.isWritable(path)` report whether the current
  process can read or write a path, using the operating system's access check.
  They return `false` for missing paths instead of raising. `pathlib.Path` gains
  matching `isReadable()` and `isWritable()` methods.

### Fixed

- Static checking recognizes locally declared descendants of a qualified
  imported parent when cross-module class information is unavailable.
- Immediate jobs and zero-delay or manual retries remain ready when the database
  clock moves backward. Workers no longer finish draining with that work left
  pending; delayed work keeps its schedule and ready-job age stays nonnegative.
- LSP and DAP TCP servers bind to loopback by default. `--host` selects another
  interface explicitly. CLI help now lists their TCP options, all formatter
  options and the `--vm` alias.
- The `io` handle functions accept a `streams.IOStream` (for example from
  `streams.memory()`) in place of its handle, and the `streams` helpers
  (`readAll`, `copy`, `copyN`, `limit`, `buffer`, `tee`) accept native `io`
  handles. Other values raise `TypeError` instead of an internal reflection
  error.
- `geblang check` warns when `this.x(...)` names a field rather than a method;
  call the stored value with `(this.x)(...)`.
- `geblang check` no longer reports an import as unused when it is reached only
  through a `reflect.function`, `reflect.class` or `reflect.module` name lookup.
- On the VM, `reflect.function` and `reflect.class` with a name containing
  more than one dot (`"web.http.Request"`) no longer fail to compile: a
  function lookup returns `null` and a canonical class name resolves, as on the
  evaluator.
- Editor completion describes the low-level `async.sync`, `async.atomic` and
  `async.channel` handle functions instead of labelling them internal.
- `geblang help` lists every help topic, including `worker`, `resolve`, `bind`
  and the new `licenses` topic (`geblang licenses --help`), and the build
  summary line points to `geblang help build` for the full option list.
- `pathlib.Path.isFile()` is true only for regular files. Devices, sockets and
  FIFOs were previously reported as files.
- `schema.validate` and `schema.validator` enforce `minimum`, `maximum`,
  `minLength`, `maxLength`, `minItems`, `maxItems` and `nullable`, as
  documented. These keywords were previously ignored, so values outside the
  bounds passed validation. Every violation is now reported with its path.
- An error thrown by a callback that a native function invokes, such as a
  `web.handle` route handler, is traced through every caller on the VM, as on
  the evaluator. The VM previously reported only the callback's own frame.
- A return-type `TypeError` is reported from inside the returning function, at
  its `return` statement, on both backends. The evaluator previously started
  the trace at the caller.
- `geblang fmt` gives the same result when run twice on a call whose argument
  indexes or reads a member of a call taking a function literal, such as
  `f("x", g(func(): void { ... })[0])`. The second run previously split the
  outer call one argument per line.
- An integer literal passed to a `float` or `decimal` parameter is typed by the
  parameter on the VM for every call shape, as on the evaluator: closure
  values, named arguments, and functions, constructors, methods, static
  methods, method values and `parent` calls into another module. The VM
  previously rejected the `int` for most of these.
- `parent(...)` and `parent.method(...)` accept named arguments when the parent
  class is in another module. The VM previously rejected them at compile time.
- An integer literal outside float range is an error where a `float` is
  expected (`integer literal ... is too large for float`) instead of silently
  becoming infinity. Literals within range still round to the nearest float.
- Database queries keep their dialect's syntax when placeholders are bound:
  PostgreSQL `::` casts work (they were rewritten into placeholders, so even
  `select '7'::int` failed), PostgreSQL dollar-quoted strings and MySQL `#`
  comments are left alone, and a string ending in a backslash, such as
  `'C:\'`, no longer hides the placeholders after it on SQLite and
  PostgreSQL.
- `crypt.jwtVerify` (and `jwtVerifyRS256` / `jwtVerifyES256`) reject a
  token that has expired (`exp`) or is not yet valid (`nbf`), returning
  `null` as for a bad signature. Previously only the signature was checked.
  `opts.leewaySeconds` allows for clock skew and `opts.now` fixes the clock
  in tests.
- Database rows convert by column type: `numeric`/`decimal` columns are
  `decimal` (they were strings on PostgreSQL and MySQL), PostgreSQL `bytea`
  is `bytes` (it was a string), date and timestamp columns are
  `datetime.Instant` with their fractional seconds (they were strings), and
  SQLite `BOOLEAN` columns are `bool`. MySQL booleans remain `int`. A
  `datetime.Instant` can be passed as a query parameter.
- An `Instant` used as text (interpolation, `as string`, printing,
  templates) is its RFC 3339 form, and a `Duration` its `toString()` form;
  values inside a printed list or dict keep the inspection form.
  `json`/`yaml`/`toml.stringify` write an `Instant` as RFC 3339 (they
  rejected it), and `parseAs` reads one back into an `Instant` field.
- `datetime.Instant` and `datetime.Duration` keep fractions of a second
  down to the nanosecond: an RFC 3339 string with a fraction keeps it, the
  new `datetime.fromUnixMillis` and `fromUnixNanos` build sub-second
  instants, and `diff`, `add`, `sub` and comparisons are exact.
  `toUnixMillis()`/`toUnixNanos()` include the fraction, and `toString()`
  shows it when present. Whole-second values behave and print as before.
- A process that cannot be started (missing executable, missing working
  directory) raises `IOError` from `sys.run`, `sys.start`, `process.run`,
  `proc.spawn` and `ext.load`; it raised `RuntimeError`.
- A task cancelled while waiting in `Semaphore.acquire()` stops with
  `CancelledError`; it kept waiting and later took the permit, so the
  permit leaked. `async.tasks.map` with a `concurrency` cap no longer starts
  queued items after one has failed.
- `json.stringify`, `yaml.stringify` and `toml.stringify` write dict keys in
  insertion order, nested dicts included; they sorted them alphabetically.
  Pass `{"sortKeys": true}` for the previous sorted output. Every JSON
  producer follows the same order, including HTTP JSON responses and log
  fields.
- `json.stringify(value, {"indent": 2})` pretty-prints JSON (a space count
  from 0 to 16, or an indent string such as `"\t"`).
- `io.lock(handle, "shared")` works again: the optional lock mode
  (`"exclusive"` or `"shared"`), and the optional headers argument of
  `http.get`, `http.post` and `http.postJson`, were rejected by built-in
  argument checking. `file.File.lock` and `tryLock` now take the mode too.
- `reflect.parameters`, `reflect.returnClass` and `reflect.fields` resolve a
  class from a built-in module, such as `http.Request`, in their `class` and
  `elementClass` entries; they reported `null`. Code that treats every
  non-null `class` as a user-declared class should check the new
  `reflect.isBuiltin(cls)`, which is `true` for runtime-provided classes.
- On the VM, `reflect.fields` reports `hasDefault: true` for a field with an
  initial value (it always reported `false`), and a built-in class's field
  entries carry `doc` and `decorators` like every other class.
- On the VM, `reflect.parentClass` returns a parent exported by a built-in
  module, such as `test.Test`; it returned `null` there while the evaluator
  returned the class.
- `geblang test` runs every test class in a file that descends from
  `test.Test`, including subclasses of another test class in the same file
  or in an imported module. It previously ran only classes written
  `extends test.Test` and silently skipped the rest.
- `@test` methods run in declaration order (own methods, then inherited
  ones); the order was previously unspecified and could vary between runs.
- On the VM, `test.run` accepts a test class imported from another module
  (it raised `class index out of range`) and runs the tests a class inherits
  from a parent in another module.
- `crypt.passwordHash` defaults to argon2id; pass `{"algorithm": "bcrypt"}`
  for bcrypt. `passwordVerify` still accepts both, so stored bcrypt hashes
  keep working. bcrypt (`passwordHash` and `bcryptHash`) raises `ValueError`
  for a password over 72 bytes instead of failing with an untyped error.
- Archive entries from `archive.zipRead`, `tarRead`, `tarGzRead` and the
  streaming `ArchiveEntry` carry `safeName`, `false` for a name that
  `archive.extract` would reject (traversal, absolute, drive-letter or
  backslash paths).
- SMTP refuses to send over an unencrypted connection by default: if the
  server offers no STARTTLS (or TLS is turned off), `smtp.send` raises an
  error before authenticating or sending. Loopback hosts are exempt; set
  `requireTLS: false` or `transport.withRequireTLS(false)` to opt out.
- `markdown.renderHtml` is safe for untrusted input by default: raw HTML is
  escaped and `javascript:`, `vbscript:`, `file:` and non-image `data:` URLs
  are dropped. Pass `{"unsafe": true}` for the previous behaviour, which
  rendered raw HTML and every URL as written.
- Loggers have a minimum level: `{"level": "info"}` as the last argument of
  `log.stdout`, `log.stderr`, `log.file`, `log.toStream` and `log.custom`
  (and a `level` option for `log.syslog`), plus `logger.setLevel(name)` and
  `logger.level()`. The default stays `debug`. `GEBLANG_LOG_LEVEL` filters
  the logger-less `log.info(...)` shorthand.
- `pathlib.Path` converts to its path text in interpolation and
  `as string`; it previously rendered as `<Path>`.
- A built-in method named without a call is a value bound to its receiver:
  `let find = xs.indexOf;` then `find(2)`, for strings, numbers, lists,
  dicts, sets and bytes, with named arguments and the receiver's later
  changes visible. It was previously an error, worded differently on each
  runtime.
- Built-in object kinds can be named as types: `io.IOStream`,
  `io.IOBuffer`, `io.IOCapture`, `json.JsonReader`, `yaml.YamlReader`,
  `xml.XmlReader`, `csv.CsvReader` and `log.Logger` work in annotations,
  parameters, fields, `instanceof` and casts. They previously could only be
  held as `any`.
- Web routing picks the most specific matching route instead of the first
  one registered: a fixed segment beats a `:parameter` at the first segment
  where routes differ, so `/users/me` is no longer shadowed by an earlier
  `/users/:id`. A path served only for other methods answers `405` with an
  `Allow` header instead of `404`.
- Each `@test` method runs on a new instance of its class, so state set by
  one test no longer carries into the next. `setupClass` and
  `teardownClass` run on their own instance; share state they prepare
  through `static` fields.
- `dotenv.apply` and `dotenv.loadAndApply` no longer overwrite environment
  variables that are already set, so real environment variables win over a
  `.env` file. To layer files, load the most specific one first.
- `crypt.jwtVerifyDetailed(token, key, opts)` runs the same checks and
  returns `{valid, payload, reason}`, with a reason code such as `expired`,
  `bad_signature` or `algorithm_not_allowed`, so an application can tell
  why a token was rejected.
- `log.stdout()`, `log.stderr()`, `log.file()`, `log.toStream()`,
  `log.custom()` and `log.syslog()` return a `Logger` object with
  `info`/`warn`/`error`/`debug`/`close` methods; editor completion already
  offered them, but they returned an `int` handle and the calls failed. The
  `log.info(logger, ...)` functions accept the object. Code that declared a
  logger as `int` should declare it as `any`.
- Editor completion no longer offers `Store` methods on `store.new()` or
  `StringBuilder` methods on `strbuilder.new()`, the low-level handles behind
  `store.Store` and `strings.StringBuilder`.
- With PostgreSQL, a list query parameter binds as an array
  (`where id = any(:ids)`, `tags ??| :keys`); elements must all be ints,
  strings, floats, decimals or bools. MySQL and SQLite reject list
  parameters with an error that suggests one placeholder per element.
- `??` in a database query sends a literal `?`, so PostgreSQL's JSONB
  operators can be written as `??`, `??|` and `??&` alongside placeholders.
- A `decimal` in template data reaches the template as its printed text. It
  previously arrived as a JSON number type, which printed the same but made
  `printf` produce `%!f(json.Number=...)` and numeric comparisons fail with a
  type error; format or compare decimals in Geblang before rendering.
- `list.lastIndexOf(value)` returns the last index of `value`, or `-1`. Editor
  completion offered it before it existed.
- Editor completion offers `string.codePointAt` under its real name; it
  offered a misspelled `codepointAt`.
- A cancelled task stops at its next `await`, which raises the new
  `CancelledError` (a `RuntimeError` subclass) inside it so its `catch`,
  `finally` and `defer` blocks run. Awaiting a cancelled task raises
  `CancelledError` too, where it previously raised a plain `RuntimeError`.
  Previously cancellation only marked the task finished and its body ran on.
- `async.all` fails as soon as any task fails and cancels the others; it
  previously waited for the tasks in list order, so a slow task before the
  failing one ran to completion. A scope now does the same, and also
  catches errors that are not `RuntimeError`s (such as `ValueError`) from its
  body and tasks, which previously escaped without cancelling or awaiting
  the other tasks.
- `geblang check`, `run`, `test` and `build` reject a call to a built-in
  module function whose argument type cannot match the parameter, such as
  `io.readText(5)` or `math.sqrt("x")`, on both runtimes. Arguments typed
  `any` are still checked when the program runs.
- `async.net.writeTo(conn, data, address)` sends the datagram. It previously
  passed the data as the address, so every call failed.
- `math.sum`, `math.mean` and `stats.range` document that they accept sets,
  `collections.reverse` strings, `net.joinHostPort` a string port, and
  `net.write` and `net.writeTo` string data, as they always did; editor
  signatures show these types.
- `io.stdoutWrite` requires a string on the VM, as on the evaluator and as
  `io.stderrWrite` already did; the VM previously wrote the value's text form.
- `assertThrows` and `assertThrowsOf` match their substring against the
  thrown error's `Class: message` text on the VM, as on the evaluator; the VM
  also matched stack frame names, so `assertThrows(f, "closure")` could pass.
  A failed assertion reports that text without a stack trace on both
  backends.
- `geblang check` checks the expressions inside an assignment target, so
  `Point(1).x = 2` reports the constructor-arity error instead of failing only
  at run time.
- A subclass of an `@immutable` class is now frozen too, once its own
  constructor returns, including when the parent is declared in another
  module. Previously only instances of the decorated class itself were frozen.
- Every built-in module function can be used as a value, not only pure ones:
  `let open = db.open;`, `sys.onSignal`, `io.println`, `collections.groupBy`.
  Built-in class exports are values on the VM too (`http.Response`), and
  `from http import Request` imports the class rather than a function on the
  VM. Calling a built-in function value accepts named arguments and runs a
  callback on the calling runtime, exactly like a direct call.
  `reflect.function("db.open")` and the like resolve every built-in function,
  not only pure ones.
- Editor completion after `module.` offers a project module's exported
  members, including exported names that start with `_`. It previously
  offered private functions and constants that `geblang check` rejects and
  hid exported names starting with `_`.
- `datetime.sleep(ms)` runs on the VM. A program calling it previously fell
  back to the evaluator, and `geblang test` reported a VM gap.
- `instanceof` understands the `T[]` list syntax. `[1] instanceof int[]` was
  always false, including for variables declared `int[]`, and
  `x instanceof SomeClass[]` tested the list as a single `SomeClass`.
- A type parameter bound to `T[]` matches lists on both backends:
  `isType<int[]>([1, 2])` is true. The evaluator previously returned false
  where the VM returned true.
- Type parameters inside a composite `instanceof` target are substituted on
  the VM, so `value instanceof list<T>`, `T[]`, `T | string` and
  `dict<string, T>` match the bound type. They previously never matched.
- A `[]` suffix keeps its element's type arguments: `Box<int>[]` and
  `list<int>[]` mean `list<Box<int>>` and `list<list<int>>` in parameters,
  returns, fields, locals, casts and `instanceof`. They were previously read
  as `list<int>`, and `geblang check` rejected valid `Box<int>[]` values.
- A `[]` suffix on an alias or type parameter whose target is a list,
  nullable or union type wraps that type instead of merging into it.
  With `type Ints = int[];`, `Ints[]` now means `list<int[]>` rather than
  `int[]`, and `MaybeInt[]` for `type MaybeInt = ?int;` accepts null
  elements. This applies to every place a type is written, including aliases
  imported from another module.
- On the VM, `instanceof` with a module-qualified or generic class as a
  collection element, such as `list<shapes.Circle>` or
  `dict<string, Box<int>>`, matches the elements as the evaluator does. It
  was previously always false.
- A failed cast to `T[]` reports the target as `list<T>` on both backends.
- Older bytecode caches are rebuilt.

## 1.47.0

### Added

- `geblang check` honours an `@allowUnusedImports` tag in a file's leading doc
  block: unused-import warnings are not reported for that file, for imports
  needed only to load a module. Other checks still run, and editors show the
  same result.
- An exported type alias whose target is a class, interface or enum can be
  used as that type: `facade.Widget(...)` constructs the aliased class, static
  methods and enum variants are reached through it, and `from facade import
  Widget` binds the type. Aliases of other types stay type-only.

### Changed

- Typed lists, sets and dicts retain their concrete backing types across
  covariant references and `any` aliases. Writes must satisfy that backing
  type, including nested collection writes. Compatible concrete typed
  boundaries reuse validated metadata instead of rescanning all elements;
  explicitly dynamic `any` collections remain mixed-type and still scan at
  dynamic-to-specific boundaries. A rejected call does not leave earlier
  arguments newly constrained. Older bytecode caches are rebuilt.

- Parameters, typed declarations and writes into typed lists, sets and dicts
  now check a class, interface or enum by the module that declares it, as
  `instanceof` and casts already did. A same-named type from another module
  is rejected, so a `list<b.Named>` no longer accepts an object implementing
  `a.Named`. A facade that re-exports a class as an empty subclass
  (`export class Client extends inner.Client {}`) defines a separate type, and
  objects created as `inner.Client` no longer pass where `Client` is declared;
  re-export it with `export type Client = inner.Client;` instead.
- When a value is rejected because its type only shares a name with the
  expected one, the `TypeError` names both modules: `label expects
  shipping.Address for parameter 'to', got billing.Address`.

### Fixed

- Const lambda parameters on the VM use the same shallow-copy/freeze rules as
  named functions. Mutating such a parameter previously succeeded on the VM
  while the evaluator rejected it.

- Generic argument errors name the bound expected type, such as `int` or
  `list<int>`, on both runtimes. Nested collection details identify the actual
  offending element. A single generic-method mismatch reports `TypeError`
  consistently instead of a VM-only overload error.

- `==`, `!=`, `assertEquals`, `contains` and `indexOf` no longer crash the
  process on values that contain themselves, such as an object whose field
  points back to it or a list that holds itself. The same object is equal to
  itself, cyclic values with the same shape are equal, and a class's own
  `__eq` is still called.
- A subclass of a class imported from another module is accepted where its
  parent type is expected: by a parameter typed with the qualified parent
  name (`func take(shapes.Node n)`) and by a field the parent class declares.
  Both were rejected as type errors before the program ran.
- `web.http.Request.form()` and `formValue()` now return the text fields of
  a `multipart/form-data` body. They returned nothing, so `verifyCsrf`
  rejected every upload form that sent its token as a `_csrf` field.
- Certificates from `crypt.generateSelfSignedCert` and
  `crypt.signCertificate` are valid from five minutes before issuance. They
  started at the instant of issue, so a verifier with a slightly slower clock
  rejected them as expired. A new `notBefore` option sets the start time.
- An enum implementing an interface imported from another module now matches
  that interface in parameters, typed collections and `instanceof`; it was
  rejected on the default runtime and, under `--disable-vm`, matched any
  same-named interface.
- An enum is accepted where a parent of an interface it implements is
  expected.
- `geblang check` types `Color.Red` as `Color`, so assigning or passing an
  enum variant where another type is expected is reported before the program
  runs.

## 1.46.0

### Added

- Inside generic code a type parameter can be used anywhere a class reference
  is accepted: `json.parseAs(body, T)` (and the yaml, toml and xml forms),
  `T(...)`, `reflect` functions, equality and dict keys. A binding to a generic
  class keeps its type arguments, so `T` bound to `Box<int>` builds and checks a
  `Box<int>`. A collection, union, nullable or missing binding raises a
  `TypeError` naming `T`.
- `geblang check` reports a call that can never bind a type parameter the
  function uses as a value, such as `make()` for `func make<T>(): T { return T(); }`.
- `sys.appInfo()` returns the application's `name` and `version`, the Geblang
  `runtime` version, and the bundled dependency `packages`. A built binary
  reports its own manifest; otherwise name and version come from the nearest
  `geblang.yaml`.
- The `web.session` stores take an optional `cookieName` (default `geb_sid`)
  for the session-id cookie, on both the factory functions and the store
  classes, and expose it as `store.cookieName`.

### Changed

- A built binary whose `main` takes arguments passes every argument to the
  application, including `--help`, `--version` and `--`, so an application's
  own options no longer need `-- --help`. The runtime's flags are
  `--geblang-help`, `--geblang-version` and `--geblang-notices`, recognised as
  the first argument. A binary whose `main` takes no arguments still answers
  `--help`, `-h`, `--version` and `--notices`.

### Fixed

- `reflect.className` returns an interface's declared name (it returned
  `"interface"`), and `reflect.location` returns an interface's
  `{module, line, column}` (it returned `null`), for local and imported
  interfaces on both runtimes. Older bytecode caches are rebuilt.
- Errors escaping a catch body on the VM run its finally block, including
  rethrows and failures from called code. Older bytecode caches are rebuilt.

- On the bytecode VM, explicit type arguments on a generic function with no
  parameters (`make<User>()`) are now bound inside the function; before, `T`
  was left unbound there and the arguments carried over into the next call,
  where they could bind the wrong type.
- A call with explicit type arguments is a complete operand for prefix
  operators, `await`, and arithmetic, shift and comparison operators:
  `await load<User>()`, `-f<int>(x)` and `1 + f<int>(x)` parse as calls. Before,
  `await` rejected them and the other operators read the `<` as a comparison.
- Calling a value that is not callable raises `x is not callable`, naming the
  callee, on both backends and for deferred calls too. The bytecode VM used to
  report `unknown method int.__invoke`, and a deferred call on the evaluator
  named the callee `<precomputed>`.
- When an exported `main` raises an uncaught error, the trace's `<top level>`
  frame shows the line `main` is declared on, under `geblang run` and in built
  binaries alike. Before, it showed a line from runtime-generated code that
  differed between the two.

### Documentation

- Reference signatures with optional arguments are listed as separate typed
  forms, such as `trim()` and `trim(string chars)`, instead of the `[chars]`
  bracket notation, which read like a list argument.

## 1.45.0

### Added

- `test.patch(classOrObject, methodName, replacement)` replaces an instance
  method for the current `@test` method. Patching a class covers every instance
  and inheriting subclass; patching one object covers only that object. The
  replacement receives the receiver followed by the call's arguments and runs
  for every call form, across modules, in place of the whole method including
  its decorators. Patches roll back after each test method;
  `test.restore(classOrObject, methodName)` removes one early and
  `test.restoreAll()` clears them with the mocks.

### Changed

- Faster starts with a warm bytecode cache. A cached imported module now
  loads without its source being parsed: the cache entry stores its resolved
  type signatures, its exported type aliases and fingerprints of the modules it
  read aliases from, and editing any of those files still invalidates it. Type
  aliases are read once per process rather than once per importing module, and
  stdlib directory listings are reused. A program that loads a 79-module web
  framework starts in about 0.07s instead of 0.17s. Binaries built with
  `geblang build` get the same parse-free loading from their bundled bytecode,
  and start about twice as fast. Existing cache entries are rebuilt on the
  first run after upgrading.

### Fixed

- On the bytecode VM, assigning to a field the class does not declare, or to a
  method, was silently accepted: an undeclared name became an ad-hoc field and
  a method kept its original body. It now throws `RuntimeError`
  (`unknown field Class.name`) as the evaluator always has. Classes with
  `__set` still receive undeclared writes.
- `geblang check` reports assignments to undeclared fields and to methods when
  the receiver's class is known (`Svc has no field nope`,
  `Svc.greet is a method and cannot be assigned`), including members inherited
  from a parent class in another module.

### Documentation

- The classes chapter explains that instances only have declared fields, how
  to design classes so behaviour can be swapped (interfaces, subclasses,
  `callable` fields), and when tests should use `test.patch` instead.

## 1.44.0

### Added

- Decorator arguments can name a class, interface or enum (bare, qualified or
  from-imported) or be a function literal or arrow function:
  `@Route(schema: User, retry: (int n) => n * 1000)`. Reflection returns the
  type value or callable, and behavioural decorators receive it as an argument.
  They resolve in the declaring module and are allowed on module-level
  declarations and their members.
- `Connection.queryOne(sql, args...)` runs a query and returns its first row, or
  `null`, closing the cursor before it returns.
- String validation predicates: `isDigits()`, `isAlpha()`, `isAlphanumeric()`,
  `isLower()`, `isUpper()`, `isAscii()` (ASCII-only character classes),
  `isHex()`, `isUuid()`, `isEmail()`, `isUrl()` (absolute, with scheme and
  host) and `isUtf8()`. All but `isUtf8()` are `false` for the empty string.
- `b.isUtf8()` on `bytes` reports whether `toString()` would succeed.
- String layout helpers: `words()`, `snakeCase()`, `camelCase()`, `kebabCase()`,
  `slugify()`, `center(width[, pad])` and `wrap(width)`.
- `isBetween(lo, hi)` on `int`, `float` and `decimal`; `gcd`, `lcm`, `digits`,
  `isPowerOfTwo` and `bitCount` on `int`; `isCloseTo(other, relTol, absTol)` on
  `float`.
- `b.startsWith`, `b.endsWith` and `b.indexOf` on `bytes`, taking bytes or one
  byte value like `b.contains`.
- Set comparisons `isSubsetOf`, `isSupersetOf`, `isDisjointFrom` and
  `symmetricDifference`, and set `filter`, `map`, `any` and `all`.
- Dict `filter`, `any` and `all` (callbacks take key and value), `mapValues`,
  `pick`, `omit` and `invert`.
- Named arguments on methods of strings, numbers, lists, dicts, sets, bytes and
  ranges, and on methods of native classes such as `db.Connection`, bound by the
  documented parameter names: `s.padStart(width: 5, pad: "0")`. On a receiver
  whose type is known at compile time the call compiles to a plain positional
  call. Several built-in method parameters were renamed for consistency before
  becoming nameable: `pad`, `needle`, `count`, `key`, `target`, `transform` and
  `combine`.
- A named argument that skips an optional parameter of a native function or
  built-in method fills it with its documented default
  (`datetime.make(2024, 1, 2, second: 5)`); this was a "missing argument" error.
- `process.run(cmd, args, opts)` accepts the documented options dict with `cwd`,
  `env` and `timeoutMs`.

### Fixed

- `list.sort(null)`, `list.sorted(null)` and `collections.sorted(xs, null)` sort
  in natural order; a `null` comparator threw "value is not callable".
- `db.begin(conn, null)` and `Connection.begin(null)` start a transaction without
  a deadline; a `null` timeout was rejected.
- `stats.chiSquareTest(observed, [])` treats an empty expected list as uniform,
  the same as leaving it out.
- On the VM, a deferred method call on a list, string or other built-in value
  ignored argument names and passed the values in source order.
- Editor hover no longer shows `toDecimal(places = 0)`; leaving `places` out keeps
  full precision, while `0` rounds to a whole number.

- `s.padStart(n)` and `s.padEnd(n)` return a string longer than `n` unchanged;
  they had cut it to `n` characters. A multi-character pad now repeats from its
  first character (`"x".padStart(4, "ab")` is `"abax"`), and a pad containing
  non-ASCII characters no longer produces invalid text on the VM or a
  different result on the evaluator.
- Reflection from imported code resolves entry-script decorator arguments and
  interface metadata in the entry script, including inherited methods.
- `Rows.first()`, `get(i)` and `isEmpty()` on a cursor that has not been stepped
  now read the whole result and close the cursor, returning the connection to
  the pool. Before, the cursor stayed open, so a later statement on an in-memory
  SQLite database (one connection) waited forever.
- The editor catalog types `sys.getenv` as `?string`; it returns `null` for an
  unset variable.
- The editor catalog types `db.migrate` and `Connection.migrate` as taking a
  list of `{id, sql}` dicts and returning the applied and skipped ids; it listed
  a `list<string>` argument and a `void` result. The database reference now
  documents migrations.
- `geblang fmt` keeps a dict, list or argument list broken across lines when one
  of its entries is a closure with a multi-line body; it had pulled the entries
  up onto the opening line. Closure bodies and broken arguments inside a broken
  method chain segment are now indented one level past the segment.
- `geblang fmt` keeps a collection that was broken across lines in an
  assignment statement (`x = {...}`, `out["k"] = [...]`, `y += [...]`) broken,
  and breaks an over-wide assigned call or collection, as it already did for
  `let` and `return`; it had joined them onto one line. An over-wide call with
  no arguments is no longer split as `trim(` and `)` on separate lines.
- `geblang fmt` keeps a list, dict or set broken across lines when it sits
  inside a cast (`{...} as dict<string, any>`), an operator such as `??` or
  `&&`, a ternary branch, or before a method call (`[...].length()`); it had
  joined them onto one line.
- `geblang install <url>` adds or replaces only that dependency in
  `geblang.yaml`. It had rewritten the whole file, dropping comments and keys it
  did not recognise and adding empty `workspace`, `package` and `permissions`
  blocks.
- An enum used as a value now equals itself under `==`, `is` and
  `assertEquals`, and equals the `typeof` of its variants. It compared unequal
  to itself on both runtimes.
- On the VM, `reflect.method(SomeClass, name)` finds a method inherited from a
  parent class in another module; it returned `null`. On the evaluator,
  `reflect.staticMethod` finds an inherited static method; it returned `null`.
- Field, parameter, constructor and interface reflection report invalid
  decorator arguments instead of silently omitting them. Interface parameter
  decorator references resolve in their declaring module.

### Documentation

- The database reference has a pool sizing and concurrency guide: what holds a
  connection, pool defaults, sizing `maxOpenConns` from the database's limits,
  deadlines that include the pool wait, reading `stats()` and SQLite limits.
  The HTTP reference explains how server concurrency limits and queues relate
  to database pools.
