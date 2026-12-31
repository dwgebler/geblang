# Web modules

These modules are the parts of a web application: routing, sessions, forms,
validation and so on. You can use each one alone. For how they fit together, with
a running server, read [Web development](../11-web-development.md) first.

| You want to | Use |
|---|---|
| Send each address to a function | `web.router`: route groups, middleware, decorator routes and dispatch. The native [`web`](#native-web) module is a smaller router underneath. |
| Read a request, or send JSON, HTML, a cookie or a redirect | [`web.http`](#routing-and-http-helpers) |
| Run code before or after every request | [Middleware contracts](#middleware-contracts) |
| Add CORS, security headers, request IDs or an access log | [`web.middleware`](#middleware) |
| Check submitted JSON or form data | [`web.validation`](#validation) |
| Show a form again with its errors | [`web.forms`](#forms): binding, field errors, CSRF and flash redirects |
| Remember a visitor between requests | `web.session`: [signed cookie, encrypted cookie, Redis, file, database and memory stores](#sessions-auth-cache), and flash messages |
| Log users in, and check roles and permissions | [`web.auth`](#sessions-auth-cache), which also has CSRF helpers |
| Keep results for later requests | [`web.cache`](#cache-webcache): Redis, file and database stores |
| Send updates to the browser | [`web.sse`](#server-sent-events) |
| Exchange messages both ways | [`web.websocket`](#websockets) |
| Test routes without a server | [`web.testing`](#route-testing) |

The short examples on this page assume this setup, which creates a router but does
not start a server:

```gb
import web.http as wh;
import web.router as router;

let app = router.newRouter();
```

## Native `web`

- `new()`
- `route(app, method, path, handler)`, `get`, `post`
- `before(app, middleware)`, `use(app, middleware)`, `after(app, middleware)`
- `handle(app, request)`: takes an `http.Request` and returns an
  `http.Response`, or takes a request `dict` and returns a response `dict`
- `withHeader(response, name, value)`
- `parseMultipart(request)`
- `serveFileMarker(descriptor)`, `serveFilePath(marker)`: the low-level file
  markers behind [`web.http.serveFile`](#serving-files). `serveFileMarker`
  wraps a file descriptor dict in a value the HTTP writer recognises and a
  request body cannot forge; `serveFilePath` reads its path back, or returns
  `""` for any other value. Use `serveFile` instead in applications.
- `headerPolicy(app, policy)`: response headers `handle` adds; see
  [Header policy](#header-policy).

### Header policy

`web.headerPolicy(app, policy)` sets headers that `web.handle` adds to every
response it returns: handler results, `before` short-circuits, 404 and 405
answers, files and streams. It runs after all `after` middleware and adds only
the names the response does not already carry, matching names
case-insensitively, so a handler or middleware value is kept. The response
keeps its own keys and header order; added headers follow the existing ones.

```gb
import web;

let app = web.new();
web.headerPolicy(app, {
    "default": {
        "X-Frame-Options": "DENY",
        "Content-Security-Policy": "script-src 'self' 'nonce-{nonce}'",
        "Strict-Transport-Security": {"value": "max-age=31536000", "httpsOnly": true},
    },
    "routes": {
        "/embed": {"X-Frame-Options": null},
        "/admin": {"Referrer-Policy": "no-referrer"},
        "GET /reports/:id": {"Content-Security-Policy": "default-src 'self'"},
    },
});
```

- `default` maps header names to values. A value is text, or
  `{"value": text, "httpsOnly": true}` for a header sent only when the
  request's `scheme` is `https`.
- `routes` maps path prefixes (`"/admin"`) and routes (`"GET /reports/:id"`,
  the method and the path as registered) to header sets merged over
  `default`: a name replaces the default's value and `null` removes it. A
  route entry applies when the router matched that route and wins over every
  prefix; otherwise the longest prefix that matches whole path segments wins
  (`/admin` matches `/admin` and `/admin/users`, not `/administrators`).
- `{nonce}` in a value becomes a fresh nonce for each request whose header set
  uses it. The nonce is stored on the request dict as `_cspNonce` before the
  `before` middleware runs (before the handler, for a route entry), so
  templates can put it on inline scripts.
- A `before` middleware that sets the request dict's `_headerPolicy` to
  `false` turns the policy off for that request.
- The policy is read and validated when it is set: unknown keys, invalid
  header names, values that are not text or contain CR, LF or NUL, and route
  keys that are neither a `/` prefix nor `METHOD /path` throw `ValueError`.
  Later changes to the dict have no effect; calling `headerPolicy` again
  replaces the policy.

`web.parseMultipart(request)` decodes a `multipart/form-data` request body.
The request dict needs a `headers` entry whose `Content-Type` carries the
boundary, and a `body` (string or bytes). It returns a dict with:

- `fields`: `dict<string, string>`, the text fields.
- `files`: `dict<string, dict>`, the files.
- `fieldValues` and `fileValues`: the same, with a list for each name. A name sent
  more than once, such as a multiple select or `<input type="file" multiple>`,
  has every value in the order sent; `fields` and `files` hold only the last.

Each file entry is `{"filename", "contentType", "bytes"}`. `filename` is the
client's name, with RFC 2047 encoded words (`=?UTF-8?Q?caf=C3=A9.txt?=`)
decoded, then without any directory part (`..\x.txt` gives `x.txt`; `..`
gives an empty name) and without control characters (C0, DEL, C1) or the bidi
override and isolate characters U+202A to U+202E and U+2066 to U+2069; it is
still untrusted text. A body that is not
multipart, a missing boundary, or a file name in a charset that cannot be
decoded throws, so a handler can catch it and
answer `400`:

Handler fragment: supply the incoming `request` dictionary with its multipart
`Content-Type` header and body. This example expects a `title` field and a
`document` upload.

```gb
import io;
import web;

let form = web.parseMultipart(request);
let title = form["fields"]["title"];
let upload = form["files"]["document"];
io.println("${upload["filename"]} (${upload["contentType"]})");
let content = upload["bytes"];
```

`web.http.Request.form()` and `formValue(name)` return the text fields of a
`multipart/form-data` body as they do for an urlencoded form, so
`web.auth.verifyCsrf` reads a `_csrf` field from an upload form. Files are
not included; read them with `parseMultipart`.

## Routing And HTTP Helpers

Route paths are segments separated by `/`; a segment starting with `:` is a
parameter that matches any single segment and is available in
`request["params"]`. A request path matches a route with the same number of
segments, ignoring a trailing slash (`/users/7/` matches `/users/:id`).
The request keeps its `path` unchanged, so middleware can still tell `/docs` from
`/docs/` (for example, to redirect to the slashed form). The router also adds
`routePath`, the path it matches on (`/admin/` and `/admin//` give `/admin`;
`/` stays `/`). Write path guards against `routePath`, so `/admin/` cannot slip
past a check for `/admin`. It is `request["routePath"]` in a dict middleware,
`req.routePath` on an `http.Request`, and `routePath()` on a `web.http`
`Request` or `Context`. The query string is not changed. `rawPath()` on a
`web.http` `Request` or `Context` returns the path as the client sent it, still
percent-encoded, or `path()` for a request built by hand without one; see
[Server request and response objects](14c-http-server.md#server-request-and-response-objects).

`query()` on a `web.http` `Request` or `Context` returns the decoded query
values as a dict, and `queryParam(name)` one of them or `""`. A request from a
server, one built with `web.http.request` and one sent by `web.testing` give the
same values, by the rules of `http.Request.query(name)`: a key that appears
twice keeps its first value, a key without `=` has the value `""`, and a pair
that cannot be decoded is left out.

`form()` returns the fields of a submitted form, and `formValue(name)` one of
them or `""`. A field sent twice keeps its last value, so a checkbox can follow
a hidden field that holds its default. A field that cannot be decoded is left
out, and `validateForm` then reports it as missing if it is required.

When several routes match, the most specific one wins, whatever order they
were registered in: at the first segment where two routes differ, a fixed
segment beats a parameter. So `/users/me` is chosen over `/users/:id` for
`/users/me`, and `/a/b/:y` over `/a/:x/c` for `/a/b/c`. Routes that are
equally specific keep their registration order.

A path that matches routes only for other methods answers `405 Method Not
Allowed` with an `Allow` header listing them (`Allow: DELETE, GET`); a path
no route matches answers `404`.

```gb
import http;
import web.http as wh;
import web.router as router;

let app = router.newRouter();

router.get(app, "/hello/:name", func(dict<string, any> request): dict<string, any> {
    let ctx = wh.context(request);
    return wh.jsonStatus({"hello": ctx.param("name")}, 200);
});

http.serve(
    "127.0.0.1:8080",
    func(http.Request request): http.Response { return router.handle(app, request); }
);
```

Use `web.http` for request builders and response helpers such as `request`,
`requestWithBody`, `context`, `jsonResponse`, `jsonStatus`, `jsonCreated`,
`jsonError`, `html`, `render`, `redirect`, `serveFile`, `normalize`,
`statusCode`, `body`, `header`, `withHeader`, `withCookieOptions`, and
`deleteCookie`. These shortcuts return response dicts:

| Function | Response |
|----------|----------|
| `noContent()` | `204 No Content` with an empty body. |
| `badRequest(body)` | `400` with `body`. |
| `unauthorized(body)` | `401` with `body`. |
| `forbidden(body)` | `403` with `body`. |
| `notFound(body)` | `404` with `body`. |
| `redirectStatus(location, status)` | A redirect with an explicit status, such as `301` or `307`; `redirect` uses `302`. |
| `withCookie(response, name, value)` | `response` plus a `Set-Cookie` header with `SameSite=Lax`; use `withCookieOptions` for other attributes. |
| `hasHeader(response, name)` | `true` when the response has the header; names match case-insensitively. |
| `headerValues(response, name)` | Every value of the header as a `list<string>`, such as each `Set-Cookie` line. |
| `validateForm(request, rules)` | Validates the request's form body against schema rules; see [Validation](#validation). |

### Cookies and repeated headers

Each cookie set on a response goes out as its own `Set-Cookie` line.
`withCookie`, `withCookieOptions`, `deleteCookie`, the `Response` wrapper's
`cookie` / `cookieOptions`, and `withHeader(response, "Set-Cookie", value)`
all add a cookie and keep the ones already set; setting a cookie name again
replaces only that cookie. In the response dict, `Set-Cookie` is a string while
there is one cookie and a `list<string>` once there are several, the same
shape any header dict uses for a repeated header. `header(response, name)` and
the wrappers' `header` / `headerValue` return the first value;
`headerValues(name)` returns them all:

```gb
import io;
import web.http as wh;

let r = wh.Response(200, "").cookie("a", "1").cookie("b", "2").cookie("a", "3");
io.println(r.headers());                    # {"Set-Cookie": ["b=2; SameSite=Lax", "a=3; SameSite=Lax"]}
io.println(r.headerValues("set-cookie"));   # ["b=2; SameSite=Lax", "a=3; SameSite=Lax"]
```

Cookie names must be RFC 6265 tokens, and a value must not contain `;`, `,`,
whitespace, `"`, `\` or control characters; the `path`, `domain` and `sameSite`
options must not contain `;` or control characters, and `maxAge` must be an
integer. Anything else raises `ValueError` rather than letting a value inject
cookie attributes, so encode arbitrary values yourself (for example with
`url.encode` or base64). Every cookie gets `SameSite=Lax` unless the options set
`sameSite`.

The `Request` and `Context` wrappers also have `headerValues(name)`, and
`cookies()` reads every `Cookie` header the request carries. Cookie pairs,
query parameters and form fields are split on the first `=` only, and the query
starts at the first `?`, so a value such as `t=abc==` or `q=a?b` is kept whole.
When a cookie name repeats, `cookies()` and `cookie(name)` keep the first
value. Browsers send the most specific cookie first, so a cookie set for a
broader domain or path cannot replace the host's own session or CSRF cookie.

`web.router.fromApp(app)` wraps an existing native `web.new()` app as a router,
so routes registered either way share one app.

### Serving files

`web.http.serveFile(path, opts?)` returns a response that streams a file
straight from disk. The file is not read into memory; the server sets
`Content-Length` and answers conditional and partial requests with the same
semantics a static file server would:

- `HEAD` returns the headers with an empty body.
- A `Range` request returns `206 Partial Content` with a `Content-Range`.
- A matching `If-None-Match` returns `304`. The server derives a default `ETag`
  from the file size and modification time when you set none, so conditional
  caching works out of the box; an `ETag` you set yourself is preserved.
- An `If-Modified-Since` at or after the file's modification time returns `304`.
- A missing or unreadable file returns `404` (the path is never disclosed).

```gb
router.get(app, "/downloads/:name", func(dict<string, any> request): dict<string, any> {
    let name = ((request["params"] as dict<string, any>)["name"]) as string;
    return wh.serveFile("./downloads/" + name, {
        "root": "./downloads",
        "contentType": "application/pdf",
    });
});
```

Options (all optional): `contentType` sets the type, `name` sets the download
name (defaults to the base name), `headers` adds extra response headers,
`status` sets the base status, and `root` confines the file to a directory.
With `root`, the file is served only when its real location, after following
symbolic links (and junctions on Windows), lies inside `root`; otherwise the
response is `404`. The check is made when the request is served, and anyone
who can write inside `root` is trusted. Without `root`, path safety is the
caller's responsibility.
When no `contentType` is given, the type comes from the file extension, and a
file with an unknown extension is sent as `application/octet-stream`. The file marker `serveFile` returns is an opaque native value, so a
handler that echoes a parsed request body cannot forge a file response.

`Request`, `Response`, and `Context` are object wrappers over the same
dictionaries used by the native router. They are conveniences, not a separate
HTTP representation:

```gb
router.get(app, "/users/:id", func(dict<string, any> request): dict<string, any> {
    let req = wh.requestObject(request);
    return wh.responseObject(200, {"id": req.param("id")})
        .header("X-Route", "users.show")
        .toDict();
});
```

Response inspection helpers keep middleware readable:

```gb
router.use(app, func(dict<string, any> request, dict<string, any> response): dict<string, any> {
    if (wh.statusCode(response) >= 500) {
        return wh.withHeader(response, "X-Error", "server");
    }
    return response;
});
```

## Middleware Contracts

The router supports three middleware shapes:

- `router.before(app, middleware)`: middleware receives `(request)` and returns
  `null` to continue or a response-compatible value to stop dispatch.
- `router.use(app, middleware)`: middleware receives `(request, response)` and
  returns the transformed response.
- `router.after(app, middleware)`: alias for response middleware, useful when
  the application wants the intent to read as an after hook.

Response middleware runs on every response: a matched route's, a response
returned by `before` middleware, and the `404` for a path no route matches, so
headers such as security or CORS headers apply to missing pages too, and a
response middleware can replace the `404` with a custom page.

Route handlers receive `(request)` and may return a response dictionary, a
string, or `null`. `web.http.normalize(value)` applies the same normalization
rules used by the router: dictionaries pass through, strings become `200`
responses, and `null` becomes `204`.

### Rich `Request` / `Response` parameters

A handler or middleware can receive the rich `Request` object (the same one
`http.serve` builds, with `scheme()`, `host()`, `clientIp()`, `header()`,
`cookie()`, typed `query*` getters, `routeParam()` / `routeParams()`,
`isMethod`, `text`, `json`) simply by declaring its parameter type as `http.Request`
instead of `dict<string, any>`. An after-middleware whose second parameter is
typed `http.Response` receives a rich `Response` (status predicates, `header()`,
immutable `withStatus`/`withHeader`/`withBody`). Either form may return a
`Response`; the router serializes it.

```gb
router.get(app, "/users/:id", func(http.Request req): http.Response {
    string id = req.routeParam("id") as string;
    return http.jsonResponse({"id": id, "ua": req.header("User-Agent")});
});

router.after(
    app,
    func(http.Request req, http.Response resp): http.Response {
        return resp.withHeader("X-Path", req.path);
    }
);
```

This is opt-in by parameter type: handlers and middleware typed
`dict<string, any>` keep receiving and returning dictionaries unchanged.
Matched path parameters are read by name with `req.routeParam("id")` (null when
absent) or all at once with `req.routeParams()`; the `dict<string, any>` form
reads the same values from the request `params` field.

## Validation

`web.validation` builds on `schema.validate` and keeps handler code focused on
request input rather than parsing details:

Fragment: prepend the shared router setup at the start of this page.

```gb
import web.validation as validation;

let userRules = validation.object(
    {
        "name": validation.stringField(),
        "age": validation.numberField(),
    },
    ["name"]
);

router.post(app, "/users", func(dict<string, any> request): dict<string, any> {
    let result = validation.json(request, userRules);
    if (!validation.isValid(result)) {
        return validation.errorResponse(result);
    }
    let data = validation.data(result);
    return wh.jsonCreated({"name": data["name"]});
});
```

Use `validation.json(request, rules)` for JSON APIs,
`validation.form(request, rules)` for form posts, and
`validation.validate(data, rules)` for already parsed dictionaries. The helper
rule builders cover common cases: `object`, `stringField`, `intField`,
`numberField`, `boolField`, `arrayOf`, and `enumOf`. `errorResponse(result)`
answers `422 Unprocessable Entity`; `errorResponseStatus(result,
status)` builds the same JSON error body with a status you choose.

## Forms

`web.forms` is for server-rendered forms. It binds URL-encoded form data,
validates with `web.validation`, exposes field-level errors, and provides
flash-friendly redirects:

Fragment: prepend the shared router setup, import `web.session as session`,
and create `sessionStore` with `session.fileSessionStore("/tmp/app-sessions",
3600)`.

```gb
import web.forms as forms;
import web.validation as validation;

let rules = validation.object({"name": validation.stringField()}, ["name"]);

router.post(app, "/settings", func(dict<string, any> request): dict<string, any> {
    let result = forms.validate(request, rules);
    if (!forms.isValid(result)) {
        return wh.htmlStatus(forms.firstFieldError(result, "name"), 422);
    }
    return forms.redirectSuccess(sessionStore, request, "/settings", "Saved", {});
});
```

Use `forms.bind(request)` to read form data without validation,
`forms.fieldErrors(result, field)` for all field errors,
`forms.hasFieldError(result, field)` to test for any, and
`forms.withCsrf`/`forms.verifyCsrf`/`forms.csrfField` for CSRF workflows.

Redirect helpers save a flash message to the session store and redirect:

| Function | Flash category |
|----------|----------------|
| `redirectSuccess(sessionStore, request, location, message, options)` | `"success"` |
| `redirectError(sessionStore, request, location, message, options)` | `"error"` |
| `redirectWithFlash(sessionStore, request, location, category, message, options)` | `category` |

## Middleware

`web.middleware` contains reusable response middleware:

Fragment: prepend the shared router setup at the start of this page. Register
the handler or middleware before serving the router.

```gb
import log;
import web.middleware as middleware;

router.use(app, middleware.securityHeaders());
router.use(app, middleware.requestId());
router.use(app, middleware.cors("https://example.com", "GET, POST", "Content-Type, Authorization"));
router.use(app, middleware.accessLog(log.stdout()));
```

- `securityHeaders()` adds `X-Content-Type-Options`, `X-Frame-Options`, and
  `Referrer-Policy`.
- `headers(values)` adds custom static headers.
- `requestId()` propagates or creates `X-Request-ID`; `requestIdHeader(name)`
  uses a custom header name.
- `cors(origin, methods, headers, maxAge = 0)` adds CORS response headers and
  answers a preflight (an `OPTIONS` request with
  `Access-Control-Request-Method`) with `204 No Content` and the CORS headers,
  so no `OPTIONS` route is needed. A positive `maxAge` adds
  `Access-Control-Max-Age` to the preflight answer.
  `corsCredentials(origin, methods, headers, maxAge = 0)` also sends
  `Access-Control-Allow-Credentials: true`; it raises `ValueError` for origin
  `"*"`, which browsers reject for credentialed requests.
- `accessLog(logger)` logs method, path, and status through the `log` module.

## Server-Sent Events

`web.sse` formats SSE frames and response dictionaries:

Fragment: prepend the shared router setup at the start of this page. Register
the handler or middleware before serving the router.

```gb
import web.sse as sse;

router.get(app, "/events", func(dict<string, any> request): dict<string, any> {
    return sse.response([
        sse.comment("ready"),
        sse.named("ping", "ok"),
        sse.event("user.created", "{\"id\":42}", {"id": "42"}),
        sse.retry(5000),
    ]);
});
```

- `data(body)` formats a data-only frame.
- `named(name, body)` formats an event with an `event:` name.
- `event(name, body, options)` supports `id` and `retry` fields.
- `comment(text)` and `retry(milliseconds)` format utility frames.

A browser ends an SSE field at CRLF, CR or LF, so the formatters never let a
value add its own fields: every line break in a `data` body (any of the three
forms) starts a new `data:` line, and every line of a comment starts a new
`:` comment line. An event name or `id` cannot span lines, so one containing
CR or LF throws `ValueError` instead of being written.
- `response(frames)` and `responseText(body)` create finite
  `text/event-stream` responses with no-cache headers.
- `streaming(handler)` creates a long-lived streaming response. The handler
  receives an `EventStream`.
- `write(stream, frame)`, `flush(stream)`, and `close(stream)` control a live
  stream. `EventStream` also has `write`, `flush`, and `close` methods.

Example:

```gb
router.get(app, "/live", func(dict<string, any> request): dict<string, any> {
    return sse.streaming(func(sse.EventStream stream): void {
        stream.write(sse.comment("connected"));
        stream.flush();
    });
});
```

## WebSockets

`web.websocket` wraps the native `websocket` module for applications built on
`web.router`. Use `upgrade(handler)` in a route to accept a WebSocket
connection. The handler receives a `Connection` and can exchange text,
bytes, or JSON messages:

Fragment: prepend the shared router setup at the start of this page. Register
the handler or middleware before serving the router.

```gb
import web.websocket as ws;

router.get(app, "/ws", func(dict<string, any> request): dict<string, any> {
    return ws.upgrade(func(ws.Connection conn): void {
        let message = conn.readJson();
        conn.sendJson({"echo": message["text"]});
        conn.close();
    });
});
```

Client helpers use the same module:

```gb
let conn = ws.connect("ws://127.0.0.1:8080/ws");
conn.sendText("hello");
let reply = conn.readText();
conn.close();
```

Available helpers are `upgrade`, `upgradeWithHeaders`, `connect`,
`connectWithHeaders`, `sendText`, `readText`, `sendJson`, `readJson`,
`sendBytes`, `readBytes`, `close`, and `echoText`. The free functions accept a
`Connection`; the same operations are also available as `Connection` methods.
`connect` and `connectWithHeaders` take an optional last `opts` dict of client
limits (`maxMessageBytes`, `idleTimeoutMs`, `writeTimeoutMs`,
`pingIntervalMs`); see [Client limits](14d-websocket.md#client-limits).

## Sessions, Auth, Cache

```gb
import web.auth as auth;
import web.cache as cache;
import web.http as wh;
import web.session as session;

let sessions = session.fileSessionStore("/tmp/app-sessions", 3600);
let response = auth.login(sessions, wh.text("ok"), {"name": "Ada"}, {"httpOnly": true});
let cacheStore = cache.fileCacheStore("/tmp/app-cache", 3600);
```

Session stores are available for Redis, files, SQL databases, process memory
and encrypted cookies. Each factory (`redisSessionStore`, `fileSessionStore`,
`databaseSessionStore`, `memorySessionStore`, `cookieSessionStore`) and store
class takes a `cookieName` argument, `"geb_sid"` by default, naming the session-id cookie the store reads, writes and clears; the
store exposes it as `store.cookieName`. The file
and Redis stores require the session-id cookie to match the 64-character
lowercase-hex id shape they generate before deriving a filesystem path or Redis
key from it; a cookie that doesn't match is treated as no session rather than
read or deleted. A Redis value that is not a JSON object also reads as no
session.

A session keeps one id until the signed-in identity changes:

- `store.save(response, data, options, request?)` overwrites the record behind
  the session id in place and sets the same id again. The id comes from an
  earlier `save` on the same `response`, otherwise from the `request` cookie.
  A new id is issued only when there is no live record for it: no cookie, an
  unknown id, or an expired session. Other requests that still carry the cookie,
  such as a second tab or a slow background request, keep the session.
  Without `request` there is no id to reuse, so each call starts a new session.
- `store.regenerate(response, data, options, request?)` saves `data` under a
  new id and deletes the records behind the request's id and any id set
  earlier on `response`. The Redis store does this in one atomic script, the
  database store in one transaction, and the file store writes the new file
  before removing the old one.
- `store.clear(response, request)` deletes the record and clears the cookie;
  the next save starts a new id.

Rotate the id whenever the identity changes, so a session id an attacker
planted before sign-in cannot carry over. `auth.login(store, response, user,
options, request?)` calls `regenerate`, and `auth.logout` calls `clear`. For
any other identity change, such as switching accounts or gaining privileges,
call `store.regenerate` yourself or `session.regenerate(store, response, data,
options, request?)`. That function also works with a custom store that has no
`regenerate` method: it calls the store's `clear` (when there is one and a
`request` is given) and then `save`. `session.withFlash` and
`session.clearFlashes` pass their request through to `save`, so they keep the
id.

### The `SessionStore` interface

Every built-in store implements `session.SessionStore`:

| Method | Contract |
|--------|----------|
| `load(request)` | The session data for the request's cookie, or `{}` when there is none, it expired or it cannot be read. |
| `save(response, data, options, request?)` | Store `data`, keeping the request's session id, and set the cookie. |
| `regenerate(response, data, options, request?)` | Store `data` under a new id, delete the previous session and set the cookie. |
| `clear(response, request)` | Delete the session and its cookie. |

Stores also expose their cookie name as a `cookieName` field. A custom store
should declare `implements session.SessionStore` so code that accepts a store
can check it with `instanceof`.

### Memory store

`session.memorySessionStore(ttl = 3600, maxSessions = 10000, cookieName =
"geb_sid", sweepIntervalSeconds = 60)` keeps sessions in the current process.
The records live in a `store.Store`, so concurrent requests share them safely.

- A session expires `ttl` seconds after its last save. Expiry and sweeps are
  timed on the monotonic clock (`time.monotonic()`), so a system clock
  adjustment does not lengthen or shorten a session.
- A save sweeps expired sessions when `sweepIntervalSeconds` has passed since
  the previous sweep. `store.sweep()` sweeps immediately and returns the number
  removed, and `store.size()` counts the held sessions.
- When a new session would exceed `maxSessions`, the oldest session (by
  creation) is evicted first.

The memory store is for development, tests and single-process deployments.
Sessions are lost on restart and are not shared between processes or
instances behind a load balancer; use the Redis or database store there.

### Encrypted cookie store

`session.cookieSessionStore(keys, ttl = 3600, cookieName = "geb_sid", maxBytes
= 4096)` keeps the whole session in the cookie, encrypted and authenticated
with AES-256-GCM through `crypt.aesEncrypt`. No server-side storage is needed.

```gb
import io;
import secrets;
import web.session as session;

let key = secrets.randomBytes(32).toHex();
let sessions = session.cookieSessionStore(key, 3600);
let response = sessions.save({}, {"user": "ada"}, {});
let cookie = (response["headers"]["Set-Cookie"] as string).split(";")[0];
io.println(sessions.load({"headers": {"Cookie": cookie}})["user"]);   # ada
```

- Each key is 32 bytes: a `bytes` value, 64 hex characters or base64 text.
  Generate one with `secrets.randomBytes(32)` and keep it with your other
  secrets.
- `keys` may be a list. The first key encrypts and every key is tried when
  decrypting, so to rotate keys put the new key first and remove the old one
  once cookies written with it have expired (after `ttl` seconds).
- The expiry is inside the encrypted payload, so a cookie kept past it loads as
  `{}` whatever `Max-Age` the browser was given. A cookie that was modified,
  was written under another cookie name, or was encrypted with an unknown key
  also loads as `{}`.
- `save` raises `ValueError` when `name=value` would exceed `maxBytes` (4096 by
  default, the common browser limit). The session is never cut short.
- `regenerate` writes a new cookie with a fresh nonce, and `clear` deletes the
  cookie. A cookie copied before a sign-out or rotation still decrypts until
  its embedded expiry, because the server keeps no record to delete. Keep `ttl`
  short, and use a server-side store when sessions must be revocable.

### Building a store from configuration

`session.storeFromConfig(config)` builds a store from a dictionary with a
`driver` key and that driver's options. `ttl` (default 3600) and `cookieName`
(default `"geb_sid"`) apply to every driver.

| Driver | Options |
|--------|---------|
| `file` | `directory` (required) |
| `memory` | `maxSessions` (10000), `sweepIntervalSeconds` (60) |
| `redis` | `client` (a client object) or `address` (connects with `redis.connect`), `prefix` (`"session:"`); with `address`, `tls` and `timeoutMs` are passed to `redis.connect` |
| `database` | `connection` (a `db.Connection`, required), `table` (`"sessions"`), `install` (`false`; `true` creates the table) |
| `cookie` | `keys` (required), `maxBytes` (4096) |

```gb
let sessions = session.storeFromConfig({"driver": "memory", "ttl": 1800});
```

An unknown driver, an option the driver does not take, a missing required
option or a value of the wrong type raises `ValueError` naming the option.

### Session cookie options

The session cookie defaults to `Path=/`, `Max-Age=<ttl>`, `HttpOnly` and
`SameSite=Lax`, plus `Secure` when the `request` passed in has `scheme` set
to `"https"`. The server sets `scheme` to `"https"` for a TLS connection, or
from `X-Forwarded-Proto` when the peer is a
[trusted proxy](14c-http-server.md#trusted-proxies). This applies to `withSession`
and to every store's `save` and `regenerate`, including through
`session.regenerate`, `withFlash` and `clearFlashes`. A call without a
`request` gets no `Secure` default. Keys in `options` (`path`, `domain`,
`maxAge`, `sameSite`, `secure`, `httpOnly`) override those defaults, so
`"secure": false` turns it off; `options` itself is not modified.

Other session and auth helpers:

| Function | Purpose |
|----------|---------|
| `session.flashes(sessionStore, request)` | The queued flash messages, as a list. |
| `session.clearFlashes(sessionStore, response, request, options)` | Removes the flash messages and saves the session; returns the response. |
| `session.withSession(response, data, secret, options, ttl = 3600, request = {})` | Stores `data` in a signed `geb_session` cookie that expires after `ttl` seconds; the cookie uses the session cookie defaults above. |
| `session.session(request, secret)` | Reads that signed cookie; an expired token, or one without an expiry, reads as `{}`. |
| `session.clearSession(response)` | Clears that signed session cookie. |
| `session.regenerate(sessionStore, response, data, options, request?)` | Saves `data` under a new session id and deletes the previous record. |
| `auth.logout(sessionStore, response, request)` | Deletes the session record and clears its cookie. |
| `auth.csrfToken(secret, ttl = 7200, binding = "")` | A new signed CSRF token that expires after `ttl` seconds, optionally bound to a value such as the session id. |
| `auth.withCsrf(response, secret, options, ttl = 7200, binding = "")` | Sets the `geb_csrf` cookie to a new token; `Max-Age` defaults to `ttl`. |
| `auth.verifyCsrf(request, secret, cookieName = "geb_csrf", binding = "")` | `true` when the cookie token is unexpired, was issued for `binding`, and matches the `X-CSRF-Token` header or `_csrf` form field. |
| `auth.clearCsrf(response)` | Clears the CSRF cookie. |

### Cache: `web.cache`

Import `web.cache` to cache expensive lookups between requests. Three store
implementations share the same interface:

| Constructor | Description |
|-------------|-------------|
| `cache.memoryCacheStore(ttl, capacity = 10000)` | Shared in-process store; LRU capacity, cleared on restart |
| `cache.fileCacheStore(directory, ttl)` | File-backed store; `ttl` is in seconds |
| `cache.redisCacheStore(client, prefix, ttl)` | Redis-backed; `client` from the `redis` module |
| `cache.databaseCacheStore(conn, table, ttl)` | SQL-backed; call `.install()` once to create the table |

`MemoryCacheStore(ttl, capacity = 10000)` holds at most `capacity` entries; a
capacity of zero is unlimited, with expired entries removed every 1024 writes.
A positive capacity evicts the least recently used live entry;
`get` and `has` refresh recency, and expired entries are reclaimed before live
entries are evicted. Negative capacity raises `ValueError`. TTL remains in
seconds, timed on the monotonic clock so a system clock adjustment does not
change it, and JSON snapshots isolate both stored and returned mutable values.
The Redis, file and database stores keep Unix-time expiry, which other
processes can read. The database store's `set` is a single upsert, so
concurrent sets of one key never fail and the last writer wins. `install()` creates
its table on SQLite, PostgreSQL and MySQL; on MySQL the key column is
`VARCHAR(768)`, so cache keys there are limited to 768 characters. The database
session store's `install()` follows the same rule.
The native backing is shared across request snapshots and concurrent operations.
No miss coalescing is performed.

All stores expose `get(name)`, `set(name, value)`, `delete(name)`, and
`has(name)`.

```gb
import web.cache as cache;
import io;

let store = cache.fileCacheStore("/tmp/app-cache", 300);

func expensiveLookup(string key): string {
    if (store.has(key)) {
        return store.get(key) as string;
    }
    let result = "computed:" + key;
    store.set(key, result);
    return result;
}

io.println(expensiveLookup("user:1")); # computed:user:1 (first call)
io.println(expensiveLookup("user:1")); # computed:user:1 (from cache)
```

For Redis or database stores, pass a client handle from the appropriate module:

```gb
import redis;
import web.cache as cache;

let client = redis.connect("127.0.0.1:6379");
let store = cache.redisCacheStore(client, "myapp:", 3600);
```

`web.auth` guard helpers return callable middleware:

```gb
router.before(app, auth.requireAuth(sessions));
router.before(admin, auth.requireRole(sessions, "admin"));
router.before(editor, auth.requirePermission(sessions, "posts.edit"));
router.before(account, auth.requireLogin(sessions, "/login"));
```

`requireAuth` returns a `401` JSON error for anonymous requests, `requireRole`
and `requirePermission` return `403` when the current user lacks the required
claim, and `requireLogin` redirects anonymous requests to the supplied path.
Use `currentUser`, `isAuthenticated`, `userHasRole`, and `userHasPermission`
when an application needs custom policy logic.

## Decorator Mounting

```gb
import web.http as wh;
import web.router as router;
import web.session as session;

let sessions = session.fileSessionStore("/tmp/app-sessions", 3600);
let app = router.newRouter();
let api = router.group(app, "/api");

class AdminController {
    @loginRequired
    @isGranted("admin")
    @route("POST", "/users")
    func create(dict<string, any> request): dict<string, any> {
        return wh.jsonCreated({"ok": true});
    }
}

router.mountWithOptions(api, AdminController(), {"sessionStore": sessions});
```

## Route Testing

Fragment: use `app` from your configured router. Register a GET route at
`/api/users` if you expect the printed status check to be `true`; the
decorator example above registers POST only.

```gb
import web.testing as webtest;
import io;

let client = webtest.client(app);
let response = client.get("/api/users");

io.println(webtest.hasStatus(response, 200));
```

Alongside `hasStatus`, `webtest.hasHeader(response, name, value)` is `true` when
a header has exactly that value, and `webtest.hasBody(response, body)` when the
body equals `body`.
