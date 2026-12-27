# Web development

The standard library provides the building blocks for web applications and
web frameworks: routing, middleware, requests and responses, sessions,
caching, rendering, and a production HTTP server. Use them directly, or build
on a framework written with them.

The primitives are deliberately small and composable, in the style of Flask:
an application can wire them together itself, and a framework can layer its
own conventions on top.

This chapter covers, in order:

1. [Running a web server](#running-a-web-server): every way to start one and
   when to use each.
2. [Handling requests](#handling-requests): routing, middleware, validation,
   forms, rendering, streaming, sessions and decorator routing.
3. [Requests and state](#requests-and-state): what runs once, what runs per
   request, and what requests share.
4. [Serve mode](#serve-mode): `geblang serve`, which serves a file or a
   folder of pages without any server code.
5. [Practical app layout](#practical-app-layout).

## Running a web server

Every Geblang web server is a handler function that takes a request and
returns a response, run by one long-running process. The ways of running one
differ in who starts the server and how requests reach your code:

| Way | How it runs | Use it when |
|---|---|---|
| A handler passed to `http.serve` or `http.listen` | `geblang run app.gb`; the program starts the server itself | The server is one part of a larger program, or the program needs to control startup and shutdown |
| `net.serve(host, port, handler, opts)` | `geblang run`; each TCP connection goes to the handler | The protocol is not HTTP (see [Net](stdlib/14-http-net.md#net)) |
| The native `web` router (`web.new`, `web.get`, `web.handle`, ...) | Inside an `http.serve` or `http.listen` handler, or a serve-mode `handle` | The app has several routes and middleware |
| The source web modules (`web.router`, `web.http`, ...) and decorator routing | The same, through `router.handle` | The app wants route groups, sessions, forms, guards, or routes declared with decorators |
| `geblang serve app.gb` | The command starts the server and calls the file's exported `handle` | You want HTTPS, limits, reload and shutdown set by flags rather than code |
| `geblang serve public` | Each `.gb` file in the folder is a page, as in a PHP document root | A site of separate pages |
| A built binary | `geblang build` (a program) or `geblang build --serve` (a serve-mode file or folder) | Deploying one standalone file |

`http.serve(addr, handler, opts)` starts the server and does not return while
it serves. `http.listen(addr, handler, opts)` starts the same server and
returns an `http.ServerHandle` straight away, so the program can stop it with
`http.shutdown` or `http.close` and wait for it with `http.wait`. Both take
the same options dict. See the [HTTP chapter](stdlib/14-http-net.md) for the
handler contract and every server option, and
[Graceful shutdown](stdlib/14-http-net.md#graceful-shutdown).

A router does not listen by itself: a handler passes each request to it.
`web.handle(app, request)` dispatches a request through a native `web` app, and
`router.handle(router, request)` does the same for a `web.router` router. Both
take an `http.Request` and return an `http.Response`, or take a request `dict`
and return a response `dict`. The handler can be the one given to `http.serve` / `http.listen` or
the `handle` a serve-mode file exports.

[Serve mode](#serve-mode) compares a program that starts its own server with
the same server under `geblang serve`. A program built with `geblang build`
is described in [Full Example: A Web Server](13-bundling.md#full-example-a-web-server),
and a serve-mode server binary in
[Building a server binary](#building-a-server-binary).

However the server is started, requests run concurrently in one process and
the same isolation rules apply; see [Requests and state](#requests-and-state).

## Handling requests

The examples in this section share one setup fragment: combine it with a
source-stdlib routing fragment after the Native web module section, in the
same script. The native example creates its own app. Each later section adds
its own imports and handlers; the shared setup alone does not start a server.

```gb
import web.auth as auth;
import web.http as wh;
import web.router as router;
import web.session as session;

let app = router.newRouter();
let api = router.group(app, "/api");
let admin = router.group(app, "/admin");
let editor = router.group(app, "/editor");
let sessionStore = session.fileSessionStore("/tmp/app-sessions", 3600);
string secret = "change-me";
```

### Native web module

```gb
import http;
import web;

let app = web.new();

web.before(app, func(http.Request req): ?http.Response { return null; });

web.get(
    app,
    "/users/:id",
    func(http.Request req): http.Response {
        return http.jsonResponse({"id": req.routeParam("id")});
    }
);

http.serve(
    "127.0.0.1:8080",
    func(http.Request request): http.Response { return web.handle(app, request); }
);
```

Middleware registered with `web.before` can short-circuit before the route
handler. `web.use` and `web.after` transform responses after the handler.

A handler opts into the rich `http.Request` and `http.Response` objects (see the
HTTP chapter) just by declaring those parameter types: `http.Request` gives typed
accessors like `req.routeParam("id")`, `req.queryInt("page")`, and
`req.header(name)`, and `http.jsonResponse` / `http.response` / `http.redirect`
build a `Response`. A handler can still take a plain request `dict` and return a
response `dict`, a string (normalized to a `200` text response), or `null`
(normalized to `204 No Content`); both styles can be mixed across routes.

`web.handle` works the same way: given an `http.Request` it returns an
`http.Response`, and given a request `dict` it returns a response `dict`. The
form you pick does not limit the routes. A streamed, file or WebSocket response
passes through either, and also through middleware that takes an
`http.Response`. `withHeader` and `withStatus` keep the stream or file;
`withBody` replaces it.

Before middleware receives `(request)` and should return `null` to continue or
a response to stop the pipeline. Response middleware receives
`(request, response)` and should return the transformed response. An object with
an `__invoke` method works as a route or middleware too, and receives the request
and response in the form that method declares, as a function does:

```gb
import http;
import web;

web.before(app, func(http.Request req): ?http.Response {
    if (req.header("authorization") == null) {
        return http.jsonResponse({"error": "missing token"}, 401);
    }
    return null;
});

web.use(
    app,
    func(http.Request req, http.Response response): http.Response {
        return response.withHeader("X-App", "Geblang");
    }
);
```

### Source web modules

Source web modules are split by responsibility: `web.http` handles
request/response/context helpers, `web.router` handles routing and decorator
mounting, `web.session` handles sessions and flash messages, `web.cache`
handles cache stores, `web.auth` handles current-user helpers and CSRF,
`web.validation` wraps schema validation for request input, `web.forms`
provides SSR form helpers, `web.middleware` provides reusable middleware,
`web.sse` formats server-sent events, `web.websocket` handles WebSocket
upgrades and clients, and `web.testing` provides dispatch helpers for route
tests.

```gb
import web.http as wh;
import web.router as router;

let app = router.newRouter();
let api = router.group(app, "/api");

router.get(api, "/users/:id", func(dict<string, any> request): dict<string, any> {
    let ctx = wh.context(request);
    return wh.jsonStatus({"id": ctx.param("id")}, 200);
});
```

Route groups add a prefix without hiding the underlying router:

```gb
let admin = router.group(app, "/admin");

router.before(admin, auth.requireRole(sessionStore, "admin"));
router.get(admin, "/users", listUsers);
router.post(admin, "/users", createUser);
```

`wh.context(request)` provides a higher-level request wrapper for params,
query values, form data, cookies, sessions, rendering, and response helpers.
`wh.requestObject(request)` and `wh.responseFrom(response)` are useful when a
handler or middleware wants explicit request/response objects without adopting
the full context wrapper:

```gb
router.get(api, "/users/:id", func(dict<string, any> request): dict<string, any> {
    let req = wh.requestObject(request);
    return wh.responseObject(200, {"id": req.param("id")})
        .header("X-Route", "users.show")
        .toDict();
});

router.use(api, func(dict<string, any> request, dict<string, any> response): dict<string, any> {
    if (wh.statusCode(response) >= 500) {
        return wh.withHeader(response, "X-Error", "server");
    }
    return response;
});
```

### Common middleware

`web.middleware` provides reusable response middleware for the common HTTP
concerns that most apps need early:

Fragment: prepend the shared setup at the start of
[Handling requests](#handling-requests). This registers handlers on that
router; start serving it only after registering your routes.

```gb
import web.middleware as middleware;

router.use(app, middleware.securityHeaders());
router.use(app, middleware.requestId());
router.use(app, middleware.cors("https://example.com", "GET, POST", "Content-Type, Authorization"));
```

`securityHeaders()` adds conservative browser security headers,
`requestId()` propagates or creates an `X-Request-ID` response header, and
`cors()`/`corsCredentials()` add CORS headers and answer a preflight `OPTIONS`
request with `204` without an `OPTIONS` route (`corsCredentials` rejects origin
`"*"`). `accessLog(logger)` logs method,
path, and status through the `log` module after a response is produced.

### Request validation

`web.validation` wraps the lower-level `schema` module for common API and form
handlers. Validation results include `valid`, `errors`, and parsed `data`.

Fragment: prepend the shared setup at the start of
[Handling requests](#handling-requests). This registers handlers on that
router; start serving it only after registering your routes.

```gb
import web.validation as validation;

let userRules = validation.object(
    {
        "name": validation.stringField(),
        "roles": validation.arrayOf(validation.stringField()),
    },
    ["name"]
);

router.post(api, "/users", func(dict<string, any> request): dict<string, any> {
    let result = validation.json(request, userRules);
    if (!validation.isValid(result)) {
        return validation.errorResponse(result);
    }
    let data = validation.data(result);
    return wh.jsonCreated({"name": data["name"]});
});
```

Use `validation.form(request, rules)` for SSR form posts and
`validation.validate(data, rules)` when the input is already parsed.

### SSR forms

`web.forms` builds on `web.validation`, `web.auth`, and `web.session` for
server-rendered form workflows:

Fragment: prepend the shared setup at the start of
[Handling requests](#handling-requests). This registers handlers on that
router; start serving it only after registering your routes.

```gb
import web.forms as forms;
import web.validation as validation;

let profileRules = validation.object({"name": validation.stringField()}, ["name"]);

router.post(app, "/profile", func(dict<string, any> request): dict<string, any> {
    let result = forms.validate(request, profileRules);
    if (!forms.isValid(result)) {
        return wh.htmlStatus(forms.firstFieldError(result, "name"), 422);
    }
    return forms.redirectSuccess(sessionStore, request, "/profile", "Saved", {});
});
```

A CSRF-protected form puts one token in both the cookie and the form. Create it
with `auth.csrfToken(secret)`, pass it to `forms.withCsrf` as `token` so the
cookie stores that value, render it with `forms.csrfField(token)`, and call
`forms.verifyCsrf(request, secret)` when handling the post:

```gb
string token = auth.csrfToken(secret);
let page = forms.withCsrf(wh.html(formHtml(forms.csrfField(token))), secret, {}, token: token);

# on POST
if (!forms.verifyCsrf(request, secret)) {
    return wh.htmlStatus("Invalid form token", 403);
}
```

Without `token`, `withCsrf` mints a fresh token that only the cookie holds, which
suits requests that send it back from the cookie in an `X-CSRF-Token` header.
`withCsrf` rejects a token that was not signed with `secret` or has expired.
Tokens expire after two hours by default. To tie a token to one session, pass
`ttl` and a `binding` such as the session id to `auth.csrfToken(secret, ttl,
binding)`, and the same `binding` to `verifyCsrf(request, secret, cookieName,
binding)`.

### SSR

SSR uses regular string/template helpers rather than a custom Geblang template
language:

```gb
router.get(app, "/page", func(dict<string, any> request): dict<string, any> {
    let ctx = wh.context(request);
    return ctx.render("<h1>{{.title}}</h1>", {"title": "Geblang"});
});
```

`ctx.render` uses the `template` module's syntax: `{{.title}}` inserts a value,
with HTML escaping. See [Templates](stdlib/09-text.md#templates-template) for
conditionals, loops, pipelines and escaping rules. For larger apps, keep
templates as files and render them through the `template` module or a thin
application wrapper.

### Sessions, auth, cache

Server-side session stores are available for Redis, files, and SQL databases.
Cache stores follow a shared `get`, `set`, `delete`, `has` contract.

Auth helpers store the current user in the session and provide middleware
guards:

```gb
router.before(api, auth.requireAuth(sessionStore));
router.before(admin, auth.requireRole(sessionStore, "admin"));
router.before(editor, auth.requirePermission(sessionStore, "posts.edit"));
```

The middleware helpers return callable guard values, so they can be passed directly
to `router.before`, decorator policy maps, or a framework layer. Lower-level
helpers such as `auth.currentUser`, `auth.userHasRole`, and
`auth.userHasPermission` remain available when custom guard logic needs more
than a single role or permission check.

Use file sessions for local apps and small deployments, Redis sessions when
multiple app processes need shared state, and database sessions when the
application already depends on SQL persistence and operational simplicity is
more important than raw session throughput.

A file session store names each file after its session id, which is the
user's credential. The store creates a missing directory with mode `0700` and
its files with mode `0600`; it does not change an existing directory, so give
it one only the app can read, not a shared directory such as `/tmp`. The file
cache store uses the same modes.

Flash messages and CSRF helpers are included for server-rendered forms:

```gb
let response = session.withFlash(
    sessionStore,
    wh.redirect("/settings"),
    request,
    "success",
    "Saved",
    {}
);
response = auth.withCsrf(response, secret, {});
```

### Server-Sent Events

`web.sse` formats event-stream responses using the same response dictionary
shape as the rest of the web modules:

Fragment: prepend the shared setup at the start of
[Handling requests](#handling-requests). This registers handlers on that
router; start serving it only after registering your routes.

```gb
import web.sse as sse;

router.get(app, "/events", func(dict<string, any> request): dict<string, any> {
    return sse.response([
        sse.comment("ready"),
        sse.event("user.created", "{\"id\":42}", {"id": "42"}),
        sse.retry(5000),
    ]);
});
```

Use `sse.streaming(handler)` for long-lived event streams. The handler receives
an `sse.EventStream` and can write and flush SSE frames while the request stays
open:

```gb
router.get(app, "/live", func(dict<string, any> request): dict<string, any> {
    return sse.streaming(func(sse.EventStream stream): void {
        stream.write(sse.comment("connected"));
        stream.flush();
    });
});
```

### WebSockets

WebSocket routes use the same router and response dictionary contract as HTTP
routes. `web.websocket.upgrade(handler)` produces an upgrade response; the
handler runs after the HTTP connection has become a WebSocket:

Fragment: prepend the shared setup at the start of
[Handling requests](#handling-requests). This registers handlers on that
router; start serving it only after registering your routes.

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

The source wrapper also provides clients, so examples and integration tests can
exercise both sides without dropping to the lower-level native module:

```gb
let conn = ws.connect("ws://127.0.0.1:8080/ws");
conn.sendJson({"text": "hello"});
let reply = conn.readJson();
conn.close();
```

### Decorator routing

`web.router` can register a controller's routes and guards from decorator
metadata, as an alternative to calling `router.get` and `router.before` for
each route. The decorators are metadata only; `mount` and `mountWithOptions`
read them with `reflect`.

The building blocks are:

- Decorators attach metadata to functions, methods, classes, and static methods.
- `reflect.decorators(value)` and `reflect.hasDecorator(value, name)` expose
  that metadata.
- `web.router.mount(router, controller)` registers plain route metadata.
- `web.router.mountWithOptions(router, controller, options)` can map decorator
  metadata to middleware and policy guards.
- Decorators such as `loginRequired`, `isGranted`, `requireRole`, or
  `requirePermission` can stay metadata-only and be interpreted by the router.

Example controller shape:

```gb
import web.http as wh;
import web.router as router;
import web.session as session;

let sessions = session.fileSessionStore("/tmp/app-sessions", 3600);

class UserController {
    @route("GET", "/users/:id")
    @loginRequired
    @isGranted("admin")
    func show(dict<string, any> request): dict<string, any> {
        let ctx = wh.context(request);
        return wh.jsonStatus({"id": ctx.param("id")}, 200);
    }
}

let app = router.newRouter();
let api = router.group(app, "/api");

router.mountWithOptions(api, UserController(), {"sessionStore": sessions});
```

Decorators are optional. Direct registration remains the lowest-level API and
the best fit for small scripts.

`mountWithOptions` honours these decorators. Names are matched
case-insensitively:

| Decorator | Where | Effect |
|-----------|-------|--------|
| `@route("GET", "/path")` | method | Registers the method for that verb and path. |
| `@get`, `@post`, `@put`, `@patch`, `@delete`, `@options` (`"/path"`) | method | Shorthand for `@route` with that verb. A method may carry several. |
| `@prefix("/api")` (also `@routePrefix`, `@group`, `@controller`) | class | Prefixes every route in the controller, like `router.group`. |
| `@loginRequired`, `@requireAuth` | class or method | `auth.requireAuth(sessionStore)`; needs the `sessionStore` option. |
| `@isGranted("role")`, `@requireRole("role")` | class or method | `auth.requireRole(sessionStore, role)`; needs `sessionStore`. |
| `@requirePermission("perm")` | class or method | `auth.requirePermission(sessionStore, perm)`; needs `sessionStore`. |
| Any other name | class or method | Looked up in the `middleware` option map (a middleware value), then the `policies` map (a factory called with the decorator dict); ignored when absent from both. |
| `@before("name")`, `@after("name")` / `@middleware("name")` | class | Runs the `middleware` map entry `name` before or after each handler. |
| `@before`, `@after` / `@middleware` | method | Registers the method itself as router-wide before or after middleware. |

`mount(router, controller)` is `mountWithOptions` with no options, so it
registers routes and prefixes only.

For custom policy decorators with arguments, a framework layer can read
`reflect.decorators` directly and register the route however it wants. The
stdlib router keeps the built-in policy mapping intentionally small.

## Requests and state

A Geblang server is always one long-running process, however it is started.
Requests run concurrently inside it, each in its own task (see
[Async and generators](09-async-generators.md)). This keeps a server
responsive under load, but it means you have to be deliberate about state
that more than one request can touch.

### Once per process, per request, and shared

- **Once per process.** Top-level code runs once, at startup, before the
  server takes requests: read configuration and open a database pool there.
  With a [folder of pages](#serving-a-folder), every page and every module the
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
lists every way. [Handler isolation](stdlib/14-http-net.md#handler-isolation-sharehandler)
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
[Sharing mutable state safely](09-async-generators.md#sharing-mutable-state-safely).

What to do instead:

- Share read-only state freely. Configuration, compiled templates, and services
  that only read are safe to share as-is.
- Share infrastructure through its handle. A database pool, cache backend, or
  logger is a thread-safe handle; create it once at startup and every request
  can use it.
- Share **mutable** state through a `store.Store` (see the async chapter). It is
  a thread-safe key-value store with atomic operations, built for exactly this.
  For a shared list or object, guard it with a lock from `async.sync`, as in
  [Handler isolation](stdlib/14-http-net.md#handler-isolation-sharehandler).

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
  See [Request-scoped handles](stdlib/14-http-net.md#request-scoped-handles).
- **Per-request state.** Local variables and the request object belong to one
  request in both modes.
- **Module variables, under an isolated handler.** A request's changes are
  discarded when it ends.

### Restarting

A Geblang process keeps running the code it started with.
`geblang serve --dev` reloads when a file changes: it stops the running
version, calling its `shutdown()`, and starts the new one, whose top-level
code runs again (see [Development mode](#development-mode)). In production,
restart the process: on SIGINT or SIGTERM, `geblang serve` and its built
binaries give running requests up to five seconds to finish, then call
`shutdown()` (see [Flags](#flags)). A program calling `http.listen` handles
the signals itself with `sys.onSignal` and `http.shutdown`, as in
[With and without serve mode](#with-and-without-serve-mode).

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

## Serve mode

`geblang serve` runs a file, or a folder of pages, as a web server. The file
exports a `handle` function, and the command does the rest: it listens,
passes each request to `handle`, sends back what it returns, and stops
cleanly on Ctrl+C or SIGTERM.

It is a production server, not only a development one: it handles requests
concurrently and supports HTTPS with automatic certificates, HTTP-to-HTTPS
redirects, request and connection limits, and `geblang build --serve` builds
it into a single binary. It is one way to run a Geblang web app; a program
can also start its own server with `http.listen`, as shown below (see
[Running a web server](#running-a-web-server) for every way).

<!-- doctest:check -->
```gb
import http;

export func handle(http.Request req): http.Response {
    if (req.path == "/") {
        return http.response("Hello from Geblang");
    }
    return http.jsonResponse({"path": req.path, "page": req.queryInt("page")});
}
```

```sh
geblang serve app.gb                 # http://127.0.0.1:8080
geblang serve app.gb --port 9000
geblang serve app.gb --host 0.0.0.0  # reachable from other machines
```

### With and without serve mode

Without serve mode, the same server is a program that starts and stops the
server itself, run with `geblang run app.gb`:

<!-- doctest:check -->
```gb
import http;
import sys;

func handle(http.Request req): http.Response {
    if (req.path == "/") {
        return http.response("Hello from Geblang");
    }
    return http.jsonResponse({"path": req.path, "page": req.queryInt("page")});
}

let server = http.listen("127.0.0.1:8080", handle);

func stop(string signal): void {
    http.shutdown(server, 5000);
}

sys.onSignal("SIGINT", stop);
sys.onSignal("SIGTERM", stop);
http.wait(server);
```

Serve mode adds:

- the address, HTTPS and certificates set by flags rather than code;
- `--dev`, which reloads the server when a file changes;
- serving a folder of `.gb` files as pages;
- `geblang build --serve`, which builds any of these into a server binary.

Use `http.listen` directly when the server is one part of a larger program.

### The entry file

| Export | Required | Meaning |
|---|---|---|
| `handle` | yes | A function, or a variable holding one, taking a `Request` or a `dict<string, any>` and returning a `Response` or a dict (the same rules as an `http.listen` handler) |
| `serverOptions(): dict<string, any>` | no | Server options (see [Server options](#server-options)) |
| `shutdown(): void` | no | Called once when the server stops; if it throws, the error is printed and the exit status is 1 |

Any of the three may be `async`: the server waits for `serverOptions()`
before it listens and for `shutdown()` before it exits.

Top-level code runs once, before the server starts listening: open database
pools and read configuration there. The file must not also export `main`, and
its name must not be the name of a standard module (`http.gb` is refused).

Requests are isolated as with `http.listen`: a module variable changed while
handling one request is not seen by the next. To keep state across requests,
use a `store.Store` or a database; see [Requests and state](#requests-and-state):

<!-- doctest:check -->
```gb
import http;
import io;
import store;

let counters = store.Store();

export func handle(http.Request req): http.Response {
    let visits = counters.incr("visits");
    return http.response("visit ${visits}");
}

export func shutdown(): void {
    io.stderrPrintln("stopped after ${counters.get("visits") ?? 0} visits");
}
```

### Server options

`serverOptions()` returns the options dict that `http.listen` takes:

<!-- doctest:check -->
```gb
import http;

export func handle(http.Request req): http.Response {
    return http.response("ok");
}

export func serverOptions(): dict<string, any> {
    return {
        "maxConcurrent": 200,
        "onOverload": "reject",
        "maxBodyBytes": 1024 * 1024,
        "trustedProxies": ["10.0.0.0/8"],
    };
}
```

The options most often set:

| Option | Default | Meaning |
|---|---|---|
| `maxConcurrent` | `0` (no limit) | Requests handled at once; the rest wait in a queue of `queueSize`, and `onOverload` decides what happens when that is full (see [Concurrency limits](stdlib/14-http-net.md#concurrency-limits)) |
| `maxConnections` | `0` (no limit) | Open connections, idle ones included |
| `maxBodyBytes` | 10 MiB | Largest request body; a larger one gets `413` |
| `readHeaderTimeoutMs`, `readBodyTimeoutMs`, `idleTimeoutMs`, `writeTimeoutMs` | 10 s, 15 s, 120 s, 60 s | Limits on slow clients (see [Read and write timeouts](stdlib/14-http-net.md#read-and-write-timeouts)) |
| `trustedProxies` | none | Proxies whose `X-Forwarded-*` headers are believed (see [Trusted proxies](stdlib/14-http-net.md#trusted-proxies)) |
| `shareHandler` | `false` | Keep module variables across requests instead of isolating them (see [Isolated and shared handlers](#isolated-and-shared-handlers) and [Handler isolation](stdlib/14-http-net.md#handler-isolation-sharehandler)) |

`serverOptions()` cannot set `tls`; use the HTTPS flags. `--dev` turns on
`debug` whatever `serverOptions()` returns.

### Flags

Flags can be written as `--port 9000` or `--port=9000`, before or after the
file name. Arguments after `--` go to the program as `sys.args()`.

| Flag | Default | Meaning |
|---|---|---|
| `--host <addr>` | `127.0.0.1` | Address to listen on |
| `--port <n>` | `8080` | HTTP port; `0` picks a free port |
| `--https-port <n>` | none | Also serve HTTPS on this port; needs one certificate source |
| `--tls-cert <file>`, `--tls-key <file>` | none | PEM certificate and private key |
| `--self-signed` | off | Generate a certificate for local development |
| `--autocert <host>` | none | Obtain a certificate for `host` from Let's Encrypt; repeatable; needs a public `--host` |
| `--autocert-cache <dir>`, `--autocert-email <addr>` | none | ACME cache directory and account contact (see [Automatic certificates](stdlib/14-http-net.md#automatic-certificates-acme--lets-encrypt)) |
| `--redirect-https` | off | The HTTP port redirects every request to the HTTPS port with an uncached `308`; a request whose `Host` is not a plain host name or bracketed IPv6 address gets `400` |
| `--no-http` | off | Serve HTTPS only |
| `--dev` | off | Reload on change and show errors (below) |

The runtime flags of `geblang run` (`--disable-vm`, `--allow-ffi` and the
other capability flags) are accepted too. A flag combination that cannot
work, such as `--https-port` without a certificate source, stops with exit
status 2 before anything runs.

```sh
geblang serve app.gb --https-port 8443 --self-signed --redirect-https
geblang serve app.gb --host 0.0.0.0 --port 80 --https-port 443 \
    --autocert example.com --autocert-cache /var/lib/myapp/acme --redirect-https
geblang serve app.gb -- --config prod.yaml
```

The command prints the address of each listener to standard error. On
SIGINT or SIGTERM it stops accepting connections on every listener at once
and gives requests already running, WebSockets included, up to five seconds
to finish. It then closes the connections of any request still running, so
none of them can send a response, and prints a line on standard error. It
waits until every handler has returned, then calls `shutdown()` and exits
with status 0, or 1 if `shutdown()` throws, so no request runs while
`shutdown()` cleans up. A handler that never returns keeps the process from
exiting until it is killed. A built binary and each `--dev` reload stop the
same way.

### Development mode

With `--dev`, the server reloads when a `.gb` file in the entry file's
directory or below changes, or a file that one of them reads with `embed`,
such as an HTML template. Before reloading it parses every changed file,
checks that each embedded file exists and runs the static checks a fresh
start would, including calls into modules that changed; if there is a syntax
error, a missing embedded file or a static error, the error is printed and
the running version keeps serving until the error is fixed, for example by
creating the missing file.
Otherwise the running version stops (calling `shutdown()`), and the
new version starts with its top-level code run again. The new version gets
the capabilities that the launch flags (such as `--allow-onnx`) and the
`permissions` block of `geblang.yaml` grant at that moment, so a grant removed
from the manifest no longer applies. Editing `geblang.yaml` alone does not
reload.

`--dev` also turns on the server's `debug` option, so a handler error sends
its stack trace in the 500 response body. Use `--dev` only on your own
machine.

### Serving a folder

Give `geblang serve` a folder instead of a file and each `.gb` file in it is
a page, like PHP files in a document root:

```text
public/
  index.gb          /
  about.gb          /about, /about/anything
  blog/index.gb     /blog/
  blog/post.gb      /blog/post, /blog/post/7
  style.css         /style.css
  _lib/db.gb        importable by pages, never served
  _404.gb           answers paths that match nothing
```

```sh
geblang serve public --dev
```

Every page exports `handle`, as an entry file does:

<!-- doctest:check -->
```gb
import http;

export func handle(http.Request req): http.Response {
    return http.response("post ${req.pathInfo}");
}
```

A request path is matched in this order:

1. A file at exactly that path is sent as-is, with `HEAD`, range and
   conditional request support (`ETag`, `If-Modified-Since`).
2. A folder runs its `index.gb`, or sends its `index.html`. A folder path
   without its trailing slash (`/blog`) redirects with 308 to `/blog/`.
   Folders are never listed.
3. The longest matching page runs: `/blog/post/7` runs `blog/post.gb`, which
   sees `req.routePath` as `/blog/post` and `req.pathInfo` as `/7` (empty when
   the path names the page exactly). An `index.gb` runs only for its folder.
4. Anything else is not found.

A path with a segment that starts with `_` or `.` is never served, and
neither is a `.gb` file's source or a project's manifest (`geblang.yaml`,
`geblang.yml` or `geblang.json`) or `geblang.lock`, in any folder (all in any letter case). A symbolic link, or a
junction on Windows, is checked by where it leads: one that leads outside the
folder, to one of those files, or into a `_` or `.` path is not served either, nor
is a path through a linked folder that leads back into a folder the path is
already inside. Each answers 404. Files and folders starting with `_` hold shared
code: pages import them (`import _lib.db as db;`).

Three optional files at the top of the folder change the defaults:

| File | Exports | Meaning |
|---|---|---|
| `_404.gb` | `handle(http.Request): http.Response` | Answers paths that match nothing; its status is kept |
| `_error.gb` | `handle(http.Request, Error): http.Response` | Answers a page that throws |
| `_serve.gb` | `serverOptions()`, `shutdown()` | As in an entry file; `_serve.gb` cannot export `handle` |

Without `_404.gb` the answer is a plain `404`; without `_error.gb` a page
that throws gets the usual 500. Requests are isolated, as for an entry file
(see [Requests and state](#requests-and-state)).

Every page is checked when the server starts. A page that does not export
`handle`, exports `main`, does not parse or type-check, or has a name that
cannot be a module name (`my-page.gb`; use `my_page.gb`) stops the command
with exit status 2, listing each problem. The set of pages is fixed when the
server starts; with `--dev`, adding, changing or removing a `.gb` file
reloads it. Static files are read on each request, so changes to them need no
reload.

### Example: pages that share a database

A small notes site, laid out the way a PHP site would be:

```text
public/
  _lib/db.gb        the database connection, shared by every page
  _lib/layout.gb    HTML helpers
  _serve.gb         closes the connection when the server stops
  index.gb          /          lists the notes
  note.gb           /note/7    shows one note
  new.gb            /new       shows the form, and saves it
```

```sh
NOTES_DB=notes.sqlite geblang serve public
```

`_lib/db.gb` opens a connection pool in top-level code. That code runs once,
when the server starts, so every page that imports the module uses the same
pool; nothing reconnects per request:

<!-- doctest:excerpt src=tests/serve/docroot_db/_lib/db.gb#file -->
```gb
import db;
import sys;

let pool = db.Connection("sqlite", sys.getenv("NOTES_DB") ?? "notes.sqlite");
pool.exec(
    "create table if not exists notes (id integer primary key, title text not null, body text not null)"
);

export func conn(): db.Connection {
    return pool;
}

export func close(): void {
    pool.close();
}
```

`_lib/layout.gb` escapes values and wraps a page in HTML:

<!-- doctest:excerpt src=tests/serve/docroot_db/_lib/layout.gb#file -->
```gb
import encoding;
import http;

export func e(any value): string {
    return encoding.htmlEscape("${value}");
}

export func page(string title, string content): http.Response {
    string html = "<!doctype html><title>${e(title)}</title><h1>${e(title)}</h1>${content}";
    return http.response(html, 200, {"Content-Type": "text/html; charset=utf-8"});
}
```

`index.gb` lists the notes:

<!-- doctest:excerpt src=tests/serve/docroot_db/index.gb#file -->
```gb
import http;
import _lib.db as db;
import _lib.layout as layout;

export func handle(http.Request req): http.Response {
    let rows = db.conn().query("select id, title from notes order by id");
    defer rows.close();
    string items = "";
    while (rows.next()) {
        let row = rows.row();
        items = items + "<li><a href=\"/note/${row["id"]}\">${layout.e(row["title"])}</a></li>";
    }
    return layout.page("Notes", "<ul>${items}</ul><a href=\"/new\">New note</a>");
}
```

`note.gb` reads the note's id from the path: for `/note/7`, `req.pathInfo`
is `/7`.

<!-- doctest:excerpt src=tests/serve/docroot_db/note.gb#file -->
```gb
import http;
import _lib.db as db;
import _lib.layout as layout;

export func handle(http.Request req): http.Response {
    string id = req.pathInfo.substring(1);
    let note = db.conn().queryOne("select title, body from notes where id = ?", id);
    if (note == null) {
        return http.response("no such note", 404);
    }
    return layout.page(note["title"] as string, "<p>${layout.e(note["body"])}</p>");
}
```

`new.gb` shows the form on `GET`. On `POST` it saves the note and redirects
to it:

<!-- doctest:excerpt src=tests/serve/docroot_db/new.gb#file -->
```gb
import http;
import web.forms as forms;
import _lib.db as db;
import _lib.layout as layout;

export func handle(http.Request req): http.Response {
    if (req.isMethod("POST")) {
        let form = forms.bind(req.toDict());
        let result = db.conn().exec(
            "insert into notes (title, body) values (?, ?)",
            form["title"],
            form["body"]
        );
        return http.redirect("/note/${result["lastInsertId"]}");
    }
    return layout.page(
        "New note",
        "<form method=\"post\"><input name=\"title\"><textarea name=\"body\"></textarea><button>Save</button></form>"
    );
}
```

`_serve.gb` closes the pool when the server stops:

<!-- doctest:excerpt src=tests/serve/docroot_db/_serve.gb#file -->
```gb
import _lib.db as db;

export func shutdown(): void {
    db.close();
}
```

The PHP equivalents:

| PHP | Geblang |
|---|---|
| `require 'db.php';` | `import _lib.db as db;` |
| `$_GET['q']` | `req.query("q")` |
| `$_POST` | `forms.bind(req.toDict())`, from `web.forms` |
| `$_SERVER['REQUEST_METHOD']` | `req.method`, or `req.isMethod("POST")` |
| `$_SERVER['PATH_INFO']` | `req.pathInfo` |
| `htmlspecialchars($s)` | `encoding.htmlEscape(s)` |
| `echo` | return a `Response` |
| `http_response_code(404)` | `http.response(body, 404)` |
| `header('Location: /x')` | `return http.redirect("/x");` |

### Building a server binary

`geblang build --serve` builds a serve-mode entry, or a folder of pages,
into a standalone binary that accepts the same flags, except `--dev`. See
[Server binaries](13-bundling.md#server-binaries).

## Practical app layout

An application can keep HTTP wiring thin and put behavior in modules:

```text
src/
  main.gb
  http/
    routes.gb
    controllers.gb
    middleware.gb
  domain/
    users.gb
  storage/
    users_repository.gb
```

`main.gb` should create shared services, create the router, mount routes, and
start `http.serve`. Controllers should translate HTTP requests to domain calls
and return response dictionaries.
