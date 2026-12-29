# Requests and shared state

<!-- docsite:split-from 11-web-development.md -->

A web server handles many requests at once in one program. This chapter explains
what each request gets for itself, what all requests share, and how to share things
safely. It applies to every kind of Geblang server.

| You want to | See |
|---|---|
| Know what runs once and what runs per request | [Once, per request, and shared](#once-per-process-per-request-and-shared) |
| Choose whether requests see each other's changes | [Isolated and shared handlers](#isolated-and-shared-handlers) |
| Count or cache something across requests | [Concurrency and shared state](#concurrency-and-shared-state) |
| Know what is left after a request | [What persists](#what-persists-between-requests), [What does not](#what-does-not-persist-between-requests) |
| Update a running server | [Restarting](#restarting) |
| Compare with PHP | [Request isolation, compared with PHP](#request-isolation-compared-with-php) |

## Requests and state

A Geblang server is always one long-running process, however it is started.
Requests run concurrently inside it, each in its own task (see
[Tasks and async](09-async-generators.md)). This keeps a server
responsive under load, but it means you have to be deliberate about state
that more than one request can touch.

### Once per process, per request, and shared

- **Once per process.** Top-level code runs once, at startup, before the
  server takes requests: read configuration and open a database pool there.
  With a [folder of pages](11b-serve-mode.md#serving-a-folder), every page and every module the
  pages import is loaded at startup, and a module imported by several pages is
  loaded once.
- **Per request.** The request object, the handler's local variables, the
  handles the request opens, and, under an isolated handler (the default),
  the request's own copies of the program's state: module variables (including
  those of imported modules), class statics, variables the handler captured and
  the fields of objects it reaches. All of these end with the request.
- **Shared by every request.** Handles created at startup, such as a
  database pool, cache backend or logger; a `store.Store`; a database; and,
  under a shared handler, all of the program state listed above.

### Isolated and shared handlers

Every server handler, whether passed straight to `http.serve` /
`http.listen` / `net.serve` or dispatching through `web.handle` and the
source `web.router`, runs **isolated per request** by default:

- **Isolated (the default).** Each request works on its own copy of the
  module variables and captured state it uses, taken from the program's
  values the first time it reads or writes them. Its changes are discarded
  when it ends, so no request sees another's changes, and concurrent requests
  cannot interfere. A counter kept in a module variable therefore starts again
  for every request. Simple scripts are safe by default; the trade-off is that
  such state does not persist from one request to the next. A task that a
  request starts shares that request's copies.
  A `const` list, dict, set or object stays frozen in that copy.
- **Shared (`shareHandler: true`).** The handler and its state are shared by
  every request instead of copied per request. A value one request assigns to
  a module variable is seen at once by every other request, also by those
  running at the same moment, and by the program. Sharing
  is the service model a framework wants: one set of controllers, one database
  pool, one configuration, reused by every request, and frameworks start their
  server this way. Shared data then needs the rules in
  [Concurrency and shared state](#concurrency-and-shared-state).

The route handlers and the `before` / `after` callbacks that `web.handle`
runs belong to the request that calls `web.handle`: inside an isolated
request they see that request's copies, and from a shared handler they use
the program's variables. The callback of an `http.stream` response or a
WebSocket upgrade follows its handler in the same way.

Each way of running a server takes the same `shareHandler` option:
`http.serve(addr, handler, {"shareHandler": true})`, `http.listen` and
`net.serve(host, port, handler, {"shareHandler": true})` in their options
dict, a serve-mode entry file in its `serverOptions()`, and a folder of pages
in `_serve.gb`'s `serverOptions()`. A built binary behaves as the source it
was built from. The table in
[Request isolation, compared with PHP](#request-isolation-compared-with-php)
lists every way. [Handler isolation](stdlib/14c-http-server.md#handler-isolation-sharehandler)
gives the exact copying rules, including imported modules, closures and
bound methods.

This program serves the same handler both ways. The module variable starts
again for each isolated request and carries over for shared ones; the
`store.Store` is shared in both:

<!-- doctest:run -->
```gb
import http;
import io;
import store;

int moduleHits = 0;
let storeHits = store.Store();

func handle(http.Request req): http.Response {
    moduleHits = moduleHits + 1;
    int stored = storeHits.incr("hits");
    return http.response("module ${moduleHits}, store ${stored}");
}

for (share in [false, true]) {
    let server = http.listen("127.0.0.1:0", handle, {"shareHandler": share});
    let base = "http://" + http.serverAddr(server);
    io.println("shareHandler ${share}:");
    for (i in 0..<2) {
        io.println("  " + http.get(base + "/").text());
    }
    http.close(server);
}
io.println("program sees module ${moduleHits}");
```

Output:

```text
shareHandler false:
  module 1, store 1
  module 1, store 2
shareHandler true:
  module 1, store 3
  module 2, store 4
program sees module 2
```

### Concurrency and shared state

Requests run at the same time, so state that several requests can change
needs care, whichever isolation the handler uses.

Do not keep shared mutable state in a plain `dict`, `list`, `set`, or object.
Each single operation on a shared list, dict or set, and each field read or
write, is safe while requests run, but a sequence of them is not:
`hits[k] = (hits.get(k) ?? 0) + 1` from two requests at once can lose an
update, and reading a whole object (for example with `json.stringify`) while
another request changes it is a race. Isolated requests share such a value when
it reaches them without being copied: through a channel, as the result of a
task, from a generator, or inside a `log.custom` handler. See
[Sharing mutable state safely](09a-channels-shared-state.md#sharing-mutable-state-safely).

What to do instead:

- Share read-only state freely. Configuration, compiled templates, and services
  that only read are safe to share as-is.
- Share infrastructure through its handle. A database pool, cache backend, or
  logger is a thread-safe handle; create it once at startup and every request
  can use it.
- Share **mutable** state through a `store.Store` (see the async chapter). It is
  a thread-safe key-value store with atomic operations, built for exactly this.
  For a shared list or object, guard it with a lock from `async.sync`, as in
  [Handler isolation](stdlib/14c-http-server.md#handler-isolation-sharehandler).

```gb
import http;
import web;
import store;

let app = web.new();

/* Shared across all requests: use a Store, not a plain dict. */
let hits = store.Store();

web.get(app, "/", func(http.Request req): http.Response {
    int n = hits.incr("home");          /* atomic; no lost updates */
    return http.jsonResponse({"visits": n});
});

http.serve(
    "127.0.0.1:8080",
    func(http.Request request): http.Response { return web.handle(app, request); }
);
```

Per-request state, by contrast, lives in the request object and in local
variables inside the handler. Those are never shared, so they need no
protection. Under a shared handler, never keep per-request state in a module
variable: another request running at the same moment can overwrite it.

### What persists between requests

- **Connections opened at startup.** A database pool, or another handle
  created in top-level code, is shared by every request in both modes;
  nothing reconnects per request.
- **Caches and counters in a `store.Store`.** Every request shares a Store in
  both modes, and its operations, such as `incr`, are atomic. A Store lives in
  the process's memory, so a restart empties it and each process has its own;
  use a database for data that must outlive the process or be seen by several
  of them.
- **Module variables, under a shared handler only.** A change one request
  makes is kept and seen by every later request.

### What does not persist between requests

- **Handles opened during a request.** Sockets, files, streams and other
  handles that a request opens are closed when it ends, in both modes, as PHP
  closes a request's resources. Open long-lived resources at startup instead.
  See [Request-scoped handles](stdlib/14c-http-server.md#request-scoped-handles).
- **Per-request state.** Local variables and the request object belong to one
  request in both modes.
- **Module variables, under an isolated handler.** A request's changes are
  discarded when it ends.

### Restarting

A Geblang process keeps running the code it started with.
`geblang serve --dev` reloads when a file changes: it stops the running
version, calling its `shutdown()`, and starts the new one, whose top-level
code runs again (see [Development mode](11b-serve-mode.md#development-mode)). In production,
restart the process: on SIGINT or SIGTERM, `geblang serve` and its built
binaries give running requests up to five seconds to finish, then call
`shutdown()` (see [Flags](11b-serve-mode.md#flags)). A program calling `http.listen` handles
the signals itself with `sys.onSignal` and `http.shutdown`, as in
[With and without serve mode](11b-serve-mode.md#with-and-without-serve-mode).

### Request isolation, compared with PHP

PHP runs a web app in one of two ways. Under PHP-FPM, each request runs the
script from the top in a fresh state and throws that state away at the end
("shared nothing"). In a worker mode, such as FrankenPHP's worker mode,
RoadRunner or Swoole, the app boots once in a long-running worker that then
serves many requests, so its globals and static properties carry over from
one request to the next.

A Geblang server boots once, as in a worker mode: a configuration file is
read and a database pool opened once. By default each request then starts
from its own copy of the module variables, much as a PHP-FPM request starts
fresh, but without running the startup code again. With a shared handler,
module variables carry over, as in a worker mode.

| | Startup code | Module variables changed by a request | Requests at once |
|---|---|---|---|
| PHP-FPM | Runs on every request | Gone when the request ends | One per worker process |
| PHP worker mode | Runs once per worker | Kept by that worker | One per worker in FrankenPHP and RoadRunner; Swoole coroutines can interleave in one worker |
| Geblang, isolated | Runs once per process | Gone when the request ends | Many, in one process |
| Geblang, shared | Runs once per process | Kept, and seen by every request | Many, in one process |

The rules are the same however the server is started:

| How it runs | Isolation |
|---|---|
| A program calling `http.listen` or `http.serve` (`geblang run app.gb`) | Isolated; `{"shareHandler": true}` in the options shares |
| `geblang serve app.gb` | Isolated; `"shareHandler": true` in `serverOptions()` shares |
| `geblang serve` with a folder of pages | Isolated; `"shareHandler": true` in `_serve.gb`'s `serverOptions()` shares. Every page, and every module the pages import, is loaded at startup, so a module imported by several pages is loaded once and its top-level code runs once |
| A binary from `geblang build` or `geblang build --serve` | The same as the source it was built from |

Unlike a PHP worker that handles one request at a time, a shared Geblang
handler serves requests at the same time, so shared data needs the rules in
[Concurrency and shared state](#concurrency-and-shared-state).

PHP-FPM usually picks up an edited file on a later request, and a worker mode
needs its workers restarted. A Geblang process needs a restart or `--dev`;
see [Restarting](#restarting).
