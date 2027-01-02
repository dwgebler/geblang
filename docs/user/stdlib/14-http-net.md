# HTTP client

Import `http` to call web services, download pages and send data to other
servers. One line is enough for a simple request. The same module covers
timeouts, redirects, retries, cookies and many requests at once when you need
them. It also runs servers, which have [their own page](14c-http-server.md).

| You want to | See |
|---|---|
| Fetch a page or call an API | [Your first request](#your-first-request) |
| Read the status, body or headers that came back | [The Response object](#the-response-object) |
| Cope with a server that is down | [When a request fails](#when-a-request-fails) |
| Limit how long a request may take, or how much it may send back | [Timeouts and size limits](#timeouts-and-size-limits) |
| Follow redirects, or stop at the first | [Redirects](#redirects) |
| Build a request step by step, or upload a file | [The request builder](#the-request-builder) |
| Send many requests at once | [Parallel requests](#parallel-requests) |
| Share a base address, headers and connections between requests | [Client configuration](#client-configuration) |
| Stay logged in between requests | [Cookie jars](#cookie-jars) |
| Try again when a server is busy | [Retries](#retries) |
| Fetch an address that a user typed in | [Addresses that come from users](#addresses-that-come-from-users) |
| Read events, logs or model output as they arrive | [Response streaming](#client-side-response-streaming-1240) |
| Use HTTPS with your own certificates | [TLS](14c-http-server.md#tls-https) |

<a id="http"></a>

## Your first request

`http.get` fetches an address and returns a `Response`. The runnable examples on
this page start a small server of their own, so that you can try them without a
network:

<!-- doctest:run -->
```gb
import http;
import io;

let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    if (req.path == "/users/7") {
        return http.jsonResponse({"id": 7, "name": "Ada"});
    }
    return http.response("no such user", 404);
});
string base = "http://" + http.serverAddr(server);

let found = http.get(base + "/users/7");
io.println(found.status());
io.println(found.json()["name"]);

let missing = http.get(base + "/users/99");
io.println("${missing.status()}: ${missing.text()}");

http.close(server);
```

```text
200
Ada
404: no such user
```

A `404`, `422` or `500` is a normal response, not an exception. Look at the
status and decide what your program should do.

There is a function for each common kind of request. The arguments after the
address and body are optional:

| Call | Does |
|---|---|
| `http.get(url, headers, options)` | A GET |
| `http.post(url, body, headers, options)` | A POST with the body you give |
| `http.postJson(url, value, headers, options)` | A POST with the value encoded as JSON |
| `http.request(method, url, body, headers, options)` | Any method |
| `http.requestWithOptions(options)` | Any request, described by one dict with `method`, `url`, `body`, `headers` and [client options](#options-for-a-single-call) |
| `http.request(url)` | Starts a [request builder](#the-request-builder) |
| `http.getAll`, `http.fetchAll`, `http.fetchStream` | [Several requests at once](#parallel-requests) |
| `http.requestStream(options)` | Reads the response [as it arrives](#client-side-response-streaming-1240) |
| `http.newClient(options)` | Creates a [reusable client](#client-configuration) |
| `http.newCookieJar()` | Creates a [cookie jar](#cookie-jars) |
| `http.parseJson(response)` | The body parsed as JSON, like `response.json()` |

The module also exports the classes `Request` and `Response`, and the helpers
`Headers` and `Cookie`. Its server functions are `serve`, `listen`, `close`,
`shutdown`, `serverAddr`, `serverCert`, `response`, `jsonResponse`, `stream`,
`streamWrite`, `streamFlush` and `streamClose`; see
[HTTP server](14c-http-server.md).

### Request headers

Pass headers as a dict or an `http.Headers` value:

```gb
let me = http.get("https://api.example.com/me", {"Authorization": "Bearer " + token});
```

<a id="user-agent"></a>

**User-Agent.** Every request is sent with `User-Agent: Geblang/1.0` unless you
set your own, either in the headers of one call or as a default on a client:

```gb
let c = http.newClient({"headers": {"User-Agent": "MyApp/2.0"}});
```

### Request bodies

A request body is a string, bytes, an `io.open` file handle or an `IOStream`.
Every call that takes a body accepts all four: the functions above, the methods
of a [client](#client-configuration), the request builder and the batch calls.
Any other value, including an `int`, is an error, so a number is never read as a
file.

```gb
let image = io.open("photo.png", "r");
let sent = client.request({
    "method": "POST",
    "url": uploadUrl,
    "headers": {"Content-Type": "image/png"},
    "body": image,
});
io.close(image);
```

| Body | Sent from | `Content-Length` | On a retry, or a `307` or `308` redirect |
|---|---|---|---|
| string, bytes, `io.memory` stream | The start (a stream: what is left of it) | Yes | Sent again in full |
| File handle, or an `IOStream` over a file | The handle's position | Yes | Sent again from the same position |
| Pipe, socket or other stream | What is left of it | No (chunked) | Not sent again: you get the error or the response as it is |

- **Files stay open.** The request never closes a handle or stream you pass.
  Close it yourself, and not before the response has arrived: an async or batch
  request is still reading it until then. A file is read in pieces, not loaded
  into memory.
- **Position.** A request leaves the handle at the end of the file. Call
  `io.seek` before you pass the same handle to another request, otherwise that
  body is empty. A [request builder](#the-request-builder) is the exception: it
  remembers where the file stood when you called `withBody`, and sends it from
  there every time.
- **Streams are read once.** Do not give one stream to two requests, or send a
  builder that holds one twice.
- **Streams that stall.** A timeout cannot interrupt a pipe or socket that has no
  data: the call ends when the stream next delivers data or closes.
- **Content type.** No body sets a `Content-Type`, so add the header when the
  server needs one. Only the JSON calls, `http.postJson` and `withJson`, set it.

See [Uploading a file](#uploading-a-file) and
[Sending and serving files](14c-http-server.md#sending-and-serving-files).

### Special characters in a query

Every client call percent-encodes control characters, spaces, `"`, `<`, `>` and
non-ASCII characters in the query of an address and leaves everything else as
given, so a query that is already encoded is unchanged.

### Options for a single call

`http.get`, `http.post`, `http.postJson` and the
`http.request(method, url, body, headers)` form take an options dict after the
headers:

```gb
let page = http.get(userUrl, {}, {"blockPrivateNetworks": true, "timeoutMs": 5000});
```

The keys are `timeoutMs`, `connectTimeoutMs`, `readTimeoutMs`,
`maxResponseBytes`, `followRedirects`, `blockPrivateNetworks` and `tls`, the
client options that `requestWithOptions` takes. [Client options](#client-options)
explains each. `method`, `url`, `body` and `headers` raise `ValueError` there,
because the call takes them as arguments.

A call that passes `blockPrivateNetworks: true` or `tls` closes its connection
after the response, so every such call opens a new one. To reuse connections
across many requests with those options, create one client with `http.newClient`
and call its methods.

## The Response object

`get`, `post`, `postJson`, `request`, the request builder's `send`, the client
methods and `fetchAll` all give you a `Response`:

| Method | Gives you |
|---|---|
| `status()` | The status code, such as `200`, as an int |
| `ok()`, `isSuccessful()` | `true` for any 2xx |
| `isRedirect()` | `true` for a 3xx |
| `isClientError()` | `true` for a 4xx |
| `isServerError()` | `true` for a 5xx |
| `isNotFound()` | `true` for a 404 |
| `text()` | The body as a string |
| `json()` | The body parsed as JSON |
| `bytes()` | The body as raw bytes |
| `body()` | The raw body value, untyped (same as `r["body"]`) |
| `header("ETag")` | The first value of a header, or `null` |
| `headerValues("Set-Cookie")` | Every value of a header, as `list<string>` |
| `headers()` | All response headers |
| `url()` | The final address after any [redirects](#redirects); empty for a response that did not come from a request |
| `isError()`, `error()` | Whether a request in a [batch](#parallel-requests) never reached the server, and the failure message |
| `toDict()` | A plain `dict<string, any>` snapshot |

On a response your program built, `text()`, `json()` and `bytes()` read the body as it
would be sent, whatever its type.

You can also read a response like a dict, the shape used in earlier versions:
`r["status"]`, `r["body"]`, `r["headers"]` and `r["url"]` match the methods of
the same names.

### Text and character sets

`text()` decodes a received body with the `charset` of its `Content-Type`
header. Without a `charset`, or with an unknown one, the body is read as UTF-8.

- **Byte order mark.** One at the start of the body takes precedence over the
  header, and is removed.
- **Invalid bytes.** Bytes that are invalid in a declared character set become
  U+FFFD.
- **Wrong declarations.** A server can declare the wrong character set. `bytes()`
  always holds what it sent, for
  [`encoding.decodeText`](10-bytes.md#character-sets).
- **HTML.** A page may name its character set in the document, so pass `bytes()`
  to [`html.parse`](36-html.md#parsing-bytes).
- **JSON.** `json()` always reads UTF-8.

### Repeated headers

A server may send the same header more than once, most often `Set-Cookie`.
`headerValues(name)` returns every value exactly as received, in order, and an
empty list when the header is absent:

```gb
let r = http.get("https://example.com/login");
r.headers()["Set-Cookie"];      # ["sid=1; Path=/; HttpOnly", "theme=dark"]
r.header("Set-Cookie");         # "sid=1; Path=/; HttpOnly"
r.headerValues("set-cookie");   # ["sid=1; Path=/; HttpOnly", "theme=dark"]
```

In `headers()` a repeated header appears once, under its canonical name, with its
values joined by `,` as HTTP allows. `Set-Cookie` cannot be joined: one cookie is
a string and several are a `list<string>` with one entry per cookie.
`header(name)` returns the first `Set-Cookie` line, or the joined value of any
other header.

`StreamResponse.headers()` and `headerValues(name)` follow the same convention, and so
do the request headers a server handler receives. There, several `Cookie`
headers are joined with `; ` so that cookie lookups see them all.

## When a request fails

A request that never gets an answer raises an exception. All of them are kinds
of `IOError`, so you can catch that alone or treat each case separately:

| What happened | Raised |
|---|---|
| DNS failure, connection refused or connection reset | `IOError` |
| A [time limit](#timeouts-and-size-limits) passed | `TimeoutError` |
| TLS or certificate failure | `TlsError` |

That lets you try again after a timeout, but give up at once on a bad
certificate:

<!-- doctest:run -->
```gb
import http;
import io;
import sys;

let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    sys.sleep(500);
    return http.response("finally");
});

try {
    let r = http.get("http://" + http.serverAddr(server), {}, {"timeoutMs": 50});
    io.println(r.text());
} catch (TimeoutError e) {
    io.println("too slow, try again later");
} catch (IOError e) {
    io.println("could not reach the server: " + e.message);
}
http.close(server);
```

```text
too slow, try again later
```

In a parallel batch (`getAll` or `fetchAll`) the same failure is reported on the
`Response` instead, so that one bad request does not end the batch; see
[Reading the results](#reading-the-results).

## Timeouts and size limits

Every client call has a 30 second timeout, and raises `TimeoutError` when it
expires. A response body larger than 64 MiB (67108864 bytes) raises `IOError`
instead of being held in memory. Change them with `timeoutMs` and
`maxResponseBytes`, where `0` removes the limit. For larger or open-ended bodies
use [`requestStream`](#client-side-response-streaming-1240).

`timeoutMs` caps the whole request. Two finer limits apply under that cap, and
are off by default:

- `connectTimeoutMs` bounds getting a connection: DNS lookup, TCP connect and
  the TLS handshake. A connection kept open from an earlier request is ready at
  once.
- `readTimeoutMs` bounds waiting for the server: from sending the request to
  receiving the response headers, then each wait for more body data. It is an
  idle limit, so a slow but steady body never trips it.

Both raise `TimeoutError` with a message naming the option, for example
`http readTimeoutMs (2s) exceeded awaiting response headers from
api.example.com`.

A client can hold the limits for all its requests, and one call can override
them:

```gb
let client = http.newClient({"connectTimeoutMs": 2000, "readTimeoutMs": 5000});
let r = client.request({"url": "https://api.example.com/report", "readTimeoutMs": 30000});
```

The options dict of `get`, `post`, `postJson` and `request`, and
`requestWithOptions`, take all four limits. `requestStream` and
`Client.requestAsync` take the three timeouts. On `Client.request` and
`Client.requestAsync`, `0` turns a limit off for that call.

## Redirects

The client follows redirects for you, up to 10 in a row. A longer chain, or a
loop, raises `IOError` ("stopped after 10 redirects"). The `Response` you get is
the final one, and `r.url()` gives its address.

A `301`, `302` or `303` repeats the request as a `GET` without a body. `307` and
`308` repeat the original method and body, except that a
[stream that can only be read once](#request-bodies) is not sent again: you get
the redirect response itself.

**Your headers stay with the original site.** Headers you set (directly, through
the request builder, or as a client's default `headers`) go to every hop on the
original origin: the same host and port, or an `http` to `https` upgrade on the
default ports. Once a redirect goes to another host, a subdomain or another
port, or from `https` to `http`, the client drops every header you set except
`Accept`, `Accept-Language`, `Content-Type`, `Referer` and `User-Agent`. So
`Authorization`, `Cookie`, `Proxy-Authorization` and custom headers such as API
keys never reach the new destination or travel unencrypted. They stay dropped
for the rest of the chain, even if a later hop comes back. Cookies in a cookie
jar still follow their own domain rules. To send credentials to the new
destination, turn redirects off and repeat the request yourself.

**Turning redirects off.** Set `followRedirects` to `false`, in the options of a
single call, `http.requestWithOptions` or `http.requestStream`, to get the first
redirect response itself, with its status, headers, body and original URL. The
destination is not requested. The option must be a boolean.

`http.newClient({"followRedirects": false})` sets the default for a client.
`Client.request` and `Client.requestAsync` can override it for one call without
changing it, and overriding a timeout leaves it as it is. The other client
methods and batch operations use the client's default; a request in a batch
cannot have its own setting.

## The request builder

When a request has several parts, `http.request(url)` with a single argument lets
you add them one at a time and finish with `send()`:

<!-- doctest:run -->
```gb
import http;
import io;

let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    return http.response("${req.method} page ${req.query("page")}: ${req.text()}");
});

let r = http.request("http://" + http.serverAddr(server) + "/users")
    .withMethod("POST")
    .withQuery("page", "2")
    .withHeader("X-Trace", "abc")
    .withJson({"name": "ada"})
    .withTimeout(2000)
    .send();
io.println(r.text());
http.close(server);
```

```text
POST page 2: {"name":"ada"}
```

| Method | Sets |
|---|---|
| `withMethod(method)` | The HTTP method |
| `withHeader(name, value)`, `withHeaders(dict)` | One header, or several |
| `withQuery(name, value)` | A query parameter, added after any the address already has |
| `withBody(body)` | The body: a string, bytes, a file handle or an `IOStream` |
| `withJson(value)` | The body as JSON, and its `Content-Type` |
| `withBodyFile(path)` | The body from a file (1.16.0) |
| `withBearer(token)` | `Authorization: Bearer <token>` |
| `withBasicAuth(user, password)` | HTTP basic authentication |
| `withTimeout(ms)` | The timeout for this request in milliseconds |
| `send()` | Nothing: sends the request and returns a `Response` |

`withBody`, `withJson` and `withBodyFile` replace each other, and the last one
wins.

**Builders never change.** Each `withX` method returns a new builder, so you can
reuse one as a starting point, and requests made from it never pick up each
other's headers:

```gb
let common = http.request(url).withMethod("POST").withJson(payload);
let withAuth = common.withBearer(token);   # common is unchanged
```

The older builder from `http.build(url)`, which changes in place (`.method`,
`.header`, `.body`, `.timeout`), still works.

### Uploading a file

`withBodyFile(path)` streams a file from disk. It is opened when you call
`send()`, `Content-Length` comes from the file size, and the contents are never
loaded into memory, so it suits large uploads:

```gb
let resp = http.request(uploadUrl)
    .withMethod("PUT")
    .withHeader("Content-Type", "application/octet-stream")
    .withBodyFile("/var/backups/archive.tar.gz")
    .send();
```

## Parallel requests

Fetching pages one after another adds up all the waiting. `http.getAll` sends the
GETs together, and `http.fetchAll` does the same for requests of any kind:

| Call | Takes | Gives you |
|---|---|---|
| `http.getAll(urls, options)` | A list of addresses | All the responses, in the order of the input |
| `http.fetchAll(requests, options)` | A list of request builders, or dicts with `method`, `url`, `body` and `headers` | All the responses, in the order of the input |
| `http.fetchStream(requests)` | The same as `fetchAll` | Each response [as soon as it completes](#handling-each-response-as-it-arrives) |

You `await` the first two. Their options dict has one key, `limit`, which caps
how many requests run at once; `0`, or leaving it out, means no cap.

```gb
let pages = await http.getAll(["https://example.com/page/1", "https://example.com/page/2", "https://example.com/page/3"], {"limit": 4});
```

When the requests differ, build each one, give it a name, and send them together:

```gb
let createUser = http.request(usersUrl)
    .withMethod("POST")
    .withBearer(token)
    .withJson({"name": "ada"});
let listTeams = http.request(teamsUrl).withBearer(token);

let responses = await http.fetchAll([createUser, listTeams]);
```

A [client](#client-configuration) has the same `fetchAll` and `fetchStream`, which
reuse its connections.

### Reading the results

Every entry is a `Response`, and a failed request never makes the batch throw, so
you do not lose the others. Check `isError()` first. There are three cases:

| Case | `isError()` | `ok()` | Also |
|---|---|---|---|
| The request succeeded (2xx) | `false` | `true` | |
| The server answered with an error such as `404` or `500` | `false` | `false` | See `status()`, `isClientError()` or `isServerError()` |
| No answer: DNS failed, the connection was refused, or time ran out | `true` | `false` | `error()` is the message, `null` in the other cases; `status()` is `0` |

<!-- doctest:run -->
```gb
import http;
import io;

let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    return req.path == "/ok" ? http.response("fine") : http.response("no", 404);
});
string base = "http://" + http.serverAddr(server);

let responses = await http.getAll([base + "/ok", base + "/gone", "http://127.0.0.1:1/"]);
for (r in responses) {
    if (r.isError()) {
        io.println("no answer");   # r.error() says why
    } else if (r.ok()) {
        io.println(r.text());
    } else {
        io.println("server returned status ${r.status()}");
    }
}
http.close(server);
```

```text
fine
server returned status 404
no answer
```

### Handling each response as it arrives

`http.fetchStream(requests)` hands you each `Response` as soon as it completes,
instead of waiting for the whole batch:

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

Responses come in the order they finish, not the order of the input. Each carries
`response["index"]`, its position in the input list, and `response["url"]`.
Failed requests follow the same `isError()` rules as `fetchAll`. It returns a
`FetchStream`:

| Method | Description |
|--------|-------------|
| `next()` | Blocks for the next completed `Response`, or returns `null` once every one has been read. |
| `nextAsync()` | Awaitable form of `next()`. |
| `remaining()` | How many responses have not been read yet. |
| `done()` | `true` once every response has been read. |

## Client configuration

When you call the same service often, create one client and keep it. It holds the
settings the requests share, and reuses open connections:

```gb
let api = http.newClient({
    "baseUrl": "https://api.example.com",
    "headers": {"Authorization": "Bearer " + token},
    "timeoutMs": 10000,
});
let me = api.get("/me");
```

The rest of this section covers common needs. Every option is listed under
[Client options](#client-options) and
[Options for `Client.request`](#options-for-clientrequest).

### Cookie jars

A cookie jar keeps the cookies a server sets and sends them back on later
requests to matching hosts. Use one for any client that keeps a session, such as
a login, CSRF tokens or a basket stored on the server:

<!-- doctest:run -->
```gb
import http;
import io;

let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    if (req.path == "/login") {
        return http.response("welcome").withHeader("Set-Cookie", "user=ada; Path=/");
    }
    return http.response("you are " + (req.cookie("user") ?? "nobody"));
});
string base = "http://" + http.serverAddr(server);

let jar = http.newCookieJar();
let session = http.newClient({"cookieJar": jar, "baseUrl": base});
io.println(session.get("/me").text());
session.post("/login", "name=ada");
io.println(session.get("/me").text());

for (c in jar.cookies(base)) {
    io.println(c["name"] + "=" + c["value"]);
}
http.close(server);
```

```text
you are nobody
you are ada
user=ada
```

| Method | Does |
|---|---|
| `jar.cookies(url)` | Returns the cookies that a request to `url` would send, as a `list<dict>` with `name`, `value`, `domain`, `path`, `secure` and `httpOnly`. `domain` is empty for a cookie that goes only to the exact host that set it |
| `jar.setCookies(url, list)` | Adds cookies from a list of such dicts, for example to reuse a session after a restart. Expiry times are not saved, so restored cookies last until the jar is cleared |
| `jar.clear()` | Empties the jar, for every client that uses it |
| `jar.receiveCookies(url, headers)` | Takes in the `Set-Cookie` headers of a response that did not come from a network client, such as one from an in-process adapter |

`receiveCookies` applies the expiry, deletion, domain, path and Secure rules:

<!-- doctest:run -->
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

Header names are case-insensitive, and `Set-Cookie` may be a string or a list of
strings. Pass an absolute HTTP(S) response URL so that cookies get the correct
scope. Invalid cookie lines are ignored, as in the network client; arguments of
the wrong shape and relative URLs throw.

### Retries

`Client.request` can try again when a server is briefly unavailable. `retries` is
the total number of attempts, including the first:

<!-- doctest:run -->
```gb
import http;
import io;

int calls = 0;
let server = http.listen("127.0.0.1:0", func(http.Request req): http.Response {
    calls++;
    return calls < 3 ? http.response("busy", 503) : http.response("answered on call ${calls}");
}, {"shareHandler": true});

let client = http.newClient({"timeoutMs": 5000});
let resp = client.request({
    "url": "http://" + http.serverAddr(server),
    "retries": 5,
    "retryBackoffMs": 10,
});
io.println(resp.text());
http.close(server);
```

```text
answered on call 3
```

By default the statuses `502`, `503`, `504` and `429` cause a retry; change them
with `retryStatuses`. The wait doubles after each attempt, with a random
reduction (full jitter) so that many clients do not all return at once.

Network errors are always retried up to `retries`. After the last attempt you get
its result, as if there had been only one: the last response, whatever its status,
or the network error raised as an `IOError`.

### Proxies and connection control

Most production workloads benefit from a small pool of idle connections, and some
must go through a proxy:

```gb
let client = http.newClient({
    "baseUrl": "https://internal.example.com",
    "proxy": "http://proxy.example.com:3128",
    "keepAlive": true,
    "maxIdleConns": 32,
    "timeoutMs": 10000,
});
```

Without `proxy`, every client, and the module-level calls such as `http.get`, use
the `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` environment variables when they are
set. Requests to `localhost` and loopback addresses never use them. The variables
are read once, when the program first sends a request.

A client that must not go through a proxy set in its environment, such as one that
calls an internal service directly, turns them off:

```gb
let direct = http.newClient({"proxyFromEnv": false});
```

### Addresses that come from users

If your program fetches an address someone else chose, that address could point at
your own internal services. `blockPrivateNetworks: true` refuses to connect to
loopback, private, link-local, shared, multicast and unspecified addresses:

```gb
let safe = http.newClient({"blockPrivateNetworks": true});
```

- **When it checks.** The check runs on the address each connection actually
  dials, after name resolution, so it also covers redirects.
- **Through a proxy.** The client resolves the target host and refuses a
  non-public address before sending the request; the proxy may itself be on a
  private address. The proxy resolves the name again, so the check does not cover
  a name that changes address between the two lookups.
- **Calls that accept it.** `http.newClient`, and per call
  `http.requestWithOptions` (and so `async.http.requestWithOptions`),
  `http.requestStream` and the options dict of `http.get`, `http.post`,
  `http.postJson` and `http.request(method, url, body, headers, options)`.
- **Calls that do not.** Other network calls connect to any address they are
  given: the request builder, `http.fetchAll`, `http.getAll`, `http.fetchStream`,
  the other `async.http` functions, `websocket.connect`, `sockets`, `ssh`, `smtp`
  and `mailer`, `redis`, the `messaging` brokers, the `llm` providers, the `mcp`
  HTTP transport, and the metrics, tracing and syslog exporters. For an address
  from a user, use one of the calls that accept it.

### Client options

`http.newClient(opts)` accepts:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `baseUrl` | string | none | Prefix for relative URLs passed to `client.get(...)` and the rest |
| `headers` | dict<string, string> / Headers | empty | Default headers added to every request |
| `timeoutMs` | int | `30000` | Deadline for the entire request; `0` for none |
| `connectTimeoutMs` | int | `0` (off) | Limit on DNS + connect + TLS handshake; raises `TimeoutError` |
| `readTimeoutMs` | int | `0` (off) | Limit on waiting for response headers and on each wait for body data; raises `TimeoutError` |
| `maxResponseBytes` | int | `67108864` | Largest response body accepted; larger raises `IOError`. `0` for no limit |
| `followRedirects` | bool | `true` | Follow redirects; `false` returns the first redirect response |
| `cookieJar` | CookieJar or `true` | none | Keep cookies between requests. Pass an `http.newCookieJar()` to inspect or share it, or `true` for a fresh jar |
| `keepAlive` | bool | `true` | Reuse the underlying TCP/TLS connection. `false` opens a new connection per request (debugging only) |
| `maxIdleConns` | int | Go default | Size of the idle-connection pool (per host and total) |
| `proxy` | string | none | Send all requests through this HTTP/HTTPS proxy URL |
| `proxyFromEnv` | bool | `true` | Use the `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY` environment variables. `false` sends requests directly whatever the environment says; `proxy` overrides both |
| `tls` | dict | none | [TLS settings](14c-http-server.md#tls-https): `verify`, `caCerts`, `caCertsOnly`, `clientCert`, `clientKey`, `serverName`, `minVersion`. A `serverName` here applies to every request the client makes, including redirects to other hosts |
| `blockPrivateNetworks` | bool | `false` | Refuse [non-public addresses](#addresses-that-come-from-users) |

### Options for `Client.request`

`Client.request(opts)` takes the usual `method`, `url`, `body` and `headers`, and:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `timeoutMs`, `connectTimeoutMs`, `readTimeoutMs`, `maxResponseBytes` | int | client default | Override the client's limits for this call; `0` turns one off |
| `followRedirects` | bool | client default | Overrides redirect handling for this call |
| `retries` | int | `1` (no retry) | Total attempts including the first |
| `retryBackoffMs` | int | `100` | Base wait before attempt 2; doubled each retry, with full jitter |
| `retryBackoffMaxMs` | int | `5000` | Upper bound on a single wait |
| `retryStatuses` | list<int> | `[502, 503, 504, 429]` | Status codes that trigger a retry |

Every attempt sends the whole body. A request whose body is a
[stream that can only be read once](#request-bodies) gets one attempt, whatever
`retries` says.

`Client.requestAsync` takes no `maxResponseBytes` or retry keys.

### Rejected options and values

A misspelled option fails instead of being ignored. Every HTTP request function,
`http.newClient` and the `Client` methods raise `ValueError` naming the function
and the key:

```text
http.get: unknown option "blockPrivateNetwork"
```

The same check applies to the options dict of `fetchAll`, `getAll` and
`Client.fetchAll`, and to each request dict given to `fetchAll`, `fetchStream`,
`Client.fetchAll` and `Client.fetchStream`. A missing `url` raises
`RuntimeError`. These also raise `ValueError`:

- **Wrong type.** A value of the wrong type in an options dict or a `tls` dict,
  such as `blockPrivateNetworks: "true"` or `url: 5`, and options that are not a
  dict.
- **Negative numbers.** A negative int option in the two tables above, a negative
  `timeoutMs` in `Client.requestAsync`, `http.requestWithOptions` and
  `http.requestStream`, or a negative `limit` in `fetchAll`, `getAll` and
  `Client.fetchAll`. Use `0` where the table lists it to turn a limit off.
- **Timeout setters.** A negative or non-int value for `Client.setTimeout` and
  the request builder's `timeout` and `withTimeout`.
- **Requests.** A URL, method, body, header name or header value of the wrong
  type, in the request functions, `Client`, the request builder, `http.Headers`,
  cookie jars, request and response accessors and `web` routing.
- **Servers.** An address that is not a string or a handler that is not a
  function, in `http.serve`, `http.listen`, `http.stream` and
  `websocket.upgrade`.

## Client-side response streaming (1.24.0)

Some responses stay open and send data a little at a time: server-sent events,
long-polling feeds, chunked logs and the output of language models.
`http.requestStream(options)` takes the same request as `requestWithOptions`, but
returns a `StreamResponse` that you read as the data arrives.

<!-- doctest:run -->
```gb
import http;
import io;
import web.sse as sse;

let server = http.listen("127.0.0.1:0", func(http.Request req): any {
    return sse.streaming(func(sse.EventStream out): void {
        for (n in 1..3) {
            out.write(sse.event("tick", "count ${n}", {}));
            out.flush();
        }
        out.close();
    });
});

let stream = http.requestStream({"url": "http://" + http.serverAddr(server)});
let ev = stream.nextEvent();
while (ev != null) {
    io.println("${ev["event"]}: ${ev["data"]}");
    ev = stream.nextEvent();
}
http.close(server);
```

```text
tick: count 1
tick: count 2
tick: count 3
```

For a plain text stream, read lines instead. Check the status first, and close the
stream if you stop early:

```gb
let stream = http.requestStream({"url": "https://example.com/build/42/log"});
if (stream.status() != 200) {
    stream.close();
    throw RuntimeError("stream failed: ${stream.status()}");
}
let line = stream.read();
while (line != null) {
    io.println(line);
    line = stream.read();
}
stream.close();
```

| Method | Description |
|--------|-------------|
| `read()` | The next line of the body (trailing newline stripped), or `null` at end of stream. Decoded like `text()` on a `Response`. |
| `nextEvent()` | The next server-sent event as `{event, data, id}`, or `null` at end of stream. |
| `nextAwsEvent()` | The next AWS event-stream message as `{headers, payload}`, or `null` at end of stream. |
| `status()` | The HTTP status code. |
| `headers()` | The response headers as a dict; see [Repeated headers](#repeated-headers). |
| `headerValues(name)` | Every value of the named header as a `list<string>`. |
| `done()` | `true` once the stream has been fully read or closed. |
| `close()` | Closes the underlying connection (call it when you stop early). |

### Stream limits

The 64 MiB response cap does not apply, and the default 30 second timeout covers
only connecting and receiving the response headers, so a stream can stay open.
Set `readTimeoutMs` to make `read()` raise `TimeoutError` when the server goes
quiet for longer than that. Two more options belong to `requestStream` alone:

| Option | Default | Description |
|--------|---------|-------------|
| `idleTimeoutMs` | `300000` | A read that receives no body data for this long raises `TimeoutError`. `readTimeoutMs` applies instead when it is smaller. `0` disables it. |
| `maxEventBytes` | `8388608` (8 MiB) | `nextEvent()` raises `IOError` and closes the stream when one event's data exceeds this many bytes. `0` disables it. |

A line longer than 1 MiB (1048576 bytes) raises `IOError` and closes the stream.

Each stream is read independently, so one waiting on a slow server does not hold
up others. `close()` may be called from another task; a `read()` blocked on that
stream then raises `IOError`.

### How events are read

`nextEvent()` reads the `text/event-stream` format. `event` defaults to
`"message"`, several `data` lines are joined with newlines, comment lines
(starting with `:`) are skipped, and `id` keeps the last ID the server sent. A
final event without its closing blank line is still returned. `read()` and
`nextEvent()` consume the same body, so you can read a few raw lines first.

`nextAwsEvent()` decodes AWS's binary event-stream framing, used by streaming AWS
APIs such as Bedrock's `InvokeModelWithResponseStream`. `headers` is a dict of the
message headers (strings, bools, ints, bytes, timestamps as epoch milliseconds
and UUIDs as strings) and `payload` is `bytes`. Both checksums are verified; a
corrupt or truncated message raises a `RuntimeError` naming the problem and closes
the stream.
