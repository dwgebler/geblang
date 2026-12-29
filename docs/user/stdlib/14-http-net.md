# HTTP, Networking, And WebSockets

## HTTP

Import `http` for client calls and simple servers.

- server: `serve`, `listen`, `close`, `shutdown`, `serverAddr`, `serverCert`
- client: `get`, `post`, `postJson`, `request`, `requestWithOptions`, `requestStream`
- streaming: `stream`, `streamWrite`, `streamFlush`, `streamClose` (server); `requestStream` (client)
- helpers: `parseJson`, `Headers`, `Cookie`, `response`, `jsonResponse`
- classes exported by import: `Request`, `Response`

```gb
import http;
import io;

let response = http.get("https://example.com");
io.println(response["status"]);
```

`http.get(url, headers)`, `http.post(url, body, headers)` and
`http.postJson(url, value, headers)` take an optional argument of request
headers, a dict or an `http.Headers` value:

```gb
let me = http.get("https://api.example.com/me", {"Authorization": "Bearer " + token});
```

After the headers, `http.get`, `http.post`, `http.postJson` and the
`http.request(method, url, body, headers)` form take an optional options dict
with the client options of `requestWithOptions`: `timeoutMs`,
`connectTimeoutMs`, `readTimeoutMs`, `maxResponseBytes`, `followRedirects`,
`blockPrivateNetworks` and `tls`, validated the same way (see Client
configuration and TLS below). `method`, `url`, `body` and `headers` there
raise `ValueError` because the call takes them as arguments.

```gb
let page = http.get(userUrl, {}, {"blockPrivateNetworks": true, "timeoutMs": 5000});
```

A call that passes `blockPrivateNetworks: true` or `tls` closes its connection
after the response, so every such call opens a new connection. To reuse
connections across many requests with those options, create one client with
`http.newClient` and call its methods.

Every HTTP request function, `http.newClient` and the `Client` methods raise
`ValueError` naming the function and the key for an option they do not
accept, so a misspelled option fails instead of being ignored:

```text
http.get: unknown option "blockPrivateNetwork"
```

A value of the wrong type, in an options dict or a `tls` dict, raises
`ValueError` too (`blockPrivateNetworks: "true"`, `url: 5`); a missing `url`
raises `RuntimeError`. Each function's keys are documented with it;
`requestStream` also takes `idleTimeoutMs` and `maxEventBytes`, and
`Client.requestAsync` takes no `maxResponseBytes` or retry keys. The same check applies to the `limit` options dict of
`fetchAll`, `getAll` and `Client.fetchAll`, and to each dict request spec
given to `fetchAll`, `fetchStream`, `Client.fetchAll` and `Client.fetchStream`
(`method`, `url`, `body`, `headers`).

Every client call has a 30 second timeout by default and raises
`TimeoutError` when it expires. A response body larger than 64 MiB
(67108864 bytes) raises `IOError` instead of being buffered. Change either
with `timeoutMs` / `maxResponseBytes` on `requestWithOptions`, the options dict
of `get` / `post` / `postJson` / `request`, `http.newClient` or
`Client.request`; `0` removes the limit. For larger or
open-ended bodies use `requestStream`.

`timeoutMs` caps the whole request. Two finer limits are off by default and
apply under that cap:

- `connectTimeoutMs` bounds getting a connection: DNS lookup, TCP connect and
  the TLS handshake (a pooled keep-alive connection is ready at once).
- `readTimeoutMs` bounds waiting for the server: from sending the request to
  receiving the response headers, then each wait for more body data. It is an
  idle limit, so a slow but steady body never trips it.

Both raise `TimeoutError` with a message naming the option, for example
`http readTimeoutMs (2s) exceeded awaiting response headers from
api.example.com`. They are accepted by `requestWithOptions`, the options dict of the simple
calls, `requestStream`, `http.newClient` (as client defaults) and `Client.request` /
`Client.requestAsync` (overriding the client's defaults for that call; `0`
turns one off).

```gb
let client = http.newClient({"connectTimeoutMs": 2000, "readTimeoutMs": 5000});
let r = client.request({"url": "https://api.example.com/report", "readTimeoutMs": 30000});
```

### The Response object

Client calls (`get`, `post`, `postJson`, `request`, the request builder's
`send`, the client methods, and `fetchAll`) return a `Response` object with
reader methods:

```gb
let r = http.get("https://api.example.com/users/7");

r.status();         # 200 (int)
r.ok();             # true for any 2xx
r.text();           # body as a string
r.bytes();          # body as raw bytes
r.json();           # body parsed as JSON
r.body();           # the raw body value, untyped (same as r["body"])
r.header("ETag");   # first value of a header, or null
r.headerValues("Set-Cookie");   # every value of a header, as list<string>
r.headers();        # all response headers
r.url();            # the final URL after any redirects (empty for non-request responses)

r.isSuccessful();   # 2xx
r.isRedirect();     # 3xx
r.isClientError();  # 4xx
r.isServerError();  # 5xx
r.isNotFound();     # 404
```

