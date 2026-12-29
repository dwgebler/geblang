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
3. [Practical app layout](#practical-app-layout).

Two related chapters follow it. [Requests and shared state](11a-requests-state.md)
explains what runs once, what runs per request and what requests share.
[Serve mode](11b-serve-mode.md) covers `geblang serve`, which serves a file or a
folder of pages without any server code.

## Running a web server

Every Geblang web server is a handler function that takes a request and
returns a response, run by one long-running process. The ways of running one
differ in who starts the server and how requests reach your code:

| Way | How it runs | Use it when |
|---|---|---|
| A handler passed to `http.serve` or `http.listen` | `geblang run app.gb`; the program starts the server itself | The server is one part of a larger program, or the program needs to control startup and shutdown |
| `net.serve(host, port, handler, opts)` | `geblang run`; each TCP connection goes to the handler | The protocol is not HTTP (see [Net](stdlib/14e-net-url.md#net)) |
| The native `web` router (`web.new`, `web.get`, `web.handle`, ...) | Inside an `http.serve` or `http.listen` handler, or a serve-mode `handle` | The app has several routes and middleware |
| The source web modules (`web.router`, `web.http`, ...) and decorator routing | The same, through `router.handle` | The app wants route groups, sessions, forms, guards, or routes declared with decorators |
| `geblang serve app.gb` | The command starts the server and calls the file's exported `handle` | You want HTTPS, limits, reload and shutdown set by flags rather than code |
| `geblang serve public` | Each `.gb` file in the folder is a page, as in a PHP document root | A site of separate pages |
| A built binary | `geblang build` (a program) or `geblang build --serve` (a serve-mode file or folder) | Deploying one standalone file |

`http.serve(addr, handler, opts)` starts the server and does not return while
it serves. `http.listen(addr, handler, opts)` starts the same server and
returns an `http.ServerHandle` straight away, so the program can stop it with
`http.shutdown` or `http.close` and wait for it with `http.wait`. Both take
the same options dict. See the [HTTP server chapter](stdlib/14c-http-server.md) for the
handler contract and every server option, and
[Graceful shutdown](stdlib/14c-http-server.md#graceful-shutdown).

A router does not listen by itself: a handler passes each request to it.
`web.handle(app, request)` dispatches a request through a native `web` app, and
`router.handle(router, request)` does the same for a `web.router` router. Both
take an `http.Request` and return an `http.Response`, or take a request `dict`
and return a response `dict`. The handler can be the one given to `http.serve` / `http.listen` or
the `handle` a serve-mode file exports.

[Serve mode](11b-serve-mode.md#serve-mode) compares a program that starts its own server with
the same server under `geblang serve`. A program built with `geblang build`
is described in [Full Example: A Web Server](13-bundling.md#full-example-a-web-server),
and a serve-mode server binary in
[Building a server binary](11b-serve-mode.md#building-a-server-binary).

However the server is started, requests run concurrently in one process and
the same isolation rules apply; see [Requests and state](11a-requests-state.md#requests-and-state).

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
