# HTTP server

<!-- docsite:split-from 14-http-net.md -->

An HTTP server in Geblang is a function that takes a request and returns a
response, handed to `http.serve` or `http.listen`. This page covers what the
function receives and may return, and how to run the server safely: files, HTTPS,
limits, timeouts and shutdown.

If you are building a web application, read [Web development](../11-web-development.md)
first. It covers the ways to run a server, and routing, forms and sessions.

| You want to | See |
|---|---|
| Start a server | [Your first server](#your-first-server) |
| Read a request and send a response | [Request and response objects](#server-request-and-response-objects) |
| Send or receive files | [Sending and serving files](#sending-and-serving-files) |
| Serve a folder | [Static file server](#static-file-server) |
| Send output bit by bit | [Streaming a response](#streaming-a-response) |
| Find out why a request gave a 500 | [Handler errors and debug mode](#handler-errors-and-debug-mode) |
| Share data between requests, or keep them apart | [Handler isolation](#handler-isolation-sharehandler) |
| Open a database or a file for a request | [Request-scoped handles](#request-scoped-handles) |
| Stop without dropping requests | [Graceful shutdown](#graceful-shutdown) |
| Survive heavy load | [Concurrency limits](#concurrency-limits) |
| Protect against large, slow or unwanted clients | [Body limits](#request-body-limits), [timeouts](#read-and-write-timeouts) and the [blocklist](#connection-blocklist-1422) |
| Run behind a load balancer | [Trusted proxies](#trusted-proxies) |
| Use HTTPS | [TLS](#tls-https) |
| Look up an option | [Server options](#server-options) |

## Your first server

`http.listen` starts a server and returns at once. Port `0` picks a free port, and
`http.serverAddr` tells you which:

<!-- doctest:run -->
```gb
import http;
import io;

let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    return http.response("hello " + (req.query("name") ?? "stranger"));
});

let reply = http.get("http://" + http.serverAddr(server) + "/?name=Ada");
io.println(reply.text());
http.close(server);
```

```text
hello Ada
```

`http.serve` takes the same arguments but does not return while it serves, which
suits a program that is only a server. If the server cannot start, for example
because the port is taken, both raise an `IOError` that you can catch.

## Server request and response objects

Declare the handler's first parameter as `http.Request`, `?http.Request` or an
imported name for it, and the handler receives a `Request` object. With any other
type it receives a plain [dict](#the-request-as-a-dict).

```gb
let handler = func(http.Request req): http.Response {
    if (!req.isMethod("GET")) {
        return http.response("method not allowed", 405);
    }
    if (req.path == "/old") {
        return http.redirect("/new");          # 302 by default
    }
    return http.jsonResponse({
        "path": req.path,
        "page": req.queryInt("page"),          # ?int, null when absent
        "user": req.cookie("user"),            # ?string
        "secure": req.isSecure(),
    });
};
```

The handler can be a function, a closure, a static method or a bound method such
as `this.handle`, from this module or another.

### Reading a request

| Accessor | Result |
|----------|--------|
| `req.method` | field: "GET", "POST", ... |
| `req.path` | field: the URL path, [decoded and cleaned](#paths) |
| `req.rawPath` | field: the path exactly as the client sent it, still percent-encoded; null on a request built by hand without one (1.53.0) |
| `req.routePath` | field set by `web` routing: the path the router matched, without a trailing slash; under `geblang serve` with a folder, the page's own path; null otherwise |
| `req.pathInfo` | field set by `geblang serve` with a folder: the part of the path after the page (`/7` for `/blog/post/7` on `blog/post.gb`), empty on an exact match; null otherwise |
| `req.isMethod("POST")` | Whether the method is POST |
| `req.query("q")` | ?string (first value) |
| `req.queryInt("page")` | ?int |
| `req.queryBool("debug")` | ?bool |
| `req.queryAll("tag")` | list<string> (all values) |
| `req.routeParam("id")`, `req.routeParams()` | ?string: a path parameter from a "/users/:id" route; dict<string, string>: all of them |
| `req.header("Accept")` | ?string, the header value ([repeated headers](14-http-net.md#repeated-headers) joined) |
| `req.headerValues("Accept")` | list<string>: every value of the header, as received |
| `req.cookie("sid")` | ?string |
| `req.text()`, `req.bodyText()` | body as a string |
| `req.bodyBytes()` | body as raw bytes |
| `req.isJson()` | Content-Type is JSON |
| `req.json()` | body parsed as JSON |
| `req.scheme()` | "http" or "https" |
| `req.isSecure()` | scheme is https |
| `req.host()` | request host |
| `req.clientIp()` | client IP (no port) |
| `req.clientCert()` | ?dict: verified client cert ([mutual TLS](#mutual-tls-server-side-client-certificates)), or null |
| `req.toDict()` | a plain dict<string, any> snapshot |

### Paths

`req.path` is percent-decoded and cleaned: dot segments are resolved and repeated
slashes collapsed, so `/a/x/../b` arrives as `/a/b`. Every encoded character is
decoded once, including `%20`, UTF-8 sequences and `%25` (so `%252F` arrives as
the text `%2F`).

`req.rawPath` keeps what the client sent (`/a/x/../b`), for inspecting requests,
logging and verifying signatures computed over the URL as sent. Characters the
client did not encode stay as they are, so `/a|b` has `rawPath` `/a|b`.

**Decide with `path` or `routePath`.** Route, serve files and make access
decisions with those, never by decoding `rawPath` yourself: a second decode is how
encoded `..` and `/` slip past a check.

**Rejected paths.** The server answers `400` with the text body `invalid request
path`, before the handler runs, when the path contains an encoded slash or
backslash (`%2F`, `%5C`, in either case), a literal backslash (`\`), or a segment
that only becomes `.` or `..` once decoded (`%2E%2E`, `.%2e`, `%2e`). This stops a
path such as `/users/..%2Fadmin/delete` from reaching `/admin/delete`. A client
that needs a `/` or `\` inside one value, such as a file name, sends it in the
query string or the body:

```text
GET /users/a%2Fb/delete          400 invalid request path
GET /users/delete?name=a%2Fb     200, req.query("name") is "a/b"
```

### The request as a dict

The dict form has the keys `method`, `path`, `rawPath`, `query`, `headers`, `body`
and `remoteAddr`, plus `scheme`, `host` and `clientIp`, which honor
[`trustedProxies`](#trusted-proxies) just as the accessors do. A verified mTLS peer
certificate appears under `_clientCert`.

`request["query"]` is the raw query string as the client sent it, without the `?`
and still percent-encoded (`"q=a+b&tag=x"`), or `""` when there is none. Read
decoded values with `queryParam(name)` or `query()` on a
[`web.http`](15-web-router.md#routing-and-http-helpers) `Context` or `Request`.

Outside a handler, `http.Request(dict)` builds a `Request` from the same keys,
which lets you test a handler without a server, as in
`handler(http.Request({"method": "POST", "path": "/items", "headers": {"X-Id": "7"}}))`.

The other exported classes (`http.Response`, `re.Pattern`, `process.Result`, ...)
are called the same way: directly, through `from http import Request`, or as a
stored value.

### Sending a response

Return a `Response` from one of these, or a plain dict such as
`{"status": 200, "body": "ok"}`:

| Builder | Sends |
|---|---|
| `http.response(body, status = 200)` | Text, or bytes. A third argument is a dict of headers |
| `http.jsonResponse(payload, status = 200)` | The payload as JSON |
| `http.redirect(url, status = 302)` | A redirect |

These are the same `Response` objects a client receives, with `status()`, `ok()`
and [the other methods](14-http-net.md#the-response-object).

- **Body.** A string or bytes is sent as is; any other value, including an `int`,
  is sent as its text. A body is never read as a file: to send one, see
  [Sending and serving files](#sending-and-serving-files).
- **Content type.** Set `Content-Type` to send HTML or any other type. Without it,
  text (a string, a stream or any other value) is sent as `text/plain;
  charset=utf-8`, and bytes or a served file of unknown type as
  `application/octet-stream`. The type is never guessed from the body. Every
  response carries `X-Content-Type-Options: nosniff`, so browsers do not guess
  either.
- **JSON.** `http.jsonResponse` and `http.postJson` encode their payload exactly as
  `json.stringify` does (1.41.3), so a class instance (or a list or dict of them)
  sends its public fields, inherited ones included, or whatever its
  `__serialize()` returns.
- **Status.** A `status` outside 100-999 is answered with `500` and logged as a
  handler error, so a bad value never drops the connection.

### Response headers and cookies

`withHeader(name, value)` returns a copy of the response with that header set.
Cookies are added, so you can set several:

```gb
let r = http.response("<h1>Hello</h1>")
    .withHeader("Content-Type", "text/html; charset=utf-8")
    .withHeader("Set-Cookie", "sid=1; Path=/; HttpOnly")
    .withHeader("Set-Cookie", "theme=dark");
r.headerValues("Set-Cookie");   # ["sid=1; Path=/; HttpOnly", "theme=dark"]
```

- **Names ignore case.** A header is stored once, spelled the way it was most
  recently set: after `withHeader("X-Request-ID", id)`, a later
  `withHeader("x-request-id", id2)` replaces it and stores `"x-request-id"`, so
  `headers()` and `toDict()` carry a single entry. A header dict passed to
  `http.response` is collapsed the same way: when two keys differ only in case,
  the later one wins, with its spelling. `header(name)` finds a header by any
  casing, and `web.withHeader` on a dict response also replaces any
  differently-cased entry.
- **Canonical spelling.** The `http.Headers` object and headers received over the
  network use Go's canonical form (`"X-Request-Id"`).
- **Cookies.** `withHeader("Set-Cookie", value)` (and `web.withHeader`) adds the
  cookie to those already set, dropping only an earlier cookie with the same name.
  Each is sent as its own `Set-Cookie` line. Once there are several, `headers()`
  holds them as a `list<string>`.
- **Other repeated headers.** A header dict passed to `http.response` may give any
  header a `list<string>` to send it more than once. `headerValues(name)` returns
  every value.
- **Line breaks** in a header value are sent as spaces, so a value cannot start a
  header of its own.

## Sending and serving files

File contents travel as a stream, never as a number. `io.open` returns an opaque
`io.FileHandle`, which a request body accepts; an `int` is never read as a file:

| Direction | Use | Notes |
|-----------|-----|-------|
| Request body | `.withBodyFile(path)` on the request builder | Opened at `send()`, sets `Content-Length`, never loaded into memory |
| Request body | `"body": io.open(path, "r")`, `streams.open(path)` or `file.open(path)` | Works with every call that [takes a body](14-http-net.md#request-bodies); close the handle or stream afterwards |
| Response body | `web.http.serveFile(path, opts?)` | Streams from disk with `Content-Length`, `HEAD`, `Range`, `ETag` and `304` handling; see [Serving files](15-web-router.md#serving-files) |
| Response body | `"body": io.readBytes(path)` | Loads the whole file into memory; fine for small files |
| Response body | `http.stream(handler)` / `web.sse.streaming` | For [content you generate](#streaming-a-response) bit by bit, not for files on disk |

`serveFile` works from a plain `http.listen` handler as well as from the web
router. **It does not resolve `..`**, so validate any path built from request data
before serving it.

A resource handle is never a response body: a handler that returns an
`io.FileHandle` (or any other handle), directly or as `body`, gets a `500` and the
reason on stderr.

<!-- doctest:run -->
```gb
import io;
import http;
import streams;
import web.http as wh;

string path = io.tempFile("report");
io.writeText(path, "quarterly figures");

let server = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
    if (req["method"] == "GET") {
        return wh.serveFile(path, {"contentType": "text/plain"});
    }
    return {"status": 200, "body": "received " + (req["body"] as string)};
});
string url = "http://" + http.serverAddr(server);

let sent = http.request(url).withMethod("PUT").withBodyFile(path).send();
io.println(sent.text());

let upload = streams.open(path);
let streamed = http.requestWithOptions({"url": url, "method": "POST", "body": upload});
upload.close();
io.println(streamed.text());

io.println(http.get(url).text());
http.close(server);
```

```text
received quarterly figures
received quarterly figures
quarterly figures
```

## Static file server

To look at a folder of files in a browser while you work, run the `http.server`
module:

```sh
geblang -m http.server 8080
```

It serves the current directory. The optional port defaults to `8000`. The server
binds to `127.0.0.1`, serves `index.html` for directories when present, and
otherwise renders a simple directory listing, with file names HTML-escaped.

To serve another directory from your own program, pass
`http.server.handler(root)` to `http.serve` or `http.listen`. `root` must exist;
`handler` resolves it once, when called:

```gb
import http;
import http.server as staticserver;

http.serve("127.0.0.1:8000", staticserver.handler("public"));
```

The request path is cleaned before the handler sees it, so `..` segments cannot
leave the served directory: such a request, and a symbolic link or Windows
junction that resolves outside the directory, gets `404`. A percent-encoded `..`
or slash gets `400` from the server first (see [Paths](#paths)). A request dict
passed to the handler directly whose path still contains a `..` segment also gets
`404`.

## Streaming a response

Return `http.stream(handler)` to send output while you are still producing it. The
handler takes one `http.StreamHandle` argument; `http.streamWrite` adds a chunk,
`http.streamFlush` sends what is waiting, and `http.streamClose` ends the response.

For server-sent events, `web.sse.streaming(handler)` wraps this and gives the
handler an `sse.EventStream` that can write and flush while the request stays
open:

```gb
func events(dict<string, any> request): dict<string, any> {
    return sse.streaming(func(sse.EventStream stream): void {
        for (n in 1..3) {
            stream.write(sse.event("tick", "count " + (n as string), {}));
            stream.flush();
            sys.sleep(1000);
        }
        stream.close();
    });
}
```

- **Errors.** The status and headers are sent before the handler runs, so an error
  cannot change the status. It ends the response and is logged to stderr as
  `http.serve: stream handler error: <Class>: <message>`.
- **Stalled clients.** The server's `writeTimeoutMs` (default 60000) applies to each
  write and flush. A `streamWrite` or `streamFlush` that makes no progress for that
  long, because the client has stopped reading, raises `TimeoutError` and the
  connection is closed, so a stalled client cannot pin the handler. Time between
  writes is not limited, so a quiet event stream stays open. `0` disables the
  deadline.

## Handler errors and debug mode

When a handler throws and nothing catches it, the client receives a generic `500
Internal Server Error` body and the server logs one line to stderr (`http.serve:
handler error: ValueError: ...`). The client never sees the error text (1.19.0;
earlier releases returned the raw error text in the 500 body).

While developing, set the `debug` option to get the full stack trace both in the
server log and in the 500 response body:

```gb
http.listen(":8080", handler, {"debug": true});
```

Only `debug` sends traces to clients. The `GEBLANG_DEBUG` environment variable (any
non-empty value other than `0`) writes the full trace to the server's stderr while
clients still get the generic body, so it is safe on a server that remote clients
can reach: `GEBLANG_DEBUG=1 geblang server.gb`.

### Server error logging

Connection-level failures, such as TLS handshake errors and malformed requests,
happen before any handler runs, so you cannot catch them. Each one is written to
standard error as a line starting with `http.serve: ` or `http.listen: `. To handle
them yourself, for logging, metrics or alerting, pass an `onError` callback. This
one counts them in a `store.Store` called `failures`:

```gb
http.listen(":8080", handler, {"onError": func(string msg): void {
    failures.incr("connection");
}});
```

The callback receives one message per failure and runs in the task that serves the
connection; its return value is ignored. It runs outside any request, so it is
never [isolated](#handler-isolation-sharehandler): it sees and updates the
program's own state, with or without `shareHandler`. Each single list, dict or set
operation it makes is safe alongside the program's own; a read-modify-write
sequence needs a lock, a `store.Store` or an atomic.

Startup errors (a bad address, a missing certificate) are not sent to `onError`.
`http.serve` and `http.listen` raise them as ordinary errors.

## Handler isolation (`shareHandler`)

Requests run at the same time, so by default each one gets its own copy of the
handler and everything it uses. One request cannot see or spoil another's changes,
and what a request changes is discarded with it. Set `shareHandler: true` to use
one handler for all requests instead, so that they share a router, a pool or a
config:

```gb
http.serve(":8080", handler, {"shareHandler": true});
net.serve("127.0.0.1", 9000, handler, {"shareHandler": true});
```

With `net.serve` the copy is made for each connection rather than each request.
[Isolated and shared handlers](../11a-requests-state.md#isolated-and-shared-handlers)
has a short example of both modes, and
[Request isolation, compared with PHP](../11a-requests-state.md#request-isolation-compared-with-php)
sets out what runs once, per request and shared for each way of running a server.

### Sharing state safely

When a handler is shared, each single operation on a `list`, `dict` or `set` (a
read, write, removal or iteration) is safe while requests run concurrently, but a
sequence of them, such as `hits[k] = (hits.get(k) ?? 0) + 1`, can lose updates. Use
a `store.Store` or the `async.sync` primitives for shared counters and other
read-modify-write state. Both backends behave identically.

This handler counts requests in a `store.Store` and keeps the last five paths in a
list guarded by a lock. The program copies the list under the same lock before
reading it:

<!-- doctest:run -->
```gb
import async;
import async.sync as sync;
import http;
import io;
import store;

let stats = store.Store();
let recentGuard = sync.Mutex();
list<string> recent = [];

func handle(http.Request req): http.Response {
    stats.incr("requests");
    recentGuard.lock();
    try {
        recent.push(req.path);
        if (recent.length() > 5) {
            recent.removeAt(0);
        }
    } finally {
        recentGuard.unlock();
    }
    return http.response("ok", 200);
}

let server = http.listen("127.0.0.1:0", handle, {"shareHandler": true});
let base = "http://" + http.serverAddr(server);

let clients = [async.run(() => http.get(base + "/page/${n}").status()) for n in 1..20];
io.println((await async.all(clients)).unique());
http.close(server);

recentGuard.lock();
let lastSeen = recent.copy();
recentGuard.unlock();
io.println(stats.get("requests"));
io.println(lastSeen.length());
```

```text
[200]
20
5
```

Pass such a copy, rather than the shared list itself, to library calls such as a
database insert or an HTTP request. See [Patterns for shared lists and objects](../09a-channels-shared-state.md#patterns-for-shared-lists-and-objects).

**Module variables.** A value that a shared handler assigns to a module variable is
seen at once by every other request and by the program. An update such as
`n = n + 1` is a read and then a write, so requests running together can lose one.
Use a `store.Store` or the `async.sync` primitives for that.

### What an isolated request copies

The copy is made as the request goes along, and only of what it uses:

- **Module variables.** A request copies a variable the first time it reads or
  writes it, with the value the program holds at that moment. A variable the
  request never uses is not copied, however large it is. Two variables that refer
  to the same list, dict or object still refer to one copy inside the request,
  whichever is used first.
- **Objects used as handlers.** With `http.listen(addr, app.handle)`, each request
  gets its own copy of the object, or uses the object itself when the handler is
  shared.
- **Stream and WebSocket callbacks.** The callback of an `http.stream` response or
  a WebSocket upgrade follows the handler that returned it: shared when that is
  shared, the request's copy otherwise.
- **Routes and middleware.** The route handlers and `web.before` / `web.after`
  callbacks that `web.handle` runs belong to the request that calls `web.handle`:
  inside an isolated request they use that request's copies, and from a shared
  handler or outside a server they update the program's variables.
- **Function values** are copied with the state they act on. A bound method value
  (`let tick = counter.tick;`) held in a global, or inside an object, list or dict,
  calls the method on the request's copy of `counter`, and a closure read back from
  a `store.Store` uses the request's copy of the variables it captured. Two
  references to the same method value still share one copy of its receiver. The
  handler module's variables that those functions use are the request's copies too.
- **Decorators.** A decorated function or method uses the request's copy of the
  variables its decorator captured. A decorator that counts or caches starts each
  request with what the program held, and what a request adds is discarded with it.
  Keep a cache or counter that must last in a `store.Store`, or share the handler.
- **An `ndarray`** shares its storage with the original until the request first
  writes it with `set` (directly or through a view). The request then gets a private
  copy that all its views of that array use, so a large array that requests only
  read costs nothing to isolate.

**Imported modules** are isolated the same way. The first time a request touches a
module (calling one of its functions, methods, static methods or interface
defaults, calling a closure created there, or reading one of its variables or class
statics), it gets a private view of that module:

- The module's variables, exported or not, and its class statics are copied one by
  one as the request first uses them, so the number of exports does not matter.
  Functions, classes and enums need no copy.
- Everything in the same request, including tasks it starts, shares those copies.
  Writes never reach the program or another request, and a module the request never
  touches costs nothing.
- An `import` inside the handler gives the same private view as one at the top of
  the file. A module first imported inside a request is loaded for that request
  only: its top-level code and `init` blocks run for each request that imports it,
  and again when the program itself first imports it. Its own imports of modules the
  program already loaded use the request's copies.
- Constructors of imported classes, including a subclass calling `parent()`, and
  closures read back from a `store.Store` also act on the request's copy of the
  module they were declared in.

**While the program keeps working.** The program can go on changing its own lists,
dicts, sets and objects in place (`push`, `set`, index and field assignment, `sort`
and the rest), and the variables its closures capture, while isolated requests run,
from the top level, a task or a generator. A request's copy is never taken halfway
through such a change, so it always sees a whole list, dict, object or value. A
change already in progress at the instant a server starts is not covered.

## Request-scoped handles

Sockets, listeners, files, streams, processes and database connections opened with
module functions belong to the request or connection that opened them. Anything
still open when the handler returns is closed then, including handles opened by
tasks the handler started. Open long-lived resources such as a database pool or a
listener outside the handler, at module level or in startup code, and pass them in.

An `http.Client`, an `http.CookieJar` and a `log.Logger` are not tied to a request.
They work for as long as your program keeps them, so a service can create one on
first use and reuse it. When the request that created it ends, a client closes its
idle connections, and a file or syslog logger its file or socket. The next use
opens them again. (A `log.toStream` logger still needs its stream to be open.)

Requests and tasks can share a client. `setDefaultHeader`, `setBaseUrl`,
`setTimeout` and `attachCookieJar` change it for every user of the client, from the
next request it sends.

## Graceful shutdown

`http.listen` returns an opaque `http.ServerHandle`. Give it to `http.shutdown` to
let the requests in progress finish before the server stops, for example when the
process is told to end:

```gb
let server = http.listen(":8080", handler);
sys.onSignal("SIGTERM", func(string sig): void {
    http.shutdown(server, 10000);
});
http.wait(server);   # returns once the requests have finished
```

- `http.shutdown(server, timeoutMs = 5000)` stops accepting new connections, closes
  open connections that have not started a request, and lets in-flight requests
  finish. If they are still running at the deadline, it throws a `TimeoutError`. A
  `timeoutMs` of `0` waits without a limit. A second `http.shutdown` waits for the
  first within its own deadline.
- `http.wait(server)` blocks until the server has stopped, however that happens:
  until a running `http.shutdown` has finished its requests or passed its deadline.
- `http.close(server)` stops the server at once, ending a shutdown in progress.

Neither `http.shutdown` nor `http.wait` waits for open WebSockets.

<a id="which-concurrency-model-do-i-want"></a>

## Concurrency limits

Each request runs concurrently with the others, and a handler that waits on I/O
does not hold up other requests. By default there is no cap, and `maxConcurrent`
sets one:

- **No cap (default).** This handles thousands of concurrent connections, and most
  apps stop here. It suits fast handlers, a moderate number of active connections,
  and load that is bursty rather than sustained.
- **`maxConcurrent`.** Use it when handlers are slow or hold expensive resources
  (database connections, large amounts of memory, long-lived WebSocket sessions),
  and too many at once could run you out of memory or overload downstream services.
  It gives you predictable peak memory, and clients a clean `503` instead.

Start without a cap, and set one the first time a slow handler or a memory ceiling
matters:

```gb
let server = http.listen(":8080", handler, {
    "maxConcurrent": 1000,     # at most 1000 active handlers; 0 = unbounded
    "queueSize": 500,          # requests waiting for a slot
    "onOverload": "reject",    # "reject" | "wait" | "drop"
});
let stats = http.serverStats(server);
# {"active": 42, "queued": 7, "rejected": 0, "maxConcurrent": 1000}
```

`onOverload` decides what happens when the slots and the queue are both full:

| Value | A new request |
|---|---|
| `"reject"` (default once a cap is set) | Gets a 503 with the body `server at capacity` |
| `"wait"` | Waits until a slot opens. Nothing is rejected, and the queue size becomes informational |
| `"drop"` | Has its connection closed silently, with no body |

**Streams and WebSockets.** A WebSocket or stream response gives its slot back once
the handler returns it, so open streams do not block ordinary requests. They are
capped separately by `maxStreams` (default 10000, `0` unlimited); a request that
would open one more gets 503.

**Connections.** `maxConcurrent` counts requests. To cap open TCP connections,
including idle keep-alive connections and those still sending headers, set
`maxConnections`, as in `{"maxConnections": 10000, "maxConcurrent": 1000}`.

A connection over the cap is not refused: the server stops accepting until an open
connection closes, so the new client waits in the operating system's listen
backlog. Slow or idle clients still release their connection at the
[read and idle timeouts](#read-and-write-timeouts). The default is `0`, unlimited,
because a safe cap depends on the process file-descriptor limit and on how many
clients sit behind each keep-alive connection. Set it below the descriptor limit
(`ulimit -n`) on public servers.

### Concurrency limits and database pools

`maxConcurrent` bounds requests in flight, which bounds memory. A database pool's
`maxOpenConns` bounds connections to the database, which protects the database.
Size each for what it protects; `maxConcurrent` is usually several times
`maxOpenConns`, because requests spend part of their time outside the database.

Admitted requests that find every connection busy wait in the pool, so give
database calls a deadline (`queryWithTimeout`, `execWithTimeout`,
`begin(timeoutMs)`) to fail them quickly instead of letting them pile up. Pick
`onOverload` by what clients should see at the cap: `"reject"` sheds load with an
immediate 503 that a load balancer or client can retry elsewhere, while `"wait"`
queues requests and turns a spike into added latency. See
[Pool sizing and concurrency](16-data-stores/01-database.md#pool-sizing-and-concurrency).

## Request body limits

`maxBodyBytes` caps the request body the server will read. A larger one (by
`Content-Length` or while streaming) is answered with `413 Request Entity Too
Large` before the handler runs. The default is 10 MiB (10485760 bytes); `0` means
unlimited. To allow 50 MiB, pass `{"maxBodyBytes": 50 * 1024 * 1024}`.

`maxBodyValues` is the `maxValues` budget `Request.json()` applies to the body (see
`json.parse`). The default is 1000000; `0` means unlimited.

Request headers are limited to 1 MiB in total. A larger request line and headers
are answered `431 Request Header Fields Too Large` before the handler runs. The
limit is fixed.

## Read and write timeouts

The server bounds how long it waits on a slow client. All four options are in
milliseconds and `0` disables that timeout:

| Option                | Default | Bounds                                             |
|-----------------------|---------|----------------------------------------------------|
| `readHeaderTimeoutMs` | 10000   | Receiving the request line and headers             |
| `readBodyTimeoutMs`   | 15000   | Receiving the whole request body                   |
| `idleTimeoutMs`       | 120000  | A keep-alive connection waiting for its next request |
| `writeTimeoutMs`      | 60000   | Sending a response that makes no progress            |

Raise `readBodyTimeoutMs` if clients legitimately upload for longer than 15
seconds:

```gb
# Allow slow uploads up to 5 minutes.
http.listen(":8080", handler, {"readBodyTimeoutMs": 300000});
```

- **Slow headers, or idle.** The client is disconnected.
- **Slow bodies.** The client gets `408 Request Timeout` before the handler runs, and
  the connection is closed. A request takes its `maxConcurrent` slot before its body
  is read, so the cap also bounds how many bodies (up to `maxBodyBytes` each) are
  held in memory at once, and this timeout bounds how long a slow uploader can hold
  a slot. It covers only reading the request, not how long the handler runs, so
  streamed responses, server-sent events and WebSockets are unaffected.
- **Slow readers.** `writeTimeoutMs` applies to responses the handler returns whole,
  including files, and to each write and flush of a
  [streamed response](#streaming-a-response). It measures progress, not the total:
  the response fails only when no data can be sent for that long. A large download
  to a slow but live client still completes, while a client that has stopped reading
  is disconnected and frees its handler and slot.

WebSockets have their own limits (see
[Timeouts and keepalive](14d-websocket.md#timeouts-and-keepalive)).

## Connection blocklist (1.42.2)

Pass a `net.IpSet` as `ipBlocklist` to drop clients before they cost anything. The
set can change at any time:

```gb
let blocklist = net.ipSet(["203.0.113.0/24"]);
http.listen(":8080", handler, {"ipBlocklist": blocklist});

blocklist.add("198.51.100.7", 3600);   # ban for an hour
```

A connection from a blocked address is closed as soon as it is accepted, before any
TLS handshake or HTTP parsing, and gets no response. Each request is checked again
before its body is read, so a client blocked while it holds a kept-alive connection
is cut off on its next request. Behind `trustedProxies` the resolved client IP is
checked rather than the proxy's. `net.serve` accepts the same option.

`blocklist.dropped()` returns how many connections and requests have been dropped
this way since the set was made (1.58.0).

## Trusted proxies

Behind a reverse proxy or load balancer, every connection comes from the proxy. The
proxy passes on the real client in `X-Forwarded-*` headers, but anyone can send
those, so by default they are ignored and `scheme()`, `isSecure()`, `host()` and
`clientIp()` come from the connection itself. List the proxy addresses in
`trustedProxies` to honor the headers for connections from those addresses only:

```gb
http.listen(":8080", handler, {"trustedProxies": ["10.0.0.0/8", "127.0.0.1"]});
```

Entries are IPs or CIDRs. The keyword `"private"`, as in `["private"]`, covers any
loopback, link-local, or RFC 1918 / ULA address. From a trusted peer:

- **`clientIp()`** is the rightmost `X-Forwarded-For` address that is not itself a
  trusted proxy. An entry may carry a port, as in `198.51.100.7:4711` or
  `[2001:db8::7]:4711`. The walk stops at an entry that is not an address and uses
  the nearest trusted proxy, since entries further left are client-supplied. When
  every address is a trusted proxy the leftmost one is used, or the peer's own
  address if there are none.
- **`scheme()` and `isSecure()`** use the rightmost `X-Forwarded-Proto` entry, if it
  is `http` or `https` (any case).
- **`host()`** uses the rightmost `X-Forwarded-Host` entry, if it is a hostname
  (letters, digits, hyphens and underscores, no label starting or ending with a
  hyphen), an IPv4 address or a bracketed IPv6 address, with an optional port from 1
  to 65535.

An entry that does not qualify leaves the connection's scheme or `Host` in place. A
header sent on several lines is read as one comma-separated list in line order, so a
value a proxy appends, on its own line or at the end of the client's list, is the
one used for all three headers. From an untrusted peer the socket values win, so a
client cannot spoof its IP, scheme or host.

`viaTrustedProxy()`, or `viaTrustedProxy` in the dict form, is `true` when the
connection came from a trusted proxy (1.58.0). The server sets it, so a client
cannot fake it.

### Trusted headers

A proxy often adds headers of its own, such as the signed-in user or a request id.
List them in `trustedHeaders` so that only a trusted proxy can set them (1.58.0):

```gb
http.listen(":8080", handler, {
    "trustedProxies": ["10.0.0.0/8"],
    "trustedHeaders": ["X-Forwarded-User", "X-Request-Id"],
});
```

The server removes a listed header from every request that did not come from an
address in `trustedProxies`, before the handler sees the request. Without
`trustedProxies` it is always removed. Case does not matter, and `Host` cannot be
listed.

Make sure that the proxy replaces or removes these headers itself. Many proxies pass
on a header that the client sent, and the server cannot tell that from one the proxy
added. In nginx, `proxy_set_header X-Request-Id $request_id;` replaces it.

## TLS (HTTPS)

Give the server a `tls` block to serve HTTPS. For local development,
`selfSigned: true` creates a certificate in memory, and `http.serverCert(server)`
returns it as PEM so that a client can trust exactly that one instead of turning
verification off:

<!-- doctest:run -->
```gb
import http;
import io;

let server = http.listen(
    "127.0.0.1:0",
    func(http.Request req): http.Response { return http.response("secure"); },
    {"tls": {"selfSigned": true}}
);

let client = http.newClient({"tls": {"caCerts": http.serverCert(server)}});
io.println(client.get("https://" + http.serverAddr(server)).text());
http.close(server);
```

```text
secure
```

To add the certificate to a local trust store, write it to a file with
`io.writeText`. The server's `tls` block takes one source of certificates:

| Key | Meaning |
|---|---|
| `cert`, `key` | A real certificate and its private key, both PEM |
| `selfSigned` | `true` for a certificate covering `localhost`, `127.0.0.1`, `::1` and the bind host, or `["host", ...]` to set the names (SANs) explicitly |
| `autoCert` | [Certificates obtained for you](#automatic-certificates-acme--lets-encrypt) |

`minVersion: "1.3"` works with any of them, and with mutual TLS, to refuse clients
that offer only TLS 1.2; any value but `"1.2"` or `"1.3"` raises `ValueError`. By
default clients and servers accept TLS 1.2 and 1.3, and never an older version.
Cipher suites are the Go runtime's defaults and cannot be chosen.

### Client TLS options

Clients verify certificates against the system trust store. The `tls` option of
`http.newClient`, `http.requestWithOptions`, `http.requestStream` and the options
dict of `http.get`, `http.post`, `http.postJson` and `http.request` changes that:

| Key           | Type           | Default | Meaning |
|---------------|----------------|---------|---------|
| `verify`      | bool           | `true`  | Set `false` to skip certificate verification (testing / self-signed only) |
| `caCerts`     | string / bytes | none    | PEM certificate(s) to trust in addition to the system roots |
| `caCertsOnly` | bool           | `false` | When `true`, trust *only* `caCerts` and ignore the system roots. `true` without `caCerts` raises `ValueError` |
| `clientCert`  | string / bytes | none    | PEM client certificate for mutual TLS |
| `clientKey`   | string / bytes | none    | PEM private key for `clientCert` (the two must be supplied together) |
| `serverName`  | string         | URL host | Name sent as SNI and that the server certificate must match, for a certificate that does not name the host in the URL (such as dialling by IP); the `Host` header is unchanged. It applies to every connection made with this `tls` block: on `http.newClient`, to every request the client makes, including redirects to other hosts |
| `minVersion`  | string         | `"1.2"` | Lowest TLS version to accept: `"1.2"` or `"1.3"`; any other value raises `ValueError` |

The `tls` dict of `net.connectTcp`, `net.dial`, `sockets.dial` and `redis.connect`
takes `minVersion` too. A key that a client, server or socket `tls` dict does not
accept raises `ValueError` naming the function and the key.

### Mutual TLS (server-side client certificates)

With mutual TLS the client proves who it is with a certificate too. Add `clientCa`
and `clientAuth` to the server's `tls` block:

| Key          | Type           | Meaning |
|--------------|----------------|---------|
| `clientCa`   | string / bytes | PEM CA certificate(s) that signed acceptable client certs |
| `clientAuth` | string         | `"require"` (default when `clientCa` is set): the client must present a certificate, which is verified; `"optional"` verifies only if one is offered |

```gb
let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    let cert = req.clientCert();
    return http.response(cert == null ? "anonymous" : "caller: " + cert["subject"]);
}, {"tls": {"selfSigned": true, "clientCa": caPem, "clientAuth": "optional"}});
```

`req.clientCert()` is `null` when no client certificate was presented, otherwise a
dict with `subject`, `issuer`, `serialNumber`, `notBefore`, `notAfter` and
`dnsNames`. The client presents its certificate with `clientCert` and `clientKey`.
Under `"require"`, a request without a valid certificate fails the TLS handshake,
which the client sees as an `IOError`.

### Automatic certificates (ACME / Let's Encrypt)

A public server can obtain and renew its own certificates:

```gb
http.serve(":443", handler, {
    "tls": {
        "autoCert": ["example.com", "www.example.com"],
        "autoCertCacheDir": "/var/lib/geblang/acme",
        "autoCertEmail": "ops@example.com",
    },
});
```

| Key                | Type           | Meaning |
|--------------------|----------------|---------|
| `autoCert`         | string / list  | The host (or hosts) to obtain certificates for; this is the allowlist |
| `autoCertCacheDir` | string         | Directory to persist issued certs and the ACME account key (defaults to `geblang-autocert` in the per-user cache dir); use a private, persistent path in production |
| `autoCertEmail`    | string         | ACME account contact address (optional) |

Certificates are issued on the first TLS connection for a listed host via the
TLS-ALPN-01 challenge on the same `:443` listener, so no separate port-80 server is
needed. The host must be publicly resolvable to the server for issuance to succeed.
`autoCert` cannot be
combined with `cert`/`key` or `selfSigned`.

**The cache holds private keys**, so it is created with owner-only permissions
(`0700`). Point `autoCertCacheDir` at a directory only the server's user can access.
When the process has no per-user cache directory (for example a service started
without `HOME` or `XDG_CACHE_HOME`), `http.serve` and `http.listen` refuse to start
with an error asking for `autoCertCacheDir`, rather than using a shared temporary
directory where another local user could read or plant the keys.

### HTTP/2

HTTPS servers negotiate HTTP/2 automatically; no option is required. Servers
without TLS use plain-text HTTP/1.1.

## Server options

`http.serve` and `http.listen` accept these in their third argument:

| Option | See |
|---|---|
| `shareHandler` | [Handler isolation](#handler-isolation-sharehandler) |
| `debug`, `onError` | [Handler errors and debug mode](#handler-errors-and-debug-mode) |
| `maxConcurrent`, `queueSize`, `onOverload`, `maxConnections`, `maxStreams` | [Concurrency limits](#concurrency-limits) |
| `maxBodyBytes`, `maxBodyValues` | [Request body limits](#request-body-limits) |
| `readHeaderTimeoutMs`, `readBodyTimeoutMs`, `idleTimeoutMs`, `writeTimeoutMs` | [Read and write timeouts](#read-and-write-timeouts) |
| `ipBlocklist` | [Connection blocklist](#connection-blocklist-1422) |
| `trustedProxies` | [Trusted proxies](#trusted-proxies) |
| `trustedHeaders` | [Trusted headers](#trusted-headers) |
| `tls` | [TLS](#tls-https) |
| `maxWebSocketMessageBytes`, `webSocketAllowedOrigins`, `webSocketPingIntervalMs`, `webSocketIdleTimeoutMs`, `webSocketWriteTimeoutMs` | [WebSocket](14d-websocket.md#message-size-limit) |

Any other key raises `ValueError` naming the function and the key, and the server
does not start:

```text
http.listen: unknown option "maxConcurent"
```

A value of the wrong type or out of range raises `ValueError` as well, such as
`"maxBodyBytes": "1k"`, a negative limit or timeout, an `onOverload` other than the
three above, a `trustedProxies` entry that is not an IP or CIDR, or a
`trustedHeaders` entry that is not a header name. `net.serve` does
the same for its `maxConnections`, `idleTimeoutMs`, `ipBlocklist` and
`shareHandler` values.