`text()` decodes a received body with the `charset` of its `Content-Type`
header. A byte order mark at the start of the body takes precedence and is
removed. Without a `charset`, or with an unknown one, the body is read as UTF-8.
Bytes that are invalid in a declared character set become U+FFFD. A server can
declare the wrong character set; `bytes()` always holds what it sent, for
[`encoding.decodeText`](10-bytes.md#character-sets). For an HTML page, which may
name its character set in the document, pass `bytes()` to
[`html.parse`](36-html.md#parsing-bytes). `json()` always reads UTF-8.

The client follows redirects automatically, up to 10 in a row; a longer
chain, or a loop, raises `IOError` ("stopped after 10 redirects"). The
returned `Response` is the final one, and `r.url()` gives its address. A
`301`, `302` or `303` repeats the request as a `GET` without a body, while
`307` and `308` repeat the original method and body.

Headers you set on the request (directly, through the request builder, or as
a client's default `headers`) are sent to every hop that stays on the
original origin: the same host and port, or an `http` to `https` upgrade on
the default ports. Once a redirect leaves that origin (another host, a
subdomain or another port), or goes from `https` to `http`, the client drops
every caller header except `Accept`, `Accept-Language`, `Content-Type`,
`Referer` and `User-Agent`, so `Authorization`, `Cookie`,
`Proxy-Authorization` and custom headers such as API keys never reach the
new destination or travel unencrypted. They stay dropped for the rest of the
chain, even if a later hop comes back. Cookies held in a cookie jar still
follow their own domain rules. To send credentials to the new destination,
set `followRedirects` to `false` and repeat the request yourself.

Set `followRedirects`
to `false` in `http.requestWithOptions` or `http.requestStream` to return the
first redirect response, including its status, headers, body and original URL.
The destination is not requested. The option must be a boolean.

`http.newClient({"followRedirects": false})` sets a reusable client's default.
`Client.request` and `Client.requestAsync` accept per-call overrides without
changing that default. Timeout overrides preserve the redirect policy.
Other client methods and batch operations inherit the client default; batch
request specifications do not accept per-item redirect overrides.

For a single call like `http.get`, a request that never reaches the server
(DNS failure, connection refused, reset) is raised as an `IOError` (catch it
with `try { ... } catch (IOError e) { ... }`). A timeout is the `IOError`
subclass `TimeoutError`, and a TLS/certificate failure is `TlsError`, so you can
retry on a timeout but fail fast on a bad cert; `catch (IOError e)` still catches
all three. In a parallel batch (`getAll` / `fetchAll`) the same failure is
reported on the Response instead, so one bad request does not abort the batch:

```gb
r.isError();   # true only for a transport-level failure
r.error();     # the failure message, or null when isError() is false
```

#### Repeated headers

A header the server sends more than once appears once in `headers()`, under
its canonical name. Its values are joined with `,` (as HTTP allows), except
`Set-Cookie`, which cannot be joined: one cookie is a string and several are a
`list<string>` with one entry per cookie. `header(name)` returns the first
`Set-Cookie` line, or the joined value of any other header, as before.
`headerValues(name)` returns every value exactly as received, in order, and an
empty list when the header is absent:

```gb
let r = http.get("https://example.com/login");
r.headers()["Set-Cookie"];      # ["sid=1; Path=/; HttpOnly", "theme=dark"]
r.header("Set-Cookie");         # "sid=1; Path=/; HttpOnly"
r.headerValues("set-cookie");   # ["sid=1; Path=/; HttpOnly", "theme=dark"]
```

The same convention applies to `StreamResponse.headers()` /
`headerValues(name)` and to the request headers a server handler receives
(below), where several `Cookie` headers are joined with `; ` so cookie lookups
see them all.

The `Response` is also index-compatible with the plain dict shape used in
earlier versions, so existing code keeps working:

```gb
r["status"];        # same as r.status()
r["body"];          # same as r.body()
r["headers"];       # same as r.headers()
r["url"];           # same as r.url()
let plain = r.toDict();   # a plain dict<string, any> snapshot
```

Recoverable HTTP transport and server I/O failures are surfaced as Geblang
exceptions. Server bind failures, including port conflicts, are `IOError`
values:

```gb
try {
    http.serve("127.0.0.1:8080", handler);
} catch (IOError e) {
    io.println("server could not start: " + e.message);
}
```

HTTP response statuses are not exceptions. A `404`, `422` or `500` response is
returned as a normal response value; inspect `response["status"]` and decide how
your application should handle it.

### The request builder

`http.request(url)` with a single argument starts an immutable, fluent
request builder. Each `withX` method returns a new builder, so a base
builder can be safely reused for several requests:

```gb
let r = http.request("https://api.example.com/users")
    .withMethod("POST")
    .withQuery("page", "2")
    .withHeader("X-Trace", "abc")
    .withHeaders({"X-A": "1", "X-B": "2"})
    .withJson({"name": "ada"})       # sets the body and Content-Type
    .withBearer(token)               # Authorization: Bearer <token>
    .withTimeout(2000)               # per-request timeout in ms
    .send();                         # returns a Response

io.println(r.status());
```

Available builder methods: `withMethod`, `withHeader`, `withHeaders`,
`withQuery`, `withBody`, `withBodyFile`, `withJson`, `withBearer`,
`withBasicAuth`, `withTimeout`, and `send`. Because each step is
immutable, sibling requests never leak each other's headers:

```gb
let base = http.request(url).withMethod("POST").withJson(payload);
let withAuth = base.withBearer(token);   # base is unchanged
```

A request body is a string, bytes, an `io.open` file handle or an `IOStream`;
any other value, including an `int`, is an error, so a number is never read as
a file (see [Sending and serving files](#sending-and-serving-files)). `withBodyFile(path)` streams a file from disk as the request body
(1.16.0). The file is opened at `send()` time, `Content-Length` comes
from the file size, and the contents never load into memory - use it for
large uploads. `withBody`, `withJson`, and `withBodyFile` replace each
other; the last one set wins:

```gb
let resp = http.request(uploadUrl)
    .withMethod("PUT")
    .withHeader("Content-Type", "application/octet-stream")
    .withBodyFile("/var/backups/archive.tar.gz")
    .send();
```

The older mutating builder from `http.build(url)` (`.method`, `.header`,
`.body`, `.timeout`) still works.

### Sending and serving files

File contents travel as a stream, never as a number. `io.open` returns an
opaque `io.FileHandle`, which a request body accepts; an `int` is never read
as a file:

| Direction | Use | Notes |
|-----------|-----|-------|
| Request body | `.withBodyFile(path)` on the request builder | Opened at `send()`, sets `Content-Length`, never loaded into memory |
| Request body | `"body": io.open(path, "r")`, `streams.open(path)` or `file.open(path)` | Works with `requestWithOptions`, `post`, `request`, `requestStream`; close the handle or stream afterwards |
| Response body | `web.http.serveFile(path, opts?)` | Streams from disk with `Content-Length`, `HEAD`, `Range`, `ETag` and `304` handling; see [Serving files](15-web-router.md#serving-files) |
| Response body | `"body": io.readBytes(path)` | Loads the whole file into memory; fine for small files |
| Response body | `http.stream(handler)` / `web.sse.streaming` | For content you generate incrementally, not for files on disk |

A resource handle is never a response body: a handler that returns an
`io.FileHandle` (or any other handle), directly or as `body`, gets a `500` and
the reason on stderr. `serveFile` works from a plain `http.listen` handler as
well as from the web router. It does not resolve `..`, so validate any path built from request
data before serving it.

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

Output:

```text
received quarterly figures
received quarterly figures
quarterly figures
```

### Parallel requests

`http.getAll(urls)` issues parallel GETs and returns a list of Responses
in the same order as the input. `http.fetchAll(requests)` is the general
form: each element may be a request builder or a request-spec dict. Both
accept an options dict whose `limit` caps how many run at once (0 or
omitted means unbounded), and both are awaitable.

When every request is a plain GET, pass the URLs directly:

```gb
import http;

let pages = await http.getAll(["https://example.com/page/1", "https://example.com/page/2", "https://example.com/page/3"], {"limit": 4});
```

When the requests differ, build each one with the request builder, bind it
to a name, and hand the list to `fetchAll`. Because each builder is an
immutable value, this reads as a set of described requests sent together:

```gb
let createUser = http.request(usersUrl)
    .withMethod("POST")
    .withBearer(token)
    .withJson({"name": "ada"});

let listTeams = http.request(teamsUrl).withBearer(token);

let responses = await http.fetchAll([createUser, listTeams]);

for (response in responses) {
    if (response.isError()) {
        /* The request never reached the server (see below). */
        io.println("request failed: " + response.error());
    } else if (response.ok()) {
        io.println(response.json());
    } else {
        io.println("server returned status " + (response.status() as string));
    }
}
```

**Reading the results.** Every entry is a `Response`, in the same order as
the input, so the list is uniform and you never have to type-check it. There
are three cases to tell apart:

- A request that succeeded: `response.ok()` is true (a 2xx status).
- A request that reached the server but came back with an HTTP error status:
  `response.ok()` is false, but `response.isError()` is *also* false. A
  `404` or `500` is a normal `Response`; check `response.status()` or the
  `isClientError()` / `isServerError()` predicates.
- A request that never completed a round trip at all (DNS lookup failed,
  connection refused, the timeout elapsed): `response.isError()` is true and
  `response.error()` holds the failure message. Its `status()` is `0`.

The batch never throws because one request failed, so a single bad entry
does not lose the others; check `response.isError()` first, as above.

A configured client exposes the same `fetchAll` for connection-pool reuse.

`http.fetchStream(requests)` takes the same list of builders or request-spec
dicts but hands back each `Response` as soon as it completes, instead of
waiting for the whole batch. It returns a `FetchStream`:

| Method | Description |
|--------|-------------|
| `next()` | Blocks for the next completed `Response`, or returns `null` once every one has been read. |
| `nextAsync()` | Awaitable form of `next()`. |
| `remaining()` | How many responses have not been read yet. |
| `done()` | `true` once every response has been read. |

Responses arrive in completion order, not input order. Each one carries
`response["index"]` (its position in the input list) and `response["url"]`.
Failed requests follow the same `isError()` rules as `fetchAll`.

```gb
let stream = http.fetchStream([
    http.request(usersUrl),
    {"method": "GET", "url": teamsUrl},
]);
while (!stream.done()) {
    let response = stream.next();
    io.println("request ${response["index"]} finished: ${response.status()}");
}
```

A configured client exposes the same `fetchStream`.

### Client-side response streaming (1.24.0)

`http.requestStream(options)` performs a request like `requestWithOptions`, but
instead of buffering the whole body it returns a `StreamResponse` you read
line-by-line as data arrives. This is the client-side analog of server-sent
events: long-polling feeds, chunked logs, and LLM token streams. The 64 MiB
response cap does not apply, and the default 30 second timeout covers only
connecting and receiving the response headers, so a stream can stay open.
Set `readTimeoutMs` to make `read()` raise `TimeoutError` when the server
goes quiet for longer than that.

| Option | Default | Description |
|--------|---------|-------------|
| `idleTimeoutMs` | `300000` | A read that receives no body data for this long raises `TimeoutError`. `readTimeoutMs` applies instead when it is smaller. `0` disables it. |
| `maxEventBytes` | `8388608` (8 MiB) | `nextEvent()` raises `IOError` and closes the stream when one event's data exceeds this many bytes. `0` disables it. |

| Method | Description |
|--------|-------------|
| `read()` | The next line of the body (trailing newline stripped), or `null` at end of stream. Decoded like `text()` on a `Response`. |
| `nextEvent()` | The next server-sent event as `{event, data, id}`, or `null` at end of stream. |
| `nextAwsEvent()` | The next AWS event-stream message as `{headers, payload}`, or `null` at end of stream. |
| `status()` | The HTTP status code. |
| `headers()` | The response headers as a dict; repeated headers follow the convention in [Repeated headers](#repeated-headers). |
| `headerValues(name)` | Every value of the named header as a `list<string>`. |
| `done()` | `true` once the stream has been fully read or closed. |
| `close()` | Closes the underlying connection (call it when you stop early). |

`nextEvent()` reads the `text/event-stream` format: `event` defaults to
`"message"`, several `data` lines are joined with newlines, comment lines
(starting with `:`) are skipped, and `id` keeps the last ID the server sent.
A final event without its closing blank line is still returned. `read()` and
`nextEvent()` consume the same body, so a caller can read a few raw lines
first.

```gb
let stream = http.requestStream({"url": "https://example.com/feed"});
let ev = stream.nextEvent();
while (ev != null) {
    io.println("${ev["event"]}: ${ev["data"]}");
    ev = stream.nextEvent();
}
```

`nextAwsEvent()` decodes AWS's binary event-stream framing, used by streaming
AWS APIs such as Bedrock's `InvokeModelWithResponseStream`. `headers` is a dict
of the message headers (strings, bools, ints, bytes, timestamps as epoch
milliseconds and UUIDs as strings) and `payload` is `bytes`. Both checksums
are verified; a corrupt or truncated message raises a `RuntimeError` naming
the problem and closes the stream.

Each stream is read independently, so a stream waiting on a slow server
does not hold up others. `close()` may be called from another task; a
`read()` blocked on that stream then raises `IOError`. A line longer than
1 MiB (1048576 bytes) raises `IOError` and closes the stream.

```gb
let stream = http.requestStream({
    "method":  "GET",
    "url":     "https://example.com/events",
    "headers": {"Accept": "text/event-stream"},
});
if (stream.status() != 200) {
    stream.close();
    throw RuntimeError("stream failed: " + (stream.status() as string));
}
let line = stream.read();
while (line != null) {
    if ((line as string).startsWith("data: ")) {
        io.println("event: " + (line as string).substring(6));
    }
    line = stream.read();
}
stream.close();
```

### Client configuration

`http.newClient(opts)` creates a configurable, reusable client. Most options
shape the underlying connection pool and cookie behaviour:

| Key            | Type                          | Default | Meaning |
|----------------|-------------------------------|---------|---------|
| `timeoutMs`    | int                           | `30000` | Per-request deadline (entire request lifecycle); `0` for none |
| `connectTimeoutMs` | int | `0` (off) | Limit on DNS + connect + TLS handshake; raises `TimeoutError` |
| `readTimeoutMs` | int | `0` (off) | Limit on waiting for response headers and on each wait for body data; raises `TimeoutError` |
| `followRedirects` | bool | `true` | Follow redirects; `false` returns the first redirect response |
| `maxResponseBytes` | int                       | `67108864` | Largest response body accepted; larger raises `IOError`. `0` for no limit |
| `baseUrl`      | string                        | none    | Prefix for relative URLs passed to `client.get(...)` etc. |
| `headers`      | dict<string, string> / Headers | empty  | Default headers added to every request |
| `cookieJar`    | CookieJar or `true`           | none    | Persist cookies across requests. Pass an explicit `http.newCookieJar()` to inspect/share, or `true` to attach a fresh jar |
| `keepAlive`    | bool                          | `true`  | Reuse the underlying TCP/TLS connection. Set `false` to force a new connection per request (debugging only) |
| `maxIdleConns` | int                           | Go default | Idle-connection pool size (per host and total) |
| `proxy`        | string                        | none    | Forward all requests through this HTTP/HTTPS proxy URL |
| `proxyFromEnv` | bool                          | `true`  | Honour the `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY` environment variables. Set `false` to send requests directly whatever the environment says; `proxy` overrides both |
| `tls`          | dict                          | none    | TLS settings (see TLS below): `verify`, `caCerts`, `caCertsOnly`, `clientCert`, `clientKey`, `serverName`, `minVersion`. A `serverName` here applies to every request the client makes, including redirects to other hosts |
| `blockPrivateNetworks` | bool | `false` | Refuse to connect to loopback, private, link-local, shared, multicast and unspecified addresses. The check runs on the address each connection actually dials, after name resolution, so it also covers redirects. Through a proxy, the client resolves the target host and refuses a non-public address before sending the request; the proxy may itself be on a private address. The proxy resolves the name again, so through a proxy the check does not cover a name that changes address between the two lookups |

`blockPrivateNetworks` is also accepted, with the same meaning, by
`http.requestWithOptions` and `http.requestStream` (and so by
`async.http.requestWithOptions`), and by the options dict of `http.get`,
`http.post`, `http.postJson` and `http.request(method, url, body, headers,
options)`, per call. Other network calls have no such option and connect to
any address they are given: the request builder, `http.fetchAll`,
`http.getAll`, `http.fetchStream`, the other `async.http` functions,
`websocket.connect`, `sockets`, `ssh`, `smtp` and `mailer`, `redis`, the
`messaging` brokers, the `llm` providers, the `mcp` HTTP transport, and the
metrics, tracing and syslog exporters. Use `http.newClient` with the option,
or `requestWithOptions`, for URLs that come from users.

Per-call options accepted by `Client.request(opts)` cover retries and
timeouts in addition to the standard `method`, `url`, `body`, and `headers`:

| Key                  | Type      | Default                | Meaning |
|----------------------|-----------|------------------------|---------|
| `timeoutMs`          | int       | client default         | Overrides the per-request timeout for this call |
| `connectTimeoutMs`   | int       | client default         | Overrides the connect limit for this call; `0` turns it off |
| `readTimeoutMs`      | int       | client default         | Overrides the read limit for this call; `0` turns it off |
| `followRedirects` | bool | client default | Overrides redirect handling for this call |
| `maxResponseBytes`   | int       | client default         | Overrides the response size cap for this call; `0` for no limit |
| `retries`            | int       | `1` (no retry)         | Total attempts including the first |
| `retryBackoffMs`     | int       | `100`                  | Base backoff before retry 2; doubled each retry, with full jitter |
| `retryBackoffMaxMs`  | int       | `5000`                 | Upper bound on a single sleep |
| `retryStatuses`      | list<int> | `[502, 503, 504, 429]` | Status codes that trigger a retry |

These values raise `ValueError`:

- A negative int option in these two tables, a negative `timeoutMs` in
  `Client.requestAsync`, `http.requestWithOptions` and `http.requestStream`,
  or a negative `limit` in `fetchAll`, `getAll` and `Client.fetchAll`. Use
  `0` where the table lists it to turn a limit off.
- A negative or non-int value for `Client.setTimeout` and the request
  builder's `timeout` and `withTimeout`.
- Options that are not a dict, in every HTTP request function and
  `http.newClient`.
- An address that is not a string or a handler that is not a function, in
  `http.serve`, `http.listen`, `http.stream` and `websocket.upgrade`.
- A URL, method, body, header name or header value of the wrong type, in the
  request functions, `Client`, the request builder, `http.Headers`, cookie
  jars, request and response accessors and `web` routing.

### TLS (HTTPS)

Clients verify TLS certificates against the system trust store by default. The
`tls` option customises this:

| Key           | Type           | Default | Meaning |
|---------------|----------------|---------|---------|
| `verify`      | bool           | `true`  | Set `false` to skip certificate verification (testing / self-signed only) |
| `caCerts`     | string / bytes | none    | PEM certificate(s) to trust in addition to the system roots |
| `caCertsOnly` | bool           | `false` | When `true`, trust *only* `caCerts` and ignore the system roots. `true` without `caCerts` raises `ValueError` |
| `clientCert`  | string / bytes | none    | PEM client certificate for mutual TLS |
| `clientKey`   | string / bytes | none    | PEM private key for `clientCert` (the two must be supplied together) |
| `serverName`  | string         | URL host | Name sent as SNI and that the server certificate must match, for a certificate that does not name the host in the URL (such as dialling by IP); the `Host` header is unchanged. It applies to every connection made with this `tls` block: on `http.newClient`, to every request the client makes, including redirects to other hosts |
| `minVersion`  | string         | `"1.2"` | Lowest TLS version to accept: `"1.2"` or `"1.3"`; any other value raises `ValueError` |

`http.requestWithOptions`, `http.requestStream` and the options dict of
`http.get`, `http.post`, `http.postJson` and `http.request` accept the same
`tls` block per call. The `tls` dict of `net.connectTcp`, `net.dial`,
`sockets.dial` and `redis.connect` takes `minVersion` too. A key that a
client, server or socket `tls` dict does not accept raises `ValueError` naming
the function and the key.

Without `minVersion`, clients and servers accept TLS 1.2 and TLS 1.3 and never
an older version, with the Go runtime's default cipher suites. Cipher suites
cannot be chosen.

`http.serve` / `http.listen` serve HTTPS when their opts dict carries a `tls`
block: pass `{cert, key}` (PEM) for a real certificate, or `{selfSigned: true}`
to generate an in-memory certificate for local development. A self-signed cert
covers `localhost`, `127.0.0.1`, `::1`, and the bind host; pass
`selfSigned: ["host", ...]` to set the SANs explicitly. `http.serverCert(server)`
returns the served certificate as PEM so a client can trust it precisely
instead of disabling verification - write it to a file with
`io.writeText` to add it to a local trust store.

Add `minVersion: "1.3"` to the server's `tls` block (with `cert`/`key`,
`selfSigned`, `autoCert` or mutual TLS) to refuse clients that offer only TLS
1.2; the default, `"1.2"`, accepts TLS 1.2 and 1.3. Any other value raises
`ValueError`.

```gb
import http;
import io;

let server = http.listen(
    "127.0.0.1:0",
    func(dict<string, any> req): dict<string, any> { return {"status": 200, "body": "secure"}; },
    {"tls": {"selfSigned": true}}
);

let url = "https://" + http.serverAddr(server) + "/";

# trust the server's self-signed cert precisely (no verify:false needed)
let client = http.newClient({"tls": {"caCerts": http.serverCert(server)}});
io.println(client.get(url)["body"]);   # secure

http.close(server);
```

#### Mutual TLS (server-side client certificates)

A server verifies client certificates by adding `clientCa` (the CA pool to
check presented certs against) and `clientAuth` to its `tls` block:

| Key          | Type           | Meaning |
|--------------|----------------|---------|
| `clientCa`   | string / bytes | PEM CA certificate(s) that signed acceptable client certs |
| `clientAuth` | string         | `"require"` (default when `clientCa` is set) presents and verifies; `"optional"` verifies only if a cert is offered |

A handler that received a rich `Request` reads the verified peer certificate
with `req.clientCert()` - `null` when no client certificate was presented,
otherwise a dict with `subject`, `issuer`, `serialNumber`, `notBefore`,
`notAfter`, and `dnsNames`:

```gb
let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    let cert = req.clientCert();
    if (cert == null) {
        return http.response("client certificate required", 401);
    }
    return http.jsonResponse({"caller": cert["subject"]});
}, {"tls": {"selfSigned": true, "clientCa": caPem, "clientAuth": "require"}});
```

The client presents its certificate with the `clientCert` / `clientKey`
options shown in the table above. Under `"require"` a request without a
valid certificate fails the TLS handshake (surfaced as an `IOError` on the
client).

#### Automatic certificates (ACME / Let's Encrypt)

Instead of supplying `cert`/`key`, a public server can obtain and renew
certificates automatically with `autoCert`:

| Key                | Type           | Meaning |
|--------------------|----------------|---------|
| `autoCert`         | string / list  | The host (or hosts) to obtain certificates for; this is the allowlist |
| `autoCertCacheDir` | string         | Directory to persist issued certs and the ACME account key (defaults to `geblang-autocert` in the per-user cache dir); use a private, persistent path in production |
| `autoCertEmail`    | string         | ACME account contact address (optional) |

```gb
http.serve(":443", handler, {"tls": {"autoCert": "example.com"}});

http.serve(":443", handler, {
    "tls": {
        "autoCert": ["example.com", "www.example.com"],
        "autoCertCacheDir": "/var/lib/geblang/acme",
        "autoCertEmail": "ops@example.com",
    },
});
```

Certificates are issued on the first TLS connection for an allowlisted host
via the TLS-ALPN-01 challenge on the same `:443` listener, so no separate
port-80 challenge server is needed. The host must be publicly resolvable to
the server for issuance to succeed. `autoCert` cannot be combined with
`cert`/`key` or `selfSigned`.

The cache holds private keys, so it is created with owner-only permissions
(`0700`). When the process has no per-user cache directory (for example a
service started without `HOME` or `XDG_CACHE_HOME`), `http.serve` /
`http.listen` refuses to start with an error asking for `autoCertCacheDir`
rather than falling back to a shared temporary directory, where another
local user could read or plant the keys. Point `autoCertCacheDir` at a
directory only the server's user can access.

#### HTTP/2

HTTPS servers negotiate HTTP/2 automatically (Go's `net/http`); no option is
required. Plain-text HTTP/1.1 is used for non-TLS servers.

### Cookie jars

A cookie jar persists `Set-Cookie` responses and replays them on subsequent
requests to matching hosts. This is the right shape for any client that needs
to maintain a session (login, CSRF tokens, server-stored basket, etc.).

```gb
let jar     = http.newCookieJar();
let session = http.newClient({"cookieJar": jar, "baseUrl": "https://api.example.com"});

session.post(
    "/login",
    "{\"user\":\"ada\",\"password\":\"...\"}",
    {"Content-Type": "application/json"}
);

# the session cookie is automatically sent on subsequent requests
let me = session.get("/me");

# inspect or persist the cookies between runs
for (c in jar.cookies("https://api.example.com")) {
    io.println(c["name"] + "=" + c["value"]);
}
```

`CookieJar.cookies(url)` returns a `list<dict>` with `name`, `value`,
`domain`, `path`, `secure`, and `httpOnly`. `CookieJar.setCookies(url, list)`
populates the jar from a saved list (useful for reusing a session across
process restarts). `CookieJar.clear()` empties the jar,
including for every client that uses it.

`CookieJar.receiveCookies(url, headers)` ingests response `Set-Cookie` headers
when a response came from an in-process adapter rather than a network client.
Header names are case-insensitive; `Set-Cookie` may be a string or a list of
strings. The jar applies expiry, deletion, domain, path and Secure rules. Pass
an absolute HTTP(S) response URL so cookies get the correct scope. Invalid
cookie lines are ignored, as in the network client; invalid argument shapes
or relative URLs throw.

```gb
import http;
import io;

let jar = http.newCookieJar();
jar.receiveCookies("https://example.test/login", {
    "Set-Cookie": "sid=one; Path=/; Secure; HttpOnly",
});
io.println(jar.cookies("https://example.test/account")[0]["value"]);
jar.receiveCookies("https://example.test/logout", {"Set-Cookie": "sid=; Max-Age=0; Path=/; Secure"});
io.println(jar.cookies("https://example.test/account").isEmpty());
```

```text
one
true
```


### Proxies and connection control

Most production workloads benefit from a small idle pool and a proxy:

```gb
let client = http.newClient({
    "baseUrl":      "https://internal.example.com",
    "proxy":        "http://proxy.example.com:3128",
    "keepAlive":    true,
    "maxIdleConns": 32,
    "timeoutMs":    10000,
});
```

Without `proxy`, every client, and the module-level calls such as `http.get`,
use the `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY` environment variables when they
are set; requests to `localhost` and loopback addresses never use them. The
variables are read once, when the program first sends a request. A client
that must not go through a proxy set in its environment, such as one that
calls an internal service directly, turns them off:

```gb
let direct = http.newClient({"proxyFromEnv": false});
```

### User-Agent

Every outgoing HTTP request defaults to `User-Agent: Geblang/1.0`. Override
by setting your own value either in the per-call `headers` argument or as a
`headers` default on the client:

```gb
let c = http.newClient({"headers": {"User-Agent": "MyApp/2.0"}});
```

Network errors are always retried up to `retries`. When all attempts are
exhausted, the last response (or the last network error) is returned to
the caller; no exception is thrown.

```gb
let client = http.newClient({"timeoutMs": 5000});
let resp = client.request({
    "method": "GET",
    "url": "https://example.com/flaky",
    "retries": 5,
    "retryBackoffMs": 200,
    "retryStatuses": [502, 503, 504, 429, 500],
});
```

`http.stream(handler)` creates a low-level streaming response. Its handler takes
one `http.StreamHandle` argument. The status and headers are sent before the
handler runs, so a handler error cannot change the status; it ends the response
and is logged to stderr as `http.serve: stream handler error: <Class>: <message>`.
The source-level
`web.sse.streaming(handler)` wrapper gives the handler an `sse.EventStream`
that can write and flush chunks while the request remains open:

```gb
import sys;
import web.sse as sse;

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

The server's `writeTimeoutMs` (default 60000) applies to each streamed write
and flush: a `streamWrite` or `streamFlush` that makes no progress for that
long, because the client has stopped reading, raises `TimeoutError` and the
connection is closed, so a stalled client cannot pin the handler. Time
between writes is not limited, so a quiet event stream stays open. `0`
disables the deadline.

### Concurrency limits

`http.listen` and `http.serve` accept an optional opts dict that caps
simultaneous in-flight handlers and decides what happens when the cap is
reached. Defaults preserve the unbounded behaviour - the opts dict is
opt-in.

The server opts dict accepts `maxConcurrent`, `queueSize`, `onOverload`,
`maxConnections`, `maxStreams`, `tls`, `trustedProxies`, `ipBlocklist`,
`maxBodyBytes`, `maxBodyValues`, `readHeaderTimeoutMs`, `readBodyTimeoutMs`,
`idleTimeoutMs`, `writeTimeoutMs`, `maxWebSocketMessageBytes`,
`webSocketAllowedOrigins`, `webSocketPingIntervalMs`,
`webSocketIdleTimeoutMs`, `webSocketWriteTimeoutMs`, `shareHandler`, `debug`
and `onError`. Any other key raises `ValueError` naming the function and the
key, and the server does not start:

```text
http.listen: unknown option "maxConcurent"
```

A value of the wrong type or out of range, such as `"maxBodyBytes": "1k"`,
a negative limit or timeout, an `onOverload` other than `"reject"`, `"wait"`
or `"drop"`, or a `trustedProxies` entry that is not an IP or CIDR, raises
`ValueError` as well. `net.serve` raises `ValueError` for its
`maxConnections`, `idleTimeoutMs`, `ipBlocklist` and `shareHandler` values in
the same way.

```gb
let id = http.listen(":8080", handler, {
    "maxConcurrent": 1000,    # at most 1000 active handlers; 0 = unbounded
    "queueSize":     500,     # requests waiting for a slot
    "onOverload":    "reject", # "reject" | "wait" | "drop"
});
```

`onOverload` controls the action when slots and queue are both full:

- `"reject"` (default once a cap is set) responds with HTTP 503 and the
  body `server at capacity`.
- `"wait"` keeps the request blocked until a slot opens. There is no
  rejection at all; the queue size becomes informational.
- `"drop"` closes the connection silently without writing a body.

A WebSocket or stream response gives its slot back once the handler returns
it, so open streams do not block ordinary requests. Open WebSockets and
streams are capped separately by `maxStreams` (default 10000, `0`
unlimited); a request that would open one more gets 503.

`maxConcurrent` counts requests, not connections. To cap open TCP
connections (including idle keep-alive connections and connections still
sending headers), set `maxConnections`. A connection over the cap is not
refused: the server stops accepting until an open connection closes, so
the new client waits in the operating system's listen backlog. The default
is `0`, unlimited, because a safe cap depends on the process file-descriptor
limit and on how many clients sit behind each keep-alive connection; set it
below the descriptor limit (`ulimit -n`) on public servers. Slow or idle
clients still release their connection at the read and idle timeouts below:

```gb
http.listen(":8080", handler, {"maxConnections": 10000, "maxConcurrent": 1000});
```

Read the pool's running counters with `http.serverStats(server)`:

```gb
let stats = http.serverStats(id);
# {"active": 42, "queued": 7, "rejected": 0, "maxConcurrent": 1000}
```

#### Which concurrency model do I want?

- **Default (no opts).** Each request runs concurrently with the others, and
  a handler that waits on I/O does not hold up other requests. This handles
  thousands of concurrent connections without any opt-in. Use it when your
  handlers are fast, total active connections are moderate, and load is
  bursty rather than sustained. Most apps stop here.

- **Bounded concurrency (`maxConcurrent` opt).** Caps how many handlers run
  at once and queues the rest. Use it when handlers are slow or hold
  expensive resources (database connections, large amounts of memory,
  long-lived WebSocket sessions) and an unbounded number of in-flight
  requests could run you out of memory or overload downstream services. The
  cap gives you predictable peak memory and a clean `503` backpressure signal
  instead of running out of memory.

Rule of thumb: start without opts, and switch to `maxConcurrent` the first
time a slow handler or a memory ceiling matters.

#### Concurrency limits and database pools

`maxConcurrent` and a database pool's `maxOpenConns` limit different things.
`maxConcurrent` bounds requests in flight, which bounds memory. `maxOpenConns`
bounds connections to the database, which protects the database. Size each
for what it protects; `maxConcurrent` is usually several times `maxOpenConns`,
because requests spend part of their time outside the database. Admitted
requests that find every connection busy wait in the pool, so give database
calls a deadline (`queryWithTimeout`, `execWithTimeout`, `begin(timeoutMs)`)
to fail them quickly instead of letting them pile up. Pick `onOverload` by
what clients should see at the cap: `"reject"` sheds load with an immediate
503 that a load balancer or client can retry elsewhere, while `"wait"` queues
requests and turns a spike into added latency. See
[Pool sizing and concurrency](16-data-stores/01-database.md#pool-sizing-and-concurrency).

### Handler isolation (`shareHandler`)

By default each request (`http.serve` / `http.listen`) or connection
(`net.serve`) gets an isolated copy of the handler: its captured state is
deep-cloned, so concurrent invocations cannot see or race each other's
mutations. Set `shareHandler: true` in the opts dict to share one handler
across all invocations instead - this is how a framework keeps a single
application graph (one router, one pool, one config). The callback of an
`http.stream` response or a WebSocket upgrade that a handler returns follows
the handler: shared when it is shared, the request's copy otherwise.
A method used as the handler (`http.listen(addr, app.handle)`) follows the same
rule: each request gets its own copy of the object, or uses the object itself
when the handler is shared.
The route handlers and `web.before` / `web.after` callbacks that
`web.handle` runs belong to the request that calls `web.handle`: inside an
isolated request they use that request's copies, and from a shared handler or
outside a server they update the program's variables.
For a short example of both modes, see
[Isolated and shared handlers](../11-web-development.md#isolated-and-shared-handlers).
[Request isolation, compared with PHP](../11-web-development.md#request-isolation-compared-with-php)
sets out what runs once, per request and shared for each way of running a
server.

A request copies a module variable the first time it reads or writes it, with
the value the program holds at that moment. A variable the request never uses
is not copied, however large it is. Two variables that refer to the same list,
dict or object still refer to one copy inside the request, whichever is used
first.

An `ndarray` in the isolated copy shares its storage with the original until
the request first writes it with `set` (directly or through a view); the request
then gets a private copy that all its views of that array use, so a large array
that requests only read costs nothing to isolate.

Function values are copied with the state they act on. A bound method value
(`let tick = counter.tick;`) held in a global, or inside an object, list or
dict, calls the method on the request's copy of `counter`, and a closure read
back from a `store.Store` uses the request's copy of the variables it captured.
Two references to the same method value still share one copy of its receiver.
The handler module's variables that those functions use are the request's
copies too.

A decorator's own state follows the same rule: a decorated function or method
uses the request's copy of the variables its decorator captured. A decorator
that counts or caches starts each request with what the program held, and what a
request adds is discarded with it. Keep a cache or counter that must last in a
`store.Store`, or share the handler.

Imported modules are isolated the same way. The first time a request touches a
module (calling one of its functions, methods, static methods or interface
defaults, calling a closure created there, or reading one of its variables or
class statics), the request gets a private view of that module. The module's
variables, exported or not, and its class statics are copied one by one as the
request first uses them, so the number of exports does not matter; functions,
classes and enums need no copy. Everything
in the same request, including tasks it starts, shares those copies; writes
never reach the program or another request, and a module the request never
touches costs nothing. An `import` inside the handler gives the same private view
as one at the top of the file. A module first imported inside a request is loaded for that
request only: its top-level code and `init` blocks run for each request that
imports it, and again when the program itself first imports it. Its own
imports of modules the program already loaded use the request's copies.
Constructors of imported classes, including a subclass calling `parent()`,
and closures read back from a `store.Store` also act on the request's copy of
the module they were declared in.

The program can keep changing its own lists, dicts, sets and objects in place
(`push`, `set`, index and field assignment, `sort` and the rest), and the
variables its closures capture, while isolated requests run, from the top
level, a task or a generator: a request's copy is never taken halfway through
such a change, so it always sees a whole list, dict, object or value. A change
already in progress at the instant a server starts is not covered.

```geblang
http.serve(":8080", handler, {"shareHandler": true});
http.listen(":8080", handler, {"shareHandler": true});
net.serve("127.0.0.1", 9000, handler, {"shareHandler": true});
```

When a handler is shared, each single operation on a `list`, `dict` or `set` (a
read, write, removal or iteration) is safe while requests run concurrently, but
a sequence of them, such as `hits[k] = (hits.get(k) ?? 0) + 1`, can lose
updates. Use a `store.Store` or the `async.sync` primitives for shared counters
and other read-modify-write state. Both backends behave identically.

This shared handler counts requests in a `store.Store` and keeps the last five
paths in a list guarded by a lock. The program takes a copy under the same lock
before reading it:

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

list<Task<int>> clients = [];
for (int i = 0; i < 20; i++) {
    let page = i;
    clients.push(async.run(func(): int { return http.get(base + "/page/${page}").status; }));
}
int ok = 0;
for (task in clients) {
    if (async.await(task) == 200) {
        ok = ok + 1;
    }
}
http.close(server);

recentGuard.lock();
let lastSeen = recent.copy();
recentGuard.unlock();
io.println(ok);
io.println(stats.get("requests"));
io.println(lastSeen.length());
```

Output:

```text
20
20
5
```

Pass a copy taken under the lock, rather than the shared list itself, to
library calls such as a database insert or an HTTP request. See
[Patterns for shared lists and objects](../09-async-generators.md#patterns-for-shared-lists-and-objects).

On the VM, a shared handler's writes to module-level variables become
visible to other requests when the writing call returns, not at the
instant of the write; the evaluator applies them immediately. Code that
coordinates through module variables mid-request should use a
`store.Store` or the `async.sync` primitives, which are shared live on both
backends.

### Request-scoped handles

Native handles a handler opens while serving a request or connection
(sockets, listeners, files, streams, processes, database connections opened
with module functions) belong to that request: anything still open when
the handler returns is closed then, including handles opened by tasks the
handler started. Open long-lived resources such as a database pool or a
listener outside the handler, at module level or in startup code, and pass
them in.

An `http.Client`, an `http.CookieJar` and a `log.Logger` are not tied to a
request. They work for as long as your program keeps them, so a service can
create one on first use and reuse it. When the request that created it ends, a
client closes its idle connections, and a file or syslog logger its file or
socket. The next use opens them again. (A `log.toStream` logger still needs its
stream to be open.)

Requests and tasks can share a client. `setDefaultHeader`, `setBaseUrl`,
`setTimeout` and `attachCookieJar` change it for every user of the client, from
the next request it sends.

### Server request and response objects

A handler receives a plain request dict by default. To opt into a rich
`Request` object, declare the handler's first parameter as `http.Request`,
`?http.Request` or an imported name for it; everything else stays the same. The
handler can be a function, a closure, a static method or a bound method such as
`this.handle`, from this module or another. The handler may return a `Response`
(from `http.response`, `http.jsonResponse`, or `http.redirect`) or a plain dict.

A response `status` outside 100-999 is answered with `500` and logged as a
handler error, so a bad value never drops the connection.

A response `body` that is a string or bytes is sent as is; any other value,
including an `int`, is sent as its text. A response body is never read as a
file: to send one, see
[Sending and serving files](#sending-and-serving-files).

A response that sets no `Content-Type` is sent as `text/plain;
charset=utf-8` when its body is written as text (a string, a stream or any
other value) and as `application/octet-stream` when it is bytes or a served
file of unknown type; the type is never guessed from the body. Every response
carries `X-Content-Type-Options: nosniff`, so browsers do not guess either. Set
`Content-Type` to send HTML or any other type.

Line breaks in a response header value are sent as spaces, so a value cannot
start a header of its own.

The dict form carries `method`, `path`, `query`, `headers`, `body`, and
`remoteAddr`, plus the proxy-aware `scheme`, `host`, and `clientIp` keys
(resolved exactly as the `Request` accessors below, honoring
`trustedProxies`). A verified mTLS peer certificate appears under
`_clientCert`.

`request["query"]` is the raw query string as the client sent it, without the
`?` and still percent-encoded (`"q=a+b&tag=x"`), or `""` when there is none.
Read decoded values with `queryParam(name)` or `query()` on a
[`web.http`](15-web-router.md#routing-and-http-helpers) `Context` or `Request`.

```gb
import http;

let id = http.listen(":8080", func(http.Request req): http.Response {
    if (!req.isMethod("GET")) {
        return http.response("method not allowed", 405);
    }
    if (req.path == "/old") {
        return http.redirect("/new");          # 302 by default
    }
    let page = req.queryInt("page");           # ?int, null when absent
    return http.jsonResponse({
        "path": req.path,
        "page": page,
        "user": req.cookie("user"),            # ?string
        "secure": req.isSecure(),
    });
});
```

Outside a handler, `http.Request(dict)` builds a `Request` from a request dict
(the same keys as above), which is handy for testing a handler directly. The
other exported classes (`http.Response`, `re.Pattern`, `process.Result`, ...)
are called the same way, directly, through `from http import Request`, or as a
stored value:

```gb
let req = http.Request({"method": "POST", "path": "/items", "headers": {"X-Id": "7"}});
io.println(req.method + " " + req.header("X-Id"));   # POST 7
```

`Request` accessors, read inside a handler where `req` is the incoming request:

| Accessor | Result |
|----------|--------|
| `req.method` | field: "GET", "POST", ... |
| `req.path` | field: the URL path |
| `req.routePath` | field set by `web` routing: the path the router matched, without a trailing slash; under `geblang serve` with a folder, the page's own path; null otherwise |
| `req.pathInfo` | field set by `geblang serve` with a folder: the part of the path after the page (`/7` for `/blog/post/7` on `blog/post.gb`), empty on an exact match; null otherwise |
| `req.rawPath` | field: the path exactly as the client sent it, still percent-encoded; null on a request built by hand without one (1.53.0) |
| `req.isMethod("POST")` | Whether the method is POST. |
| `req.scheme()` | "http" or "https" |
| `req.isSecure()` | scheme is https |
| `req.host()` | request host |
| `req.clientIp()` | client IP (no port) |
| `req.clientCert()` | ?dict: verified client cert (mTLS), or null |
| `req.header("Accept")` | ?string, the header value (repeated headers joined) |
| `req.headerValues("Accept")` | list<string>: every value of the header, as received |
| `req.isJson()` | Content-Type is JSON |
| `req.text()` | body as a string |
| `req.json()` | body parsed as JSON |
| `req.cookie("sid")` | ?string |
| `req.query("q")` | ?string (first value) |
| `req.queryInt("page")` | ?int |
| `req.queryBool("debug")` | ?bool |
| `req.queryAll("tag")` | list<string> (all values) |
| `req.routeParam("id")` | ?string: a path parameter from a "/users/:id" route |
| `req.routeParams()` | dict<string, string>: all path parameters |
| `req.bodyBytes()` | body as raw bytes (text()/bodyText() give a string) |
| `req.toDict()` | a plain dict<string, any> snapshot |

`req.path` is percent-decoded and cleaned: dot segments are resolved and
repeated slashes collapsed, so `/a/x/../b` arrives as `/a/b`. `req.rawPath`
is the path exactly as the client sent it (`/a/x/../b`), still
percent-encoded, for inspecting requests, logging and verifying signatures
computed over the URL as sent. Characters the client did not encode stay as
they are, so `/a|b` has `rawPath` `/a|b`.

The server answers `400` with the text body `invalid request path`, before
the handler runs, when the path the client sent contains an encoded slash or
backslash (`%2F`, `%5C`, in either case), a literal backslash (`\`), or a
segment that only becomes `.` or `..` once decoded (`%2E%2E`, `.%2e`, `%2e`).
This stops a path such as `/users/..%2Fadmin/delete` from reaching
`/admin/delete`. A client that needs a `/` or `\` inside one value, such as
a file name, sends it in the query string or the body:

```text
GET /users/a%2Fb/delete          400 invalid request path
GET /users/delete?name=a%2Fb     200, req.query("name") is "a/b"
```

Every other encoded character is decoded once as usual:
`%20`, UTF-8 sequences and `%25` (so `%252F` arrives as the text `%2F`).

Route, serve files and make access decisions with `path` or `routePath`, never by decoding `rawPath`
yourself: a second decode is how encoded `..` and `/` slip past a check. The
request dict has the same `rawPath` key.

Server Response builders all return a `Response` (the same object the
client returns, with the `status()` / `ok()` / status-predicate methods):
`http.response(body, status=200)`, `http.jsonResponse(payload, status=200)`,
and `http.redirect(url, status=302)`.

Response header names are case-insensitive and stored once, spelled the way
they were most recently set: `withHeader("X-Request-ID", id)` stores
`"X-Request-ID"`, and a later `withHeader("x-request-id", id2)` replaces it
and stores `"x-request-id"`. `withHeader(name, value)` returns a copy with
that header replaced whatever casing it was set with before, so `headers()`
and `toDict()` carry a single entry. Header dicts passed to `http.response`
are collapsed the same way; when two keys differ only in case, the later one
wins, with its spelling. `header(name)` looks a header up by any casing.
`web.withHeader` on a dict response also replaces any differently-cased
entry. The `http.Headers` object and headers received over the network use
Go's canonical form (`"X-Request-Id"`).

`Set-Cookie` is the exception to replacement: `withHeader("Set-Cookie", value)`
(and `web.withHeader`) adds the cookie to those already set, dropping only an
earlier cookie with the same name, and each cookie is written to the client as
its own `Set-Cookie` line. Once a response carries several cookies, `headers()`
holds them as a `list<string>`; a header dict passed to `http.response` may
also give any header a `list<string>` to send it more than once.
`headerValues(name)` returns every value of a header.

```gb
let r = http.response("ok")
    .withHeader("Set-Cookie", "sid=1; Path=/; HttpOnly")
    .withHeader("Set-Cookie", "theme=dark");
r.headers();                    # {"Set-Cookie": ["sid=1; Path=/; HttpOnly", "theme=dark"]}
r.headerValues("Set-Cookie");   # both lines
```

`http.jsonResponse` and `http.postJson` encode their payload exactly as
`json.stringify` does (1.41.3), so a class instance (or a list or dict of
them) sends its public fields, inherited ones included, or whatever its
`__serialize()` returns.

#### Trusted proxies

By default `scheme()`, `isSecure()`, `host()`, and `clientIp()` come from
the connection itself, and `X-Forwarded-*` headers are ignored (they are
trivially spoofable). When the server runs behind a reverse proxy or load
balancer, list the proxy addresses in `trustedProxies` so the forwarded
headers are honored only for connections coming from those addresses:

```gb
http.listen(":8080", handler, {"trustedProxies": ["10.0.0.0/8", "127.0.0.1"]});
# common shorthand for any private / loopback peer:
http.listen(":8080", handler, {"trustedProxies": ["private"]});
```

Entries are IPs or CIDRs; the keyword `"private"` expands to loopback,
link-local, and RFC 1918 / ULA ranges. When the immediate peer is trusted,
`clientIp()` is taken from `X-Forwarded-For` (the rightmost address that is
not itself a trusted proxy; an entry may carry a port, as in
`198.51.100.7:4711` or `[2001:db8::7]:4711`; the walk stops at an entry that
is not an address and uses the nearest trusted proxy, since entries further
left are client-supplied; when every address is a trusted proxy the leftmost
one is used, or the peer's own address if there are none), `scheme()`/`isSecure()` from
the rightmost `X-Forwarded-Proto` entry, and `host()` from the rightmost
`X-Forwarded-Host` entry. A header sent on several lines is read as one
comma-separated list in line order, so a value a proxy appends, on its own
line or at the end of the client's list, is the one used for all three
headers. The scheme is used only when it is `http` or `https` (any case),
and the host only when it is a hostname (letters, digits, hyphens and
underscores, no label starting or ending with a hyphen), an IPv4 address or a
bracketed IPv6 address, with an optional port from 1 to 65535; otherwise the connection's
scheme or `Host` is kept. From an untrusted peer the socket values win, so a
client cannot spoof its IP, scheme or host.

#### Request body limits

`maxBodyBytes` caps the request body the server will read. A request
whose body exceeds the cap (by `Content-Length` or while streaming) is
answered with `413 Request Entity Too Large` before the handler runs.
The default is 10 MiB (10485760 bytes); `0` means unlimited:

```gb
http.listen(":8080", handler, {"maxBodyBytes": 50 * 1024 * 1024});
```

`maxBodyValues` is the `maxValues` budget `Request.json()` applies to the
body (see `json.parse`). The default is 1000000; `0` means unlimited.

Request headers are limited to 1 MiB in total. A larger request line and
headers are answered `431 Request Header Fields Too Large` before the handler
runs. The limit is fixed.

#### Read and write timeouts

The server bounds how long it waits on a slow client. All four options
are in milliseconds and `0` disables that timeout:

| Option                | Default | Bounds                                             |
|-----------------------|---------|----------------------------------------------------|
| `readHeaderTimeoutMs` | 10000   | Receiving the request line and headers             |
| `readBodyTimeoutMs`   | 15000   | Receiving the whole request body                   |
| `idleTimeoutMs`       | 120000  | A keep-alive connection waiting for its next request |
| `writeTimeoutMs`      | 60000   | Sending a response that makes no progress            |

```gb
http.listen(":8080", handler, {
    "readHeaderTimeoutMs": 5000,
    "readBodyTimeoutMs":   300000,   # allow slow uploads up to 5 minutes
    "idleTimeoutMs":       60000,
});
```

A request whose body does not arrive in time is answered with
`408 Request Timeout` before the handler runs, and the connection is
closed. A request takes its `maxConcurrent` slot before its body is read,
so the cap also bounds how many request bodies (up to `maxBodyBytes` each)
are buffered at once and memory stays bounded. The body timeout is what
bounds how long a slow uploader can hold that slot: with the 15 second
default, a few clients trickling bodies cannot keep the server's slots
busy for long. A client that is too slow sending headers, or idle too
long, is disconnected.

The body timeout covers only reading the request. It does not limit how
long the handler runs, so streamed responses, server-sent events and
WebSocket connections are unaffected.

`writeTimeoutMs` applies to responses the handler returns whole,
including files, and to each write and flush of a streamed response
(`http.stream`, `web.sse.streaming`). It is a progress timeout, not a
total: the response fails only when no data can be sent to the client for
that long, so a large download to a slow but live client still completes,
while a client that has stopped reading is disconnected and frees its
handler and slot. WebSockets have their own limits (see
[Timeouts and keepalive](#timeouts-and-keepalive)).
Raise `readBodyTimeoutMs` if clients legitimately upload for longer
than 15 seconds.

#### Connection blocklist (1.42.2)

Pass a `net.IpSet` as `ipBlocklist` to drop clients before they cost
anything. A connection from a blocked address is closed as soon as it is
accepted, before any TLS handshake or HTTP parsing; each request is checked
again before its body is read, so a client blocked while it holds a
kept-alive connection is cut off on its next request, and behind
`trustedProxies` the resolved client IP is checked rather than the proxy's.
Blocked clients get no response. The set can change at any time:

```gb
let blocklist = net.ipSet(["203.0.113.0/24"]);
http.listen(":8080", handler, {"ipBlocklist": blocklist});

blocklist.add("198.51.100.7", 3600);   # ban for an hour
```

`net.serve` accepts the same option.

#### Handler errors and debug mode

When a handler throws and nothing catches it, the client receives a
generic `500 Internal Server Error` body and the server logs one line
to stderr (`http.serve: handler error: ValueError: ...`). Error text is
never sent to clients in this default mode (1.19.0; earlier releases
returned the raw error text in the 500 body).

During development, set the `debug` server option to get the full stack
trace both in the server log and in the 500 response body:

```gb
http.listen(":8080", handler, {"debug": true});
```

Only the `debug` option sends traces to clients. The `GEBLANG_DEBUG`
environment variable (any non-empty value other than `0`) writes the full
trace to the server's stderr while clients still get the generic body, so
it is safe to set on a server that remote clients can reach:

```sh
GEBLANG_DEBUG=1 geblang server.gb
```

#### Graceful shutdown

`http.listen` returns an opaque `http.ServerHandle`.
`http.shutdown(server, timeoutMs = 5000)` stops accepting new
connections, closes open connections that have not started a request, and
lets in-flight requests finish within the deadline. If they are still running
when it passes, `http.shutdown` throws a `TimeoutError`. A `timeoutMs` of `0`
waits without a limit.
`http.wait(server)` blocks until the server has stopped, however that
happens: until a running `http.shutdown` has finished its requests or passed its
deadline. So a signal handler can drain a server the main program is waiting on.
`http.close(server)` ends such a shutdown at once, and a second `http.shutdown`
waits for the first within its own deadline. Neither `http.shutdown` nor
`http.wait` waits for open WebSockets:

```gb
let server = http.listen(":8080", handler);
sys.onSignal("SIGTERM", func(string sig): void {
    http.shutdown(server, 10000);
});
http.wait(server);   # returns once the drain completes
```

#### Server error logging

Connection-level failures (TLS handshake errors, malformed requests) happen
before any handler runs, so they cannot be caught as Geblang errors. By
default each one is written to standard error as a line starting with
`http.serve: ` or `http.listen: `. Pass an `onError` callback in the server
options to handle them yourself instead (for logging, metrics, or alerting):

```gb
http.listen(":8080", handler, {"onError": func(string msg): void {
    io.println("server error: " + msg);
}});
```

The callback receives one message string per failure and runs in the task that
serves the connection; its return value is ignored. It runs outside any
request, so it is never isolated: it sees and updates the program's own state,
with or without `shareHandler`. Each single list, dict or set operation it
makes is safe alongside the program's own; a read-modify-write sequence needs
a lock, a `store.Store` or an atomic:

```gb
let failures = store.Store();
http.listen(":8080", handler, {"onError": func(string msg): void {
    failures.incr("connection");
}});
```

Errors from genuine
listener startup (bad address, missing certificate) are still returned from
`http.serve` / `http.listen` and surface as ordinary catchable Geblang errors.

## Net

Import `net` for DNS, TCP, and UDP. `listenTcp` returns a `net.ListenerHandle`
and the connect, accept and UDP functions return a `net.SocketHandle`; each
function accepts only the kind it works on:

- address helpers: `joinHostPort`, `splitHostPort`, `lookupHost`.
  `joinHostPort(host, port)` takes the port as an int (0-65535) or a string and
  brackets IPv6 hosts: `net.joinHostPort("::1", 8080)` is `"[::1]:8080"`.
  A host, address or port of the wrong type, a port outside 0-65535, and a
  `net.serve` handler that is not a function raise `ValueError`.
- TCP: `listenTcp`, `connectTcp`, `accept`, `read`, `write`, `close`,
  `localAddr`, `remoteAddr`, `setDeadline`, `clearDeadline`.
  `connectTcp(address, opts = {})` and `dial(host, port, opts = {})` take
  `timeoutMs` (connect timeout) and `tls`: `true`, or a dict of `verify`,
  `caCerts`, `caCertsOnly`, `clientCert`, `clientKey`, `serverName` and
  `minVersion` (as the HTTP client's `tls` option). Opts that are not a dict, a
  `timeoutMs` that is not a non-negative int, or any other key raise `ValueError`. `close` treats a handle that
  is already closed, or a TLS connection the peer already reset, as a clean close.
  `connectTcp` returns a `net.SocketHandle`; `dial` returns a dict with the
  socket as `handle`, a `stream` for line and chunk reads, and `localAddr` /
  `remoteAddr`
- UDP: `listenUdp`, `dialUdp`, `readFrom`, `writeTo`

For task-returning socket calls, import `async.net`.

`net.serve` accepts the same `maxConcurrent` / `queueSize` /
`onOverload` opts as `http.listen`. On overload, the listener closes
the accepted socket immediately (the same effect for `reject` and
`drop`). `idleTimeoutMs` (default `0`, off) makes a read or write on an
accepted connection that makes no progress for that long raise
`TimeoutError`, so a silent client cannot hold a handler forever; see
[sockets](14a-sockets.md#server-side) for when to set it. `maxConnections`
(default 10000, `0` unlimited) caps open connections; further clients wait to
be accepted until one closes. `net.serve` returns `{"handle": net.NetServerHandle, "localAddr": string}`; pass the
`handle` to `net.serverStats(handle)` to poll counters and to
`net.closeListener(handle)` to stop the server. `localAddr` reports the bound
address, useful with port `0`.

`net.serve` closes each connection when its handler returns or throws, so a
handler does not have to close it, and a handler error is logged to stderr.
If accepting fails, for example because the process has run out of file
descriptors during a connection flood, the listener waits briefly (backing
off up to one second) and keeps accepting rather than stopping.

Line reads on a network stream (`readLine`, `readLines` and the line iterator
on the `stream` of a `net.serve` or `net.dial` connection, and on the stdout /
stderr of an `ssh` session) accept at most 1 MiB
(1048576 bytes) per line, not counting the line ending. A longer line raises
`IOError`, so a peer that never sends a newline cannot exhaust memory.
`readAll` and `readLines` on such a stream stop at 64 MiB (67108864 bytes) in
total and raise `IOError`, so a peer that never closes cannot exhaust memory
either; pass `maxBytes` (`stream.readAll(maxBytes)`, `io.readLines(handle,
maxBytes)`) to change the cap, or `0` for no limit. Child process stdout and
stderr streams have the same 1 MiB line limit but no total limit; file and
other streams have neither. The generic `streams.readAll(src, chunk,
maxBytes)` raises `IOError` past `maxBytes` (default 64 MiB, `0` for no
limit) whatever the source.

Socket operations use the same error model as HTTP: connection failures,
deadline failures, and bind conflicts throw `IOError` so applications can
recover or report a clean message.

### IP and CIDR utilities (1.6.0)

`net` also exposes pure helpers for IP addresses and CIDR ranges,
useful for allow-lists, deny-lists, network classification, and
binary protocols. Backed by Go's `net/netip`.

| Function | Returns | Description |
|----------|---------|-------------|
| `net.parseIp(s)` | `dict<string, any>` | `{version: 4\|6, address: canonical, bytes: 4 or 16}` for any valid IPv4 / IPv6 address. Throws on malformed input. |
| `net.parseCidr(s)` | `dict<string, any>` | `{network, prefixLen, version, first, last, count}`. The network field is the masked base; count is the total host count and lifts to bigint for IPv6 ranges. Throws on malformed input. |
| `net.cidrContains(cidr, ip)` | `bool` | True when `ip` falls within `cidr`. IPv4-mapped IPv6 addresses (`::ffff:10.0.0.1`) match their IPv4 form. |
| `net.cidrRange(cidr)` | `dict<string, any>` | `{first, last, count}` for the CIDR's inclusive range. |
| `net.isIpv4(s)` | `bool` | True when `s` parses as IPv4. Never throws. |
| `net.isIpv6(s)` | `bool` | True when `s` parses as a native IPv6 address. Never throws; returns false for IPv4-mapped addresses. |
| `net.ipToBytes(s)` | `bytes` | Raw 4-byte (IPv4) or 16-byte (IPv6) representation. Throws on malformed input. |
| `net.ipFromBytes(b)` | `string` | Decodes 4 or 16 bytes back to a canonical IP string. Throws on any other length. |
| `net.ipSet(entries = [])` | `net.IpSet` | A thread-safe set of IPs and CIDR prefixes (1.42.2); see below. |

`net.IpSet` answers "is this address in any of these networks" in near
constant time however many entries it holds, and can be shared and updated
while servers use it:

| Method | Returns | Description |
|--------|---------|-------------|
| `add(entry, ttlSeconds = 0)` | `void` | Adds an IP or CIDR; a positive `ttlSeconds` makes it expire. Invalid input raises `ValueError`. |
| `remove(entry)` | `bool` | Removes an IP or CIDR; returns whether it was present. |
| `contains(ip)` | `bool` | True when `ip` is in the set or one of its prefixes; false for an invalid address. IPv4-mapped IPv6 addresses match their IPv4 form. |
| `size()` | `int` | Number of unexpired entries. |
| `entries()` | `list<string>` | The unexpired entries sorted by address: a single address as `192.0.2.7`, a prefix as `10.0.0.0/8`, IPv4-mapped addresses in IPv4 form (1.53.0). |
| `clear()` | `void` | Removes every entry. |

```gb
import net;
import io;

let allow = ["10.0.0.0/8", "192.168.0.0/16", "127.0.0.1/32"];

func isInternal(string ip): bool {
    for (cidr in allow) {
        if (net.cidrContains(cidr, ip)) {
            return true;
        }
    }
    return false;
}

io.println(isInternal("10.5.5.5"));     # true
io.println(isInternal("8.8.8.8"));      # false

let c = net.parseCidr("2001:db8::/32");
io.println(c["count"]);   # 79228162514264337593543950336
```

## Static File Server

`http.server` is an executable source module. Run it with `-m` to serve the
current directory for local development:

```sh
geblang -m http.server 8080
```

The optional port defaults to `8000`. The server binds to `127.0.0.1`, serves
`index.html` for directories when present, and otherwise renders a simple
directory listing.

The request path is cleaned before the handler sees it, so `..` segments
cannot leave the served directory: such a request, and a symbolic link or
Windows junction that resolves outside the directory, gets `404`. A
percent-encoded `..` or slash gets `400` from the server first (see
[Server request and response objects](#server-request-and-response-objects)).
A request dict passed to the handler directly whose
path still contains a `..` segment also gets `404`. File names in directory
listings are HTML-escaped.
To serve another directory from your own program, pass `http.server.handler(root)` to `http.serve` or
`http.listen`:

```gb
import http;
import http.server as staticserver;

http.serve("127.0.0.1:8000", staticserver.handler("public"));
```

`root` must exist; `handler` resolves it once, when called.

## WebSocket

Import `websocket` for low-level WebSocket client and server operations, or
`web.websocket` for the higher-level OO interface.

### Server: `web.websocket`

`ws.upgrade(handler)` returns a special HTTP response dict that triggers the
WebSocket handshake when returned from a route handler. Inside the handler,
`conn` is a `Connection` value with the full OO interface:

```gb
import web.router as router;
import web.websocket as ws;

let app = router.newRouter();

router.get(app, "/socket", func(dict<string, any> request): dict<string, any> {
    return ws.upgrade(func(ws.Connection conn): void {
        let msg = conn.readText();
        conn.sendText("echo: " + msg);
        conn.close();
    });
});
```

`Connection` methods: `sendText`, `readText`, `sendJson`, `readJson`,
`sendBytes`, `readBytes`, `close`.

### Client: `web.websocket`

```gb
import web.websocket as ws;

let conn = ws.connect("ws://127.0.0.1:8080/socket");
conn.sendJson({"message": "hello"});
let reply = conn.readJson();
conn.close();
```

`ws.connectWithHeaders(url, headers)` is available when custom headers are
needed (e.g. for authentication tokens). Both take an optional `opts` dict
with the client limits described under
[Client limits](#client-limits); the native form is
`websocket.connect(url, headers, opts)`.

### Low-level: `websocket`

For scripts that don't use the router, import the native `websocket` module
directly. `upgrade(handler)` works the same way - it returns a response dict
- but the handler receives a `websocket.WebSocketHandle` rather than a
`Connection`:

```gb
import http;
import websocket;

http.serve("127.0.0.1:8080", func(dict<string, any> request): dict<string, any> {
    return websocket.upgrade(func(any conn): void {
        websocket.sendText(conn, "hello " + websocket.readText(conn));
        websocket.close(conn);
    });
});
```

### Sharing a connection between tasks

A connection can be shared with tasks started by `async.run`:

- Sends (`sendText`, `sendBytes`, `sendJson`) are serialised per connection,
  so any number of tasks can send on the same connection at once.
- Only one task may read from a connection at a time. Keep a single read loop
  per connection and hand incoming messages to other tasks over a channel.
- `close()` may be called from any task. It makes a read or send that is
  blocked on that connection raise `IOError`, which is the way to stop a read
  loop from outside it. Call it once; see [Errors](#errors).
- An empty string is an ordinary empty message, not an end-of-stream marker.
  A read loop ends when the read raises.
- A send blocks once the peer stops reading and its network buffer is full,
  until the server's `webSocketWriteTimeoutMs` (10 seconds by default) fails
  it. When one task produces messages for many connections, give each
  connection a bounded `async.channel` drained by its own writer task, and
  close the connection when `trySend` reports the channel is full.

```gb
import async;
import async.channel as ch;
import web.websocket as ws;

let handler = func(ws.Connection conn): void {
    let outbox = ch.Channel<string>(64);
    let writer = async.run(func(): void {
        try {
            for (msg in outbox) {
                conn.sendText(msg as string);
            }
        } catch (IOError e) {
            # The connection closed mid-send; the read loop sees it too.
        }
    });
    try {
        while (true) {
            outbox.send("echo: " + conn.readText());
        }
    } catch (IOError e) {
        # The peer disconnected or another task closed the connection.
    } finally {
        outbox.close();
        async.await(writer);
    }
};
```

### Message size limit

A server accepts WebSocket messages up to 1 MiB (1048576 bytes) by default.
Set `maxWebSocketMessageBytes` in the `http.serve` / `http.listen` options
to change it, or `0` for no limit:

```gb
http.listen(":8080", handler, {"maxWebSocketMessageBytes": 8 * 1024 * 1024});
```

The limit applies to the whole message, including one a client sends in
several frames. When a message is larger, the server closes the connection
with status 1009 ("message too big") and the handler's `readText` /
`readBytes` raises an `IOError`. `maxBodyBytes` does not apply to
WebSocket messages; it only limits the HTTP request body.

### Timeouts and keepalive

A server applies three per-connection timeouts to upgraded WebSockets. Set
them in the `http.serve` / `http.listen` options; `0` disables one:

| Option | Default | Effect |
|--------|---------|--------|
| `webSocketPingIntervalMs` | `25000` | The server sends a ping this often. Clients answer automatically while they are reading. |
| `webSocketIdleTimeoutMs` | `60000` | A `readText` / `readBytes` that receives no message and no pong within this window raises `TimeoutError`. The window starts when the read starts, so a handler that only sends is not affected. |
| `webSocketWriteTimeoutMs` | `10000` | A send that cannot complete within this window (the client has stopped reading) raises `TimeoutError`. |

```gb
http.listen(":8080", handler, {"webSocketIdleTimeoutMs": 120000});
```

A connection that has timed out cannot be used again; end the handler.
`TimeoutError` is an `IOError`, so a read loop that catches `IOError` ends on
a timeout too.

When a handler throws, the error is logged to stderr and the client sees a
close with status 1011 and the reason `internal error`; the error text is not
sent to the client.

### Allowed origins

A browser sends an `Origin` header with every WebSocket upgrade. The server
accepts the upgrade when that origin's host is the host the request was sent
to, and refuses it with `403` otherwise, so a page on another site cannot
open a connection that carries the user's cookies. Clients that send no
`Origin`, such as `websocket.connect` without headers, are accepted.

List other origins a browser page may connect from in
`webSocketAllowedOrigins`:

```gb
http.listen(":8080", handler, {
    "webSocketAllowedOrigins": ["https://app.example.com", "http://localhost:5173"],
});
```

Each entry is a scheme, host and optional port, such as
`https://app.example.com`; a path, query or other scheme raises an error when
the server starts. Matching is exact apart from letter case:
`https://app.example.com` does not allow `http://app.example.com` or
`https://app.example.com:8443`. A scheme's default port is ignored, as
browsers leave it out of `Origin`: `https://app.example.com:443` is the same
entry as `https://app.example.com`, and `:80` likewise for `http`. The
same-host rule always applies.

### Client limits

A client connection from `ws.connect`, `ws.connectWithHeaders` or
`websocket.connect` has its own limits, set in the `opts` dict; `0` disables
one:

| Option | Default | Effect |
|--------|---------|--------|
| `maxMessageBytes` | `1048576` (1 MiB) | A larger incoming message closes the connection with status 1009 and the read raises `IOError` |
| `idleTimeoutMs` | `0` (off) | A `readText` / `readBytes` that receives no message, ping or pong within this window raises `TimeoutError`; the window starts when the read starts |
| `writeTimeoutMs` | `10000` | A send the server does not accept within this window raises `TimeoutError` |
| `pingIntervalMs` | `0` (off) | The client sends a ping this often, so a quiet server answers with pongs that keep `idleTimeoutMs` from firing |

```gb
let conn = ws.connect("wss://feed.example.com/live", {
    "maxMessageBytes": 8 * 1024 * 1024,
    "idleTimeoutMs": 90000,
    "pingIntervalMs": 30000,
});
```

A negative or non-int value for one of these, any other key, `opts` that are
not a dict, or headers that are not a `dict<string, string>` raise
`ValueError`.

The message limit and write timeout match the server defaults. The idle
timeout is off by default because many feeds are legitimately quiet for long
periods; set it (with `pingIntervalMs` when the server does not ping) so a
dead connection fails instead of blocking a read forever.

### Errors

Every WebSocket connection failure raises `IOError` (or its `TimeoutError` /
`TlsError` subclasses): a failed `connect`, the peer disconnecting, a message
over the size limit, a read or send that was blocked when the connection was
closed, and any use of a connection after `close()`, including a second
`close()`. Catch `IOError` to end a read loop:

```gb
try {
    while (true) {
        conn.sendText("echo: " + conn.readText());
    }
} catch (IOError e) {
    # The connection ended.
}
```

`readText` on a binary message is a usage error, not a connection failure,
and raises `RuntimeError`.

## URL Parsing And Manipulation

Import `url` to parse, construct, and transform URLs:

```gb
import url;
import io;

let u = url.URL("https://example.com:8080/search?q=hello#results");
io.println(u.scheme());    # https
io.println(u.host());      # example.com
io.println(u.port());      # 8080
io.println(u.path());      # /search
io.println(u.fragment());  # results

let q = u.query();
io.println(q["q"]);        # hello
```

A host name with characters outside ASCII is converted to the form DNS uses, so
`url.URL("http://bü.de/").host()` is `xn--b-eha.de`. A name that cannot be
converted raises `ValueError`.

### `url.URL` methods

| Method | Description |
|--------|-------------|
| `scheme()` | scheme string |
| `host()` | host without port |
| `port()` | port string (empty if default) |
| `path()` | path component |
| `query()` | `dict<string, string>` of query params |
| `fragment()` | fragment after `#` |
| `toString()` | full URL string |
| `toDict()` | dict with `scheme`, `host`, `port`, `path`, `query`, `fragment` keys |
| `withScheme(s)` | new URL with scheme replaced |
| `withHost(h)` | new URL with host replaced |
| `withPath(p)` | new URL with path replaced |
| `withQuery(q)` | new URL with query replaced (dict or raw string) |
| `withFragment(f)` | new URL with fragment replaced |
| `resolve(ref)` | resolve a reference URL against this base |
| `normalize()` | clean path and re-encode query string |

All `with*` methods return new `url.URL` values rather than mutating in place.

### Module-level functions

```gb
# parse returns a plain dict
let parts = url.parse("https://example.com/path?k=v");

# stringify reassembles a dict back into a URL string
let text = url.stringify({"scheme": "https", "host": "example.com", "path": "/users"});

# encode / decode query-string components
let encoded = url.encode("hello world");   # hello+world
let decoded = url.decode("hello+world");   # hello world

# joinPath appends path segments to a base URL string
let api = url.joinPath("https://api.example.com", "v1", "users");
# https://api.example.com/v1/users
```

Use `url.URL` for chaining or repeated access to URL parts. Use `url.parse`
when you need a plain dict, for example to pass directly to JSON.
