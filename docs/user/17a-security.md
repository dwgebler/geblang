# Security

This chapter is a map of the protections the language runtime and standard
library apply, organised by attack. Each entry says what is on by default,
which option changes it (with a link to the reference section that documents
the option), and what is left to your program. It describes Geblang 1.58.1.

Nothing here is a sandbox. A Geblang program can read and write any file,
open any network connection and run any program the operating-system user
running it can. [Restricted mode](#restricted-mode) takes those functions away
from a program, but is not by itself a safe way to run hostile code. Run code
you do not trust under operating-system isolation.

Start with the part that matches what your program does:

| You want to | See |
|---|---|
| Read documents that strangers send | [Untrusted data](#untrusted-data) |
| Run a web server | [HTTP servers](#http-servers), [Cookies, sessions and CSRF](#cookies-sessions-and-csrf-in-the-web-modules) |
| Request addresses that users supply | [Outbound requests](#outbound-requests) |
| Put user input in HTML, SQL or a command | [Cross-site scripting](#cross-site-scripting), [Injection](#injection) |
| Store passwords, or sign and encrypt data | [Secrets and cryptography](#secrets-and-cryptography) |
| Limit what a program may do | [Capabilities](#capabilities) |
| Trust the packages you install | [Packages and the toolchain](#packages-and-the-toolchain) |

## Untrusted data

### Deeply nested and oversized documents

A small document can be built to exhaust the stack, the CPU or memory of the
program parsing it.

**Default.** `json.parse`, `parseAs`, `tryParse` and `validate` reject nesting
deeper than 512 levels; a `json.reader` stream ends with an `error` event
beyond 10000 levels. YAML documents nested deeper than 10000 levels and TOML
values deeper than 128 levels, counting each key part and each enclosing
array, are a `ParseError`. XML
`parse`, `tryParse`, `parseAs` and `validate` reject nesting deeper than 512
levels and documents with more than 1000000 elements. MessagePack array and
map lengths are checked against the remaining input before anything is
allocated, and nesting stops at 512 levels. JSON Lines readers refuse a
record longer than `maxLineBytes` (1 MiB). Stringifying a cyclic value, or one
nested deeper than 512 levels, to JSON, YAML, TOML, XML or MessagePack throws.

**Configure.** `json.parse(text, {"maxValues": n})` rejects a document holding
more than `n` values, and `xml.parse(text, {"maxNodes": n})` changes the
element limit; see [JSON parsing options and limits](stdlib/07-data-formats.md#duplicate-keys),
[XML](stdlib/07-data-formats.md#xml),
[TOML](stdlib/07-data-formats.md#toml),
[JSON Lines](stdlib/07-data-formats.md#json-lines) and
[MessagePack limitations](stdlib/07-data-formats.md#limitations).

**Not covered.** `json.parse` has no value-count limit unless you pass
`maxValues`. `xml.reader` and `xml.stream` have no depth or element limits.
CSV parsing has no size, row or field limits, and writing CSV does not
neutralise cells that a spreadsheet would run as formulas. Limit the size of
the input before parsing it; an HTTP server does this for request bodies (see
[Request bodies and headers](#request-bodies-and-headers)).

### Numbers that cost minutes to convert

A number such as `1e999999999`, or one with a million digits, can take minutes
of CPU or gigabytes of memory when converted to an exact `decimal` or `int`.

**Default.** A parsed number with an exponent outside -10000..10000 or more
than 10000 digits is a `ParseError` (an `error` event in `json.reader`).
Exponents between -50 and 50 are free; the larger exponents in one JSON
document, `json.reader` stream or `xml.parseAs` document may total at most
100000. In `json.parseAs`, `yaml.parseAs` and `toml.parseAs`, quoted text such
as `"1e9999"` converted into a `decimal` field counts toward the same total.
Text converts to `decimal` only in plain notation (digits, an optional
fraction and an optional `e` exponent), so a cast such as `"0x10" as decimal`
raises `ValueError` (`invalid decimal literal "0x10"`) and `toDecimalOrNull`
returns `null` for forms such as `0x10` and `1p9999999`; converting text of
more than 10000 digits to `int` raises `ValueError`.

The exponent of a number written in program source is limited to 10000 too:
`geblang check` and both runtimes refuse `1e999999999`.

**Configure.** These limits are fixed. They are described under
[JSON parsing options and limits](stdlib/07-data-formats.md#duplicate-keys).

**Not covered.** The digits of a number written in program source are not
limited, so an integer of 20001 digits is accepted.

### Duplicate keys

A document that repeats a key, such as `{"role": "user", "role": "admin"}`,
can be read differently by two parsers, so a check made by one component can
be bypassed in another.

**Default.** JSON, YAML and TOML reject a key repeated within one object,
mapping or table with a `ParseError` naming the key. For JSON this applies to
`parse`, `parseAs`, `tryParse`, `validate` and `validateDetailed`, to HTTP
request and response `json()` bodies and to `dataframe.fromJson`. For YAML it
applies to `parse`, `parseAs`, `tryParse`, `validate`, `validateDetailed`,
`reader` and `stream` (an `error` event) and to `config` files.

**Configure.** Pass `{"allowDuplicateKeys": true}` to the JSON or YAML parsing
functions to keep the last value instead; `config` files and `config.parse`
always reject repeated keys. See
[Duplicate keys](stdlib/07-data-formats.md#duplicate-keys) and
[YAML](stdlib/07-data-formats.md#yaml).

**Not covered.** Keys are compared exactly as text; `"role"` and `"Role"` are
different keys.

### Entity expansion and external entities (XML)

An XML document can declare entities that expand to gigabytes ("billion
laughs") or that read a local file or URL (XXE).

**Default.** The XML parser never expands entities declared in a document
type definition and never fetches anything: a reference to a declared entity
is a syntax error. Only the five predefined entities (`&lt;`, `&gt;`, `&amp;`,
`&apos;`, `&quot;`) and character references are decoded.

**Configure.** Nothing to configure. See [XML](stdlib/07-data-formats.md#xml).

**Not covered.** Documents that rely on declared entities cannot be parsed.

### YAML aliases, merge keys and tags

YAML anchors and aliases can make a small document expand exponentially, and
some YAML libraries construct objects from tags such as `!!python/object`.

**Default.** Aliases are expanded into copies, and one document may produce
at most 100000 values through aliases and `<<` merge keys; beyond that
`parse` throws and `reader` ends with an `error` event. A mapping that merges
itself, directly or through another anchor, fails the same way. In a `<<` merge, keys
the mapping writes itself win over merged ones. Tags never construct objects:
a tagged value is read as plain data.

**Configure.** Nothing to configure. See [YAML](stdlib/07-data-formats.md#yaml).

**Not covered.** Values produced from YAML are plain data; validate their
shape with `yaml.parseAs` or a schema (see
[Schema validation](stdlib/07-data-formats.md#schema-validation)) before
trusting them.

### Expensive regular expressions

A pattern with nested repetition can take exponential time on a crafted
input (ReDoS).

**Default.** The `re` module uses an engine that runs in time linear in the
input, so it has no backtracking blow-up; it does not support backreferences
or lookaround. The `pcre` module backtracks, and each match stops with a
`TimeoutError` after 2 seconds.

**Configure.** `pcre.compile(pattern, flags, {"timeoutMs": n})` changes the
limit; `0` removes it. See [Regex](stdlib/09-text.md#regex-re) and
[PCRE-compatible regex](stdlib/09-text.md#pcre-compatible-regex-pcre).

**Not covered.** A `pcre` pattern written by a user can still use up to the
timeout on every match. Use `re` for patterns that come from users.

### Other bounded inputs

**Default.** `image.load` and `image.loadBytes` refuse an image with more than
50000000 pixels before decoding it (`opts.maxPixels`). `markdown.renderHtml`
refuses nesting deeper than 100 levels (`opts.maxNesting`). `mailparse` limits
a message to 10485760 bytes, 100 parts, 65536 bytes of headers and 5242880
bytes per attachment. `archive.zipRead`, `archive.tarGzRead`, `compress.gunzip`
and `compress.inflate` stop at 256 MiB of decompressed data (`maxBytes`). Operations whose result size comes from an
argument raise `ValueError` instead of building it: `string.repeat`, padding
and `range(...).toList()` above 1 GiB, `list.fill` above 67108864 elements,
and `<<` and `**` above 67108864 bits. Source nested deeper than 1000 levels
is a syntax error. A call chain deeper than 10000 calls, including recursion
through a function declared inside another function, ends with a
`FatalError`, which `catch (Error e)` does not catch; in a server handler only
that request fails.

**Configure.** See [Image factories](stdlib/27-image.md#factories),
[Untrusted input](stdlib/09-text.md#untrusted-input) for markdown,
[Parsing received mail](stdlib/15-mailer-smtp.md#parsing-received-mail) and
[Archives](stdlib/10-bytes.md#archives). The other limits are fixed.

**Not covered.** A program's own loops and data structures have no limits
beyond these; bound the work a request can cause. On the VM, deep recursion
through a function declared inside another function can use about 0.5 GB of
memory before the depth limit stops it.

## HTTP servers

The options below are keys of the options dict passed to `http.serve` and
`http.listen`. They are documented in
[Server request and response objects](stdlib/14c-http-server.md#server-request-and-response-objects)
and the sections after it.

### Request bodies and headers

A client can send a body or headers large enough to exhaust memory.

**Default.** A request body over 10 MiB (`maxBodyBytes`, 10485760 bytes) is
answered `413 Request Entity Too Large` before the handler runs, whether the
size is declared by `Content-Length` or found while reading a chunked body.
`Request.json()` applies a budget of 1000000 values (`maxBodyValues`); past
it, `json()` throws `ParseError` (`json: document has more than 1000000
values`). Request headers larger than 1 MiB are answered `431 Request Header Fields Too Large`.

**Configure.** `maxBodyBytes` and `maxBodyValues` (`0` for no limit); see
[Request body limits](stdlib/14c-http-server.md#request-body-limits), which also
describes the header limit. The header limit is fixed.

**Not covered.** The body is read into memory before the handler runs, so the
memory a server needs grows with the number of requests in flight; cap them as
described in [Connections and concurrency](#connections-and-concurrency).

### Slow clients

A client can hold connections open by sending headers or a body very slowly
(slowloris), or by not reading the response.

**Default.** Headers must arrive within 10 seconds (`readHeaderTimeoutMs`) and
the body within 15 seconds (`readBodyTimeoutMs`, answered `408 Request
Timeout`); an idle keep-alive connection is closed after 120 seconds
(`idleTimeoutMs`); a response that makes no progress for 60 seconds
(`writeTimeoutMs`) is abandoned.

**Configure.** See [Read and write timeouts](stdlib/14c-http-server.md#read-and-write-timeouts);
`0` disables a timeout.

**Not covered.** Nothing limits how long a handler runs.

### Connections and concurrency

A flood of requests or connections can exhaust memory or file descriptors.

**Default.** Unlimited: `maxConcurrent` (handlers in flight) and
`maxConnections` (open connections) are `0`. Open WebSockets and streamed
responses are capped at 10000 (`maxStreams`, `503` above it).

**Configure.** Set `maxConcurrent`, `queueSize` and `onOverload` (`"reject"`
answers `503`, `"wait"` holds the request until a slot opens, `"drop"` closes
the connection without a response), and `maxConnections` below the process
file-descriptor limit, on every server that the public internet can reach. A
request takes its `maxConcurrent` slot before its body is read, so the cap
also bounds how many bodies are buffered at once. An `ipBlocklist` (a
`net.IpSet`) drops listed addresses as soon as they connect. See
[Concurrency limits](stdlib/14c-http-server.md#concurrency-limits) and
[Connection blocklist](stdlib/14c-http-server.md#connection-blocklist-1422).

**Not covered.** The standard library has no per-client rate limiter.

### Content types and MIME sniffing

A browser that guesses the type of a response can run text an attacker
reflected into it as HTML or script.

**Default.** A response that sets no `Content-Type` is sent as `text/plain;
charset=utf-8` (strings, streams and other values written as text) or
`application/octet-stream` (bytes, and served files of unknown type). Every
response carries `X-Content-Type-Options: nosniff`.

**Configure.** Set `Content-Type` on the response to send another type. See
[Server request and response objects](stdlib/14c-http-server.md#server-request-and-response-objects).

**Not covered.** A response you label `text/html` is sent as HTML; escape
what goes into it (see [Cross-site scripting](#cross-site-scripting)).

### Header injection

A value containing a line break can add headers of its own to a response or
request.

**Default.** Line breaks in a response header value are sent as spaces, so
they cannot start a new header. A client request with a line break in a
header value fails with `IOError`. The cookie helpers in `web.http` reject
invalid cookie names and values, and `;` or control characters in cookie
attributes.

**Configure.** Nothing to configure. See
[Server request and response objects](stdlib/14c-http-server.md#server-request-and-response-objects)
and [Cookies and repeated headers](stdlib/15-web-router.md#cookies-and-repeated-headers).

**Not covered.** Header values are not otherwise validated; a value you build
from user input is sent as given.

### Spoofed client address, scheme and host

`X-Forwarded-For`, `X-Forwarded-Proto` and `X-Forwarded-Host` are ordinary
request headers that any client can send.

**Default.** They are ignored. `clientIp()`, `scheme()`, `isSecure()` and
`host()` come from the connection.

**Configure.** List your proxies in `trustedProxies` (addresses, CIDR ranges,
or `"private"`). For a connection from a listed proxy, `clientIp()` is the
rightmost `X-Forwarded-For` address that is not itself a trusted proxy, and
the scheme and host come from the rightmost `X-Forwarded-Proto` and
`X-Forwarded-Host` entries, the ones the nearest proxy added. A scheme other
than `http` or `https`, or a host that is not a hostname (letters, digits,
hyphens and underscores), IPv4 address or bracketed IPv6 address with an
optional port, is ignored and the connection's value is kept. See
[Trusted proxies](stdlib/14c-http-server.md#trusted-proxies).

**Not covered.** The standard `Forwarded` header is not read. A proxy missing
from the list makes every client appear to come from the proxy's address.

### Error responses

An error message or stack trace sent to a client can reveal file paths,
queries or credentials.

**Default.** When a handler throws and nothing catches it, the client gets a
generic `500 Internal Server Error` body and the server writes one line naming
the error to stderr. A handler that returns a status outside 100 to 999 gets a
`500` and a log line.

**Configure.** `debug: true` sends the full stack trace in the 500 body; use
it only on your own machine. `GEBLANG_DEBUG=1` writes the full trace to stderr
while clients still get the generic body. See
[Handler errors and debug mode](stdlib/14c-http-server.md#handler-errors-and-debug-mode)
and [Server error logging](stdlib/14c-http-server.md#server-error-logging).

**Not covered.** A response your handler builds is sent as written, including
any error text you put in it. The server log can contain error messages with
sensitive data; protect it accordingly.

### Paths and file serving

A request path such as `/files/../../etc/passwd`, or a symbolic link inside a
served folder, can reach files outside the folder you meant to serve.

**Default.** `req.path` is percent-decoded with `.` and `..` segments
resolved. `req.rawPath` is the path exactly as the client sent it, still
percent-encoded, and should not be used for routing.

A request path holding an encoded slash or backslash (`%2F`, `%5C`), a
literal backslash (`\`), or a segment that decodes to `.` or `..` (`%2E%2E`)
gets `400` with the body `invalid request path` before the handler runs.
Other encoded characters, such as `%20` or UTF-8 sequences, are decoded once
as usual. If a client needs to send a
`/` or `\` inside one value, such as a file name, put the value in the query
string or the body instead.

`web.http.serveFile(path)` serves the file it is given: without the
`root` option, path safety is your program's job. A missing or unreadable file
is a `404` that does not disclose the path. The static file server
(`geblang -m http.server`, `http.server.handler`) binds `127.0.0.1:8000` by
default, answers `404` for request paths with `..` segments and for symbolic
links and Windows junctions that resolve outside its root (an encoded `..`
gets `400` from the server first, as above), and escapes file names in folder
listings.

**Configure.** Pass `{"root": dir}` to `serveFile`: the file is served only
when its real location, after following symbolic links and Windows
junctions, lies inside `dir`; otherwise the answer is `404`. See
[Serving files](stdlib/15-web-router.md#serving-files) and
[Static file server](stdlib/14c-http-server.md#static-file-server).

**Not covered.** The check is made when the request is served. Anyone who can
write inside `root` is trusted: a link created between the check and the read
is followed. Other percent-encoded characters, double encodings included,
are decoded once and reach the handler; a handler that decodes `req.path` or
`rawPath` again, or a proxy in front of the server that decodes before
forwarding, can still produce `..` or `/`. The `400` check applies only to requests the
server receives; a request dict passed to a handler directly, as in tests,
skips it.

### Shared state between requests

**Default.** Each request runs against its own copy of module-level state, so
one request cannot see another request's changes to module variables.

**Configure.** `shareHandler: true` shares one state across requests; see
[Handler isolation](stdlib/14c-http-server.md#handler-isolation-sharehandler).

**Not covered.** Files, databases and other external resources are shared as
usual.

### WebSocket origins

A page on another site can open a WebSocket to your server with the
visitor's cookies (cross-site WebSocket hijacking).

**Default.** An upgrade whose `Origin` names another host is refused with
`403`; a request without an `Origin` header (a non-browser client) is
accepted. Incoming messages are limited to 1 MiB.

**Configure.** `webSocketAllowedOrigins` adds origins, and
`maxWebSocketMessageBytes` changes the message limit; see
[Allowed origins](stdlib/14d-websocket.md#allowed-origins) and
[Message size limit](stdlib/14d-websocket.md#message-size-limit).

**Not covered.** Authenticate the connection in the handler; the origin check
does not identify the user.

## TLS

### Serving HTTPS

**Default.** A server is plain HTTP unless its options carry a `tls` block.
With one, it accepts TLS 1.2 and TLS 1.3 with the Go runtime's default cipher
suites and negotiates HTTP/2. Certificates come from `{cert, key}` (PEM),
`{selfSigned: true}` (an in-memory certificate for local development) or
`{autoCert: host}`, which obtains certificates through ACME only for the
listed hosts and keeps them in an owner-only per-user cache directory; the
server refuses to start when there is no per-user cache directory and no
`autoCertCacheDir`.

**Configure.** `minVersion: "1.3"` in the `tls` block refuses clients that
offer only TLS 1.2; any value other than `"1.2"` or `"1.3"` raises
`ValueError`. `clientCa` and `clientAuth` (`"require"` or `"optional"`) turn
on mutual TLS, and `req.clientCert()` returns the verified certificate. A
key the `tls` block does not accept raises `ValueError`, so a misspelled
`minVersion` or `clientCa` stops the server from starting. See
[TLS (HTTPS)](stdlib/14c-http-server.md#tls-https),
[Mutual TLS](stdlib/14c-http-server.md#mutual-tls-server-side-client-certificates)
and [Automatic certificates](stdlib/14c-http-server.md#automatic-certificates-acme--lets-encrypt).

**Not covered.** Cipher suites cannot be chosen. The server does not redirect
plain HTTP to HTTPS or send `Strict-Transport-Security`; do both in your
program or at a proxy.

### Connecting over TLS

**Default.** HTTP clients verify certificates against the system trust store
and accept TLS 1.2 or later.

**Configure.** The client `tls` block takes `caCerts`, `caCertsOnly`,
`clientCert`, `clientKey`, `serverName` (the name the certificate must match
when it differs from the URL host), `minVersion` (`"1.2"` or `"1.3"`) and
`verify`;
`verify: false` turns checking off and is for testing only. It is accepted by
`http.newClient`, `http.requestWithOptions`, `http.requestStream` and the
options dict of `http.get`, `http.post`, `http.postJson` and `http.request`.
The `tls` settings of `net.connectTcp`, `net.dial`, `sockets.dial` and
`redis.connect`, and the dict form of `tls` or `startTLS` in `smtp.send`, take
`minVersion` too. Each of these `tls` dicts raises `ValueError` for a key it
does not accept. See [TLS (HTTPS)](stdlib/14c-http-server.md#tls-https) and
[Encryption](stdlib/15-mailer-smtp.md#encryption).

**Not covered.** A PostgreSQL connection uses `sslmode=prefer` unless the URL
says otherwise, which falls back to plaintext; set `sslmode=verify-full` (see
[Database URLs](stdlib/16-data-stores/01-database.md#database-urls)).

## Outbound requests

### Server-side request forgery

A URL taken from a user can point a server at loopback services, cloud
metadata endpoints or the internal network.

**Default.** Off: HTTP calls connect to any address.

**Configure.** `blockPrivateNetworks: true` refuses connections to loopback,
private, link-local, shared, multicast, unspecified and other non-public
addresses. It is accepted by `http.newClient`, `http.requestWithOptions`
(and `async.http.requestWithOptions`), `http.requestStream` and the options
dict of `http.get`, `http.post`, `http.postJson` and `http.request`. The
check runs on the address each connection dials, after name resolution, so
it covers every redirect. Through a proxy, the client resolves the target and
refuses a non-public address before sending the request. HTTP request
functions raise `ValueError` for an option key they do not accept, so a
misspelled `blockPrivateNetworks` fails instead of being ignored. See
[Client configuration](stdlib/14-http-net.md#client-configuration).

**Not covered.** When requests go through an HTTP proxy, the private-network
check uses the program's own DNS resolution and the proxy resolves the name
again, so a name that changes address between the two lookups is not caught.
Other network
calls have no such option, including the request builder, `http.fetchAll`,
`http.getAll`, `http.fetchStream`, the other `async.http` functions,
`websocket.connect`, `sockets`, `ssh`, `smtp`, `mailer`, `redis`, the
`messaging` brokers, the `llm` providers, the `mcp` HTTP transport and the
metrics, tracing and syslog exporters; check the address yourself before
passing a user's URL to them.

### Credentials on redirects and proxies

**Default.** A client follows up to 10 redirects. Once a redirect leaves the
first request's scheme, host and port, every header except `Accept`,
`Accept-Language`, `Content-Type`, `Referer` and `User-Agent` is removed, so
an `Authorization` header is not sent to another site. Every client and
module-level call uses the `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY`
environment variables. A whole request times out after 30 seconds, and a
response body over 64 MiB raises `IOError`.

**Configure.** `followRedirects`, `proxy`, `proxyFromEnv`, `timeoutMs`,
`connectTimeoutMs`, `readTimeoutMs` and `maxResponseBytes`; see
[The Response object](stdlib/14-http-net.md#the-response-object) for
redirects,
[Client configuration](stdlib/14-http-net.md#client-configuration) and
[Proxies and connection control](stdlib/14-http-net.md#proxies-and-connection-control).

**Not covered.** Whoever controls the process environment controls the proxy
unless you set `proxyFromEnv: false`.

## Cross-site scripting

Text from a user rendered into a page as markup can run script in other
visitors' browsers.

**Default.** The `template` module escapes each value for the context it is
written in: HTML text, attribute, URL or script. A URL value with a scheme
other than `http`, `https` or `mailto`, such as `javascript:alert(1)` in an
`href`, is replaced with `#ZgotmplZ`. There is no way to mark a data value as
trusted HTML. `template.Engine` refuses template names that are empty,
absolute or leave its directory. `markdown.renderHtml` escapes raw HTML in
its source and empties `javascript:`, `vbscript:`, `file:` and `data:` links
(`data:` images of common types are kept).

**Configure.** `encoding.htmlEscape` escapes `<`, `>`, `&`, `'` and `"` for
HTML text and quoted attributes. `encoding.sanitizeHtml` removes scripts,
event handlers and unsafe links from untrusted HTML. `{"unsafe": true}` makes
`markdown.renderHtml` pass raw HTML through. See
[Template source and HTML data](stdlib/09-text.md#template-source-and-html-data),
[Directory-backed templates](stdlib/09-text.md#directory-backed-templates),
[Untrusted input](stdlib/09-text.md#untrusted-input) and
[Encoding](stdlib/10-bytes.md#encoding).

**Not covered.** Template source is trusted: markup in it is emitted as
markup, so never build template source from user input. `encoding.htmlEscape`
does not check URL schemes; a `javascript:` URL escaped with it still runs
when clicked. A `template.Engine` directory may contain symbolic links, which
are followed. A program that calls `encoding.sanitizeHtml` cannot be built
with the experimental `geblang build --native`. Response headers that limit
script, such as `Content-Security-Policy`, are your program's job.

## Injection

### SQL

**Default.** Values passed as parameters (`?` positional, `:name` named) are
sent separately from the SQL text as prepared-statement parameters on
PostgreSQL, MySQL and SQLite; they are never interpolated. Each value of a
connection options dict is passed to the driver as one value.

**Configure.** See [Query parameters](stdlib/16-data-stores/01-database.md#query-parameters).

**Not covered.** Table and column names cannot be parameters and there is no
identifier-quoting helper: map names that come from a request through an
allow-list. SQL text you build by concatenation is injectable.

### Commands

**Default.** `sys.run(command, args)`, `process.run` and `proc.spawn` run the
program directly with the argument list; no shell is involved, so shell
metacharacters in an argument have no effect. `sys.shell` and `process.shell`
run the string you give through a shell (`/bin/sh -c` on Unix).

**Configure.** See [Running subprocesses](stdlib/02-sys.md#running-subprocesses).

**Not covered.** Never pass user input to `sys.shell`. An argument that starts
with `-` is still read as an option by many programs; put `--` before
user-supplied arguments where the program supports it.

### Log lines

**Default.** The `log` module writes each entry as one JSON object per line,
so line breaks in a message or field are escaped and a logged value cannot
add an entry of its own.

**Configure.** Nothing to configure. See [Logging](stdlib/17a-logging.md).

**Not covered.** Text you write to standard output or a file yourself, with
`io.println` for example, is written as given.

### Paths

**Default.** `path.real` resolves symbolic links and Windows junctions, so a
containment check on its result is not fooled by a link.

**Configure.** [Absolute and relative paths](stdlib/03-path.md#absolute-and-relative-paths)
shows an `isInside(root, requested)` check built from `path.real` and
`path.rel`.

**Not covered.** There is no built-in safe-join helper. A file can change
between a check and its use; anyone who can write inside the folder can
replace a checked file with a link.

### Archives

An archive entry named `../../etc/cron.d/x`, an absolute path or a link can
write outside the extraction folder (zip slip), and a small archive can
expand to terabytes.

**Default.** `archive.extract` refuses absolute, drive-letter, backslash,
`..` and non-canonical names, names Windows would alias (a trailing `.` or
space, `:`, and device names such as `CON` or `LPT1` with any extension) on
every platform, symbolic and hard link entries, and paths through an existing
link or junction. It stops at 10000 entries, 64 MiB per entry and 512 MiB in
total, counting the bytes actually written, does not overwrite existing files
and writes owner-only modes.

**Configure.** `maxEntries`, `maxEntryBytes`, `maxTotalBytes`, `overwrite` and
`filter`; see [Archives](stdlib/10-bytes.md#archives).

**Not covered.** The readers that return entries in memory report each name
as stored; check the entry's `safeName` field before using a name as a path.

### File names from clients

**Default.** `web.parseMultipart` upload file names and `mailparse`
attachment names are decoded from RFC 2047 encoded words (such as
`=?UTF-8?Q?..=2Fx?=`) and then reduced to their base name, so they carry no
directory part. Control characters (C0 including CR, LF and tab, DEL and C1)
and the bidi override and isolate characters U+202A to U+202E and U+2066 to
U+2069 are removed. A name in a charset that cannot be decoded throws.

**Configure.** See [Native web](stdlib/15-web-router.md#native-web) and
[Parsing received mail](stdlib/15-mailer-smtp.md#parsing-received-mail).

**Not covered.** A base name can still clash with an existing file, be a
reserved name on Windows, or claim a type its content does not have; choose
the stored name yourself and check the content.

### MCP resource paths and mail headers

**Default.** An MCP resource template `{name}` value that decodes to a `.` or
`..` segment, a leading `/` or drive letter, a `\` or NUL does not match.
SMTP messages refuse addresses that contain a line break and replace line
breaks in the subject with spaces, so a value cannot add a header.

**Configure.** See [Resources](stdlib/41-mcp.md#resources) and
[Low-level SMTP](stdlib/15-mailer-smtp.md#low-level-smtp).

**Not covered.** A `{+name}` template value may span several segments,
including `..`; check it before using it as a file path.

## Cookies, sessions and CSRF in the web modules

**Default.** `web.http.withCookie` adds `SameSite=Lax`. The signed-cookie
session (`web.session.withSession`) and the session stores set `HttpOnly`,
`SameSite=Lax`, and `Secure` when the request passed to them is HTTPS.
Session ids come from `secrets.randomHex(32)`, and a store never adopts an id
a client chose; the encrypted cookie store uses AES-256-GCM with key rotation
and refuses payloads over 4096 bytes. `web.auth.verifyCsrf` accepts a request
only when a signed, unexpired token in the cookie matches the `X-CSRF-Token`
header or `_csrf` form field, compared in constant time.
`web.middleware.securityHeaders()` adds `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY` and
`Referrer-Policy: strict-origin-when-cross-origin`.
`web.middleware.corsCredentials` refuses the origin `*`.

**Configure.** See [Sessions, Auth, Cache](stdlib/15-web-router.md#sessions-auth-cache),
[Session cookie options](stdlib/15-web-router.md#session-cookie-options) and
[Middleware](stdlib/15-web-router.md#middleware).

**Not covered.** A session cookie set without passing the request gets no
`Secure` default. CSRF checks run only where you call them. Encrypted cookie
sessions cannot be revoked before they expire. The security headers
middleware sends no `Content-Security-Policy` or `Strict-Transport-Security`.

## Capabilities

### Privileged operations

Some modules can load native code, signal other processes or drive a
browser, which a script should not do unless its operator says so.

**Default.** Denied. Each gated call throws `PermissionError`:
`ffi.dlopen` and the FFI memory and symbol functions, local ONNX inference,
`process.setuid`, `process.setgid`, `process.kill(pid)` and
`process.signal(pid, name)` on an arbitrary process, and headless-browser
automation.

**Configure.** Launch flags `--allow-ffi <path or glob>` (repeatable),
`--allow-onnx`, `--allow-process-control` and `--allow-browser`, or a
`permissions:` block in the nearest `geblang.yaml`. For `geblang run` and
`geblang build`, the block applies only when the script or build entry lies
inside one of the project's module roots (`source`, the `paths` entries, or
the manifest's directory when `source` is not set); for `geblang test`, a
test file anywhere under the manifest's directory also qualifies, and each
test file gets only the launch flags plus its own manifest's grants. The
manifest must not be a symbolic link, and on Unix it must also be owned by
the user running Geblang and not writable by its group or by others.
Otherwise Geblang prints one warning naming the manifest and the reason
(`warning: ignoring the permissions block of <file>: <reason>`), and the
program runs without those grants, so a `geblang.yaml` in a parent folder
such as `/tmp` or your home directory grants nothing to a stray script. To
grant a capability to such a script, move it inside one of the project's
module roots or pass the matching `--allow-*` flag. `geblang doctor` reports what the block
grants in the current directory, or why it is ignored. A built binary
carries the capabilities chosen at build time, runs with no flags and never
reads a `geblang.yaml` at run time. See
[Privileged operations](stdlib/02-sys.md#privileged-operations),
[Capability gating](stdlib/22-ffi.md#capability-gating) and
[Capabilities in built binaries](13-bundling.md#capabilities-in-built-binaries).

**Not covered.** These gates are not a sandbox: they never cover file, network
and subprocess access, and a script can still run `kill` through `sys.run`.
[Restricted mode](#restricted-mode) covers those.

### Restricted mode

Restricted mode (1.55.0) runs a program without the functions that reach
outside it: files, the network, other processes, environment variables and
details of the host.

**It is a filter, not a sandbox.** It limits which functions a program can
call. It is not by itself a safe way to run hostile code: the program still
runs inside the Geblang process with that process's rights, so a bug in the
runtime could let it out. Memory, CPU and running time are not limited unless
you set [resource limits](#resource-limits) as well. For code you do not trust,
also use operating-system isolation: a separate user or container with no
network, no writable files, and memory, CPU and time limits of its own.

**Default.** Off. Without the flag, the manifest key or the environment
variable below, nothing changes.

**Configure.** Pass `--restrict pure`, the only preset, to `geblang run`,
`geblang -m`, `geblang repl`, `geblang test`, `geblang check` or
`geblang build`. Give single groups back with `--grant`, which may be repeated:

```sh
geblang run --restrict pure report.gb
geblang run --restrict pure --grant env --grant fs report.gb
cat data.txt | geblang run --restrict pure --grant stdin report.gb
```

| Group | Gives back |
|---|---|
| `fs` | Files and directories, standard input, prompts and progress output, `embed`, bundled resources, templates loaded from files, archives, images |
| `stdin` | Reading the program's own standard input: `io.stdin`, `io.stdinReadLine`, `io.stdinReadAll`, `io.readLine`, `io.readLines` and the `cli` prompts. No files and no redirection. `fs` includes it |
| `net` | HTTP, sockets, WebSockets, mail and message brokers |
| `process` | Running and inspecting processes, and signals. The operations that need `--allow-process-control` stay denied |
| `env` | Environment variables |
| `host-info` | Working directory, home and temporary directories, host and user names, process ids, CPU count, memory and CPU figures, `uuid.v1` |

A function that crosses two groups needs both: `db` and SFTP need `fs` and
`net`, and so do an HTTP request body, a mail attachment and a certificate
cache that name a file. Granting `process` or `fs` gives up most of the
protection, because the program can then start another program or change files
that others run.

Everything else works as usual: the language, classes, printing, collections,
text, dates, numbers, data formats, hashing and tasks. There is no group for
tasks because they are always allowed.

A denied function throws `PermissionError` when it is called, however the
program got hold of it. A module that is denied as a whole throws when it is
imported, and so does a standard library module that imports one:

```gb
import io;
import sys;

try {
    io.println(io.readText("/etc/hostname"));
} catch (PermissionError e) {
    io.println(e.message);
    # io.readText is not available in restricted mode (pure)
}

if (sys.restricted()) {
    io.println("running without host access");
}
```

`sys.restricted()` returns `true` in restricted mode and `false` otherwise.

Restricted mode can also be asked for without the flag:

- `restrict:` in the nearest `geblang.yaml`. It holds `preset` and, if wanted,
  [`limits`](#resource-limits); any other key is an error. It counts even where
  the
  [`permissions:` block](#privileged-operations) of the same file would be
  ignored.

  ```yaml
  restrict:
    preset: pure
  ```

- `GEBLANG_RESTRICT=pure` in the environment.

The strictest request wins. The manifest and the environment can turn
restricted mode on but never off, and when either asks for it, the `--grant`
flags are ignored with a warning. An unknown preset or group is an error and
the program does not start; so is an empty `GEBLANG_RESTRICT`.

In restricted mode:

- The `--allow-*` flags are an error, and the manifest's `permissions:` block
  is ignored with a warning.
- `embed(...)` is a compile error unless `fs` is granted.
- `GEBLANG_PATH` is ignored. Imports are still read from the program's own
  folders, its packages and the standard library.
- The bytecode cache is neither read nor written, so a program with many
  modules starts more slowly.
- `test` can be imported only under `geblang test`, and `test.mock` cannot
  replace a denied function.

`geblang check --restrict pure` reports denied imports and direct calls as
errors. A function reached through a variable or by reflection is refused only
when the program runs.

`geblang build --restrict pure` puts the mode, with its grants, into the
binary. `GEBLANG_RESTRICT` can tighten a built binary; nothing can loosen it.
See [Restricted binaries](13-bundling.md#restricted-binaries).

`geblang serve`, `geblang worker`, `geblang build --serve` and
`geblang build --native` do not support restricted mode. They stop with an
error when it is asked for, also by the manifest or the environment.

**Not covered.** A restricted program can still read the script and modules it
is made of, print, read its arguments, and see its own source paths through
reflection and stack traces. It can tell the time, so it can measure how long
things take.

### Resource limits

Limits (1.55.0) end a program that uses too much. They work with or without
restricted mode.

**They do not make hostile code safe to run**, with restricted mode or without
it. They are enforced inside the Geblang process, so a bug in the runtime could
defeat them. For code you do not trust, set the limits of a container or of the
operating system too.

**Default.** None, except the fixed call depth of 10000 and the
[size limits](#other-bounded-inputs) on single values.

**Configure.** Pass any of these to `geblang run`, `geblang -m`,
`geblang repl`, `geblang test` or `geblang build`, which puts them in the
binary:

```sh
geblang run --restrict pure --max-time 5s --max-memory 128M report.gb
```

| Flag | Limits | When it is reached |
|---|---|---|
| `--max-time <duration>` | Time since the start, including loading and compiling, such as `5s` or `500ms` | Exit code 120, `geblang: time limit exceeded (5s)` |
| `--max-cpu <duration>` | Processor time, added up over all threads | Exit code 121, `geblang: CPU time limit exceeded (3s)` |
| `--max-memory <size>` | Memory the runtime holds, such as `128M` or `1G` | Exit code 122, `geblang: memory limit exceeded (128M)` |
| `--max-output <size>` | Bytes written to standard output and standard error together | Exit code 123, `geblang: output limit exceeded (64K)` |
| `--max-tasks <n>` | Tasks whose code runs or waits at the same time | `await` on the task that was one too many throws `LimitError` |
| `--max-depth <n>` | Nested calls; at most 10000 | `FatalError`, as at the fixed limit |
| `--max-value <size>` | One value that a single operation builds from a size or a count; at most `1G` | `ValueError` |

Sizes take `K`, `M` or `G`, counted in 1024s. A limit must be above zero.

The first four end the program at once. The line in the table is the last thing
on standard error. The program cannot catch them, and `finally` blocks, deferred
calls and destructors do not run. A program can end with one of these codes
itself (`sys.exit(120)`), so look for the line too.

The nearest `geblang.yaml` can set limits next to the preset:

```yaml
restrict:
  preset: pure
  limits:
    time: 5s
    cpu: 3s
    memory: 128M
    output: 64K
    tasks: 16
```

The keys are the flag names without `--max-`. When a limit is given more than
once, the lowest value counts, so the manifest cannot raise a limit from the
command line or the other way round.

How firm each limit is:

- **Time and output** are exact in effect: the program stops at the time, and
  not one byte more than the limit is written. If nobody reads the program's
  output, the exit can take up to two seconds longer. Output counts what is
  written to standard output and standard error through `io`, `log`, `cli` and
  error reports, and not what goes around them: a program with file access that
  opens a path such as `/dev/stdout` or `/proc/self/fd/1`, also when it then
  prints or logs to that file, or a native library that prints.
- **CPU time** is measured every few milliseconds. On Linux the kernel also
  kills the process two to three seconds past the limit if it did not stop by
  itself; it then ends with signal 9 (exit code 137 in a shell) and prints
  nothing. macOS, other Unix systems and Windows have the first part only.
  Elsewhere `--max-cpu` is refused with an error.
- **Memory is best effort.** It is measured every few milliseconds, so the
  program can go over the limit for a moment, and one operation that needs a
  lot at once can take it before the check sees it. On Linux a restricted
  program without the `process` group also gets a kernel ceiling of 16 times
  the limit plus 1 GiB. An allocation that the kernel refuses, for this or any
  other reason, ends the program with exit code 2 and a Go `out of memory`
  report instead of the line above. Memory that a native library loaded with
  FFI takes is not counted. Allow 20 to 30 MB for the runtime itself.
- **Call depth** ends most runaway recursion with a `FatalError`. On the
  evaluator (`--disable-vm`), thousands of calls that are each made from deep
  inside a nested expression can use up the process's 1 GB stack first, which
  ends it with exit code 2 and a Go `stack overflow` report. With
  `--max-memory` the memory limit ends such a program instead.
- **Tasks**: `async.sleep` and `async.timeout` are timers and do not count. A
  cancelled task counts until its code has stopped.
- **Values**: `--max-value` covers `repeat`, `replace`, `join`, padding, format
  widths, `list.fill`, `range(...).toList()`, `ndarray` sizes and template
  output. Joining strings with `+`, adding to a collection and
  other steps are left to the memory limit. `--max-memory` lowers this limit to
  its own value.

Limits cover the Geblang process only. Processes that the program started are
neither measured nor stopped.

`geblang test` applies the limits to the whole run and names the test file that
was running. With `--jobs` the time limit covers the whole run and each file
gets the other limits to itself; a file that reaches one is reported as failed,
the other files still run, and the exit code is that of the limit.

`geblang serve`, `geblang worker`, `geblang check`, `geblang build --serve` and
`geblang build --native` refuse the flags. `geblang check` accepts limits in
the manifest and does not use them, because it does not run the program. The
debugger prints that it does not apply them.

## Secrets and cryptography

### Random values

**Default.** `secrets.randomBytes`, `randomHex`, `randomBase64` and
`randomInt` use the operating system's secure random source. The `random`
module is a seedable generator for simulations and tests, not for tokens or
keys.

**Configure.** See [Secure random values](stdlib/12a-secrets-random.md#secure-random-values)
and [random vs secrets](stdlib/12a-secrets-random.md#random-vs-secrets-which-one-do-i-use).

### Comparing secrets

**Default.** `==` on strings stops at the first difference, so its timing can
reveal how much of a guessed token was right.

**Configure.** Compare tokens, signatures and API keys with
`secrets.constantTimeEqual(a, b)`, whose timing does not depend on where the
values differ or on their lengths. See
[Constant-time comparison](stdlib/12a-secrets-random.md#constant-time-comparison).

### Password hashing

**Default.** `crypt.passwordHash` produces an Argon2id hash with memory 65536
KiB, time 3 and parallelism 4 and a random 16-byte salt. bcrypt is available
as an option and raises `ValueError` for a password over 72 bytes instead of
truncating it. Creating a hash above argon2 memory 262144 KiB, time 16 or
parallelism 16, or bcrypt cost 16, raises `ValueError`. `crypt.passwordVerify`
returns `false` for a malformed hash and, without computing it, for a stored
hash above those limits, so a crafted hash cannot make verification allocate
gigabytes. `crypt.argon2idVerify` and `crypt.bcryptVerify` apply the same
limits.

**Configure.** See [Password hashing](stdlib/12-security.md#password-hashing).

**Not covered.** Password length and strength rules, breached-password checks
and limiting guesses are your program's job.

### Signed tokens (JWT)

A verifier that trusts the token's own `alg` header can be tricked into
accepting an unsigned token, or one signed with a public key used as an HMAC
secret.

**Default.** `crypt.jwtVerify` returns `null` for any failure. The `none`
algorithm is refused for signing and for verification unless `allowedAlgs`
lists it. The accepted algorithms are pinned to the key's type: a PEM
public key never verifies an HS token, and `opts.allowedAlgs` can only narrow
that family, never widen it. `exp` and `nbf` are checked with no leeway.
`iss` and `aud` are checked only when you pass `issuer` or `audience`.
`crypt.jwtSign` raises `ValueError` for an empty HMAC secret or a PEM key used
as one, and `jwtVerify` returns `null` for an HS token when the secret is
empty. RSA keys must be 2048 to 8192 bits. A token with a `crit` header is
refused, and a JWK whose `use` is not `sig` is skipped.

**Configure.** `allowedAlgs`, `leewaySeconds`, `issuer`, `audience` and JWKS
key selection. Any other option key, or an empty `issuer` or `audience`,
raises `ValueError`; `crypt.jwtSign` likewise accepts only `alg`,
`allowedAlgs` and `kid`. See
[Algorithm-confusion defence](stdlib/12-security.md#algorithm-confusion-defence),
[Expiry and not-before](stdlib/12-security.md#expiry-and-not-before),
[Issuer and audience](stdlib/12-security.md#issuer-and-audience) and
[Why verification failed](stdlib/12-security.md#why-verification-failed-cryptjwtverifydetailed).

**Not covered.** Any non-empty HMAC secret is accepted; use a long random one
(for example 32 bytes from `secrets.randomBytes`). Claims other than `exp`,
`nbf`, `iss` and `aud` (such as `sub` or `jti`) are not checked. Revoking
tokens before they expire is your program's job.

### Encryption

**Default.** `crypt` offers AES-256-GCM and XChaCha20-Poly1305, both
authenticated: a changed ciphertext fails with `authentication failed`
instead of decrypting to altered data.

**Configure.** See [Symmetric encryption](stdlib/12-security.md#symmetric-encryption).

**Not covered.** Key storage and rotation are your program's job; read keys
with `secrets.requireEnv` or `secrets.readFile` (see
[Reading secrets](stdlib/12a-secrets-random.md#reading-secrets)) rather than writing
them into source.

## Packages and the toolchain

### Dependencies

**Default.** `geblang install` checks out exactly the commit recorded in
`geblang.lock`, and refuses a lock file it cannot parse or an entry that is
not a full commit id. Dependency names that could leave `vendor/` and `git`
values starting with `-` are rejected. A fetched package's `source`, `paths`,
`path` dependencies, workspace members, `vendor/<name>` git dependencies and module files must resolve inside
the package, following symbolic links and Windows junctions; importing from a
package that breaks this fails with an `is outside the package` error, and
install refuses a fetched package whose `geblang.lock`, `vendor` or
`vendor/<name>` is a link. A `stdlib/` folder in the working directory never
replaces the bundled standard library.

**Configure.** Commit `geblang.lock`; `geblang install --update` re-pins. See
[Dependencies](07a-packages.md#dependencies).

**Not covered.** Integrity rests on git commit ids; packages are not signed,
and `git` runs with your own git configuration. A dependency's code runs with
the same rights as your program.

### Bytecode cache and built programs

**Default.** Compiled bytecode is cached per user in a directory only that
user can use, and each entry carries a MAC under a per-user key, bound to the
source file's real path, so a planted or copied entry is not run. A cache
directory that another user owns or can write to is never used. A built
program extracts its bundle into a private directory (mode `0700`) and refuses
an entry that would leave it.

**Configure.** `geblang cache clean`; see
[Bytecode cache](16-deployment.md#bytecode-cache) and
[Private extraction directories](13-bundling.md#private-extraction-directories).

## Debugging and editor servers

**Default.** `geblang dap` and `geblang lsp` speak over standard input and
output. In TCP mode they refuse wildcard bind addresses such as `0.0.0.0` and
`::`. On every transport they accept only `Content-Length` and
`Content-Type` header lines of up to 4 KiB (so a web page cannot send them
requests through a browser) and refuse bodies over 64 MiB. `GEBLANG_PPROF`
refuses a wildcard address such as `:6060`.

**Configure.** See [IDE server transports](12-tooling-examples.md#ide-server-transports),
[WSL2 setup](14-vscode-extension.md#wsl2-ubuntu-on-windows)
and [Where a program spends its time](16-deployment.md#where-a-program-spends-its-time).

**Not covered.** TCP clients of the editor servers are not authenticated, and
the debug adapter can evaluate code: anyone who can reach the port can run
code as you. The profiling endpoint has no authentication either. Keep both
on loopback or behind a tunnel.

## See also

- [Production checklist](16-deployment.md#production-checklist)
- [Cryptography](stdlib/12-security.md) and [Secrets and secure random values](stdlib/12a-secrets-random.md)
