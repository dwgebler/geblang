# Serve mode

<!-- docsite:split-from 11-web-development.md -->

With `geblang serve` you write only the code that answers a request. Geblang starts
the server, and its address, HTTPS and limits are set on the command line. It is
the quickest way to put a page or a small API online.

| You want to | See |
|---|---|
| Decide between this and starting a server yourself | [With and without serve mode](#with-and-without-serve-mode) |
| Serve one program | [The entry file](#the-entry-file) |
| Serve a folder where each file is a page | [Serving a folder](#serving-a-folder) |
| Change the port, or turn on HTTPS | [Flags](#flags) |
| Set limits in code | [Server options](#server-options) |
| Reload when a file changes | [Development mode](#development-mode) |
| See a complete small site | [Pages that share a database](#example-pages-that-share-a-database) |
| Deploy one file | [Building a server binary](#building-a-server-binary) |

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
[Running a web server](11-web-development.md#running-a-web-server) for every way).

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
use a `store.Store` or a database; see [Requests and state](11a-requests-state.md#requests-and-state):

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
| `maxConcurrent` | `0` (no limit) | Requests handled at once; the rest wait in a queue of `queueSize`, and `onOverload` decides what happens when that is full (see [Concurrency limits](stdlib/14c-http-server.md#concurrency-limits)) |
| `maxConnections` | `0` (no limit) | Open connections, idle ones included |
| `maxBodyBytes` | 10 MiB | Largest request body; a larger one gets `413` |
| `readHeaderTimeoutMs`, `readBodyTimeoutMs`, `idleTimeoutMs`, `writeTimeoutMs` | 10 s, 15 s, 120 s, 60 s | Limits on slow clients (see [Read and write timeouts](stdlib/14c-http-server.md#read-and-write-timeouts)) |
| `trustedProxies` | none | Proxies whose `X-Forwarded-*` headers are believed (see [Trusted proxies](stdlib/14c-http-server.md#trusted-proxies)) |
| `trustedHeaders` | none | Headers only a trusted proxy may set; removed from other requests (see [Trusted headers](stdlib/14c-http-server.md#trusted-headers)) |
| `shareHandler` | `false` | Keep module variables across requests instead of isolating them (see [Isolated and shared handlers](11a-requests-state.md#isolated-and-shared-handlers) and [Handler isolation](stdlib/14c-http-server.md#handler-isolation-sharehandler)) |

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
| `--autocert-cache <dir>`, `--autocert-email <addr>` | none | ACME cache directory and account contact (see [Automatic certificates](stdlib/14c-http-server.md#automatic-certificates-acme--lets-encrypt)) |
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
(see [Requests and state](11a-requests-state.md#requests-and-state)).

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
