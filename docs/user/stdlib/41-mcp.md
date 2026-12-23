# mcp

<!-- doctest:strict -->

`import mcp` builds [Model Context Protocol](https://modelcontextprotocol.io)
servers and clients. A server offers tools, resources and prompts to an AI
application; a client connects to any MCP server and can hand its tools to an
`llm` conversation.

A tool is an ordinary typed function. Its input schema comes from the
parameter types and its description from the doc comment, the same way `llm`
tools are described. Servers speak both current protocol revisions: the
stateless `2026-07-28` revision, and the `2025-11-25` revision with its
`initialize` handshake, chosen per client. They serve over stdio or Streamable
HTTP.

## A first server

`mcp.server(opts)` creates a server; `server.tool(fn)` registers a tool.
`mcp.connectTo(server)` connects a client in the same process, sending every
message through JSON exactly as a real transport would, which is how the
examples on this page run and how tests can drive a server.

<!-- doctest:run -->
```gb
import io;
import mcp;

/**
 * Add two numbers.
 * @param a The first number.
 * @param b The second number.
 */
func add(int a, int b): int {
    return a + b;
}

let server = mcp.server({"name": "calculator", "version": "1.0.0"});
server.tool(add);

let client = mcp.connectTo(server);
let tool = client.tools()[0];
io.println(tool["name"] + ": " + tool["description"]);
io.println(tool["inputSchema"]);
let result = client.callTool("add", {"a": 2, "b": 3});
io.println(result["content"]);
io.println(result["structuredContent"]);
```

```text
add: Add two numbers.
{"type": "object", "properties": {"a": {"type": "integer", "description": "The first number."}, "b": {"type": "integer", "description": "The second number."}}, "required": ["a", "b"], "additionalProperties": false}
[{"type": "text", "text": "5"}]
5
```

| `mcp.server` option | Meaning |
|---------------------|---------|
| `name` | Required. The server's name, sent to clients |
| `version` | The server's version (default `"0.0.0"`) |
| `title` | A display name |
| `instructions` | Text telling the model how to use the server |
| `ttlMs`, `cacheScope` | How long and how widely clients may cache list results (default 300000 and `"public"`) |

## Tools

`server.tool(fn, opts)` registers `fn`. Parameters become the input schema
as `llm.tools` describes them: `int` is `integer`, `decimal` and `float` are
`number`, `?T` and defaults are optional, classes become nested objects, and
`@param` lines describe each parameter. The tool's name is the function's
name. `opts` may set `name`, `title`, `description`, `annotations` (such as
`{"readOnlyHint": true}`), `icons` and `outputSchema`. `server.tool` returns
the server, so registrations chain. Registering two tools with one name is an
error.

Arguments are checked against the schema before the function runs, then
converted to the declared types. A call with invalid arguments, or a function
that throws, comes back as a result with `isError: true` and the message as
its text, so the model can correct itself; it is not a protocol error.

What the function returns decides the result:

- A `string` becomes one text block.
- A dict, list, number, bool or class instance becomes `structuredContent`
  and the same value as JSON text.
- A declared return type that is a class or a `dict` gives the tool an
  `outputSchema`. Class fields are all required; a `?T` field may be null.
- `mcp.result(...)` returns content blocks of your choice.

<!-- doctest:run -->
```gb
import io;
import mcp;

class Forecast {
    string city;
    int highC;
    ?string note;

    func Forecast(string city, int highC, ?string note = null) {
        this.city = city;
        this.highC = highC;
        this.note = note;
    }
}

/** Today's forecast for a city. */
func forecast(string city): Forecast {
    if (city == "Atlantis") {
        throw RuntimeError("no forecast for ${city}");
    }
    return Forecast(city, 21);
}

/** Echo a greeting. */
func greet(string name): string {
    return "Hello, ${name}!";
}

let server = mcp.server({"name": "weather"}).tool(forecast).tool(greet);
let client = mcp.connectTo(server);

io.println(client.tools()[0]["outputSchema"]);
let sunny = client.callTool("forecast", {"city": "Lisbon"});
io.println(sunny["structuredContent"]);
io.println(sunny["content"][0]["text"]);
io.println(client.callTool("greet", {"name": "Ada"})["content"]);
let failed = client.callTool("forecast", {"city": "Atlantis"});
io.println("${failed["isError"]} ${failed["content"][0]["text"]}");
let invalid = client.callTool("forecast", {"city": 7});
io.println("${invalid["isError"]} ${invalid["content"][0]["text"]}");
```

```text
{"type": "object", "properties": {"city": {"type": "string"}, "highC": {"type": "integer"}, "note": {"type": ["string", "null"]}}, "required": ["city", "highC", "note"], "additionalProperties": false}
{"city": "Lisbon", "highC": 21, "note": null}
{"city":"Lisbon","highC":21,"note":null}
[{"type": "text", "text": "Hello, Ada!"}]
true no forecast for Atlantis
true invalid arguments for forecast: city must be string, got integer
```

A field declared with a type alias is reflected with the alias name (see
[Reflection](../17-reflection.md)), so a class with such a field gets no
`outputSchema`; its results still carry `structuredContent`. Pass
`outputSchema` in `opts` to describe it yourself. Under the `2025-11-25`
revision only a dict result becomes `structuredContent`, since that revision
requires an object there.

### Custom content

`mcp.result(content, opts)` sends the blocks you build with `mcp.text(text)`,
`mcp.image(bytes, mimeType)` (base64-encoded for you) and
`mcp.resourceLink(uri, name, opts)`; any other block is a dict in the MCP
content shape, such as `{"type": "audio", "data": ..., "mimeType": ...}`.
`opts` may set `structuredContent` and `isError`.

<!-- doctest:run -->
```gb
import bytes;
import io;
import mcp;

/** Render a chart. */
func chart(string title): mcp.ToolResult {
    return mcp.result(
        [
            mcp.text("Chart: ${title}"),
            mcp.image(bytes.fromString("PNG..."), "image/png"),
            mcp.resourceLink("charts://${title}", title, {"mimeType": "image/png"}),
        ],
        {"structuredContent": {"title": title, "points": 3}}
    );
}

let client = mcp.connectTo(mcp.server({"name": "charts"}).tool(chart));
for (block in client.callTool("chart", {"title": "sales"})["content"] as list<any>) {
    io.println(block);
}
```

```text
{"type": "text", "text": "Chart: sales"}
{"type": "image", "data": "UE5HLi4u", "mimeType": "image/png"}
{"type": "resource_link", "uri": "charts://sales", "name": "sales", "mimeType": "image/png"}
```

## The request context

A parameter typed `mcp.Context` is filled in by the server and left out of the
input schema. Through it a handler reports progress, sends log messages, and
notices cancellation:

| Member | Meaning |
|--------|---------|
| `progress(done, total = null, message = null)` | Sends a progress notification when the client asked for progress; `done` must grow with each call |
| `log(level, data, logger = null)` | Sends a log message when the client asked for `level` or a less severe one. Levels are `debug`, `info`, `notice`, `warning`, `error`, `critical`, `alert` and `emergency` |
| `cancelled()` | Whether the client cancelled the request; check it between steps of long work |
| `meta` | The request's `_meta` dict |
| `auth` | What the HTTP `authenticate` hook returned for the caller, or null |

<!-- doctest:run -->
```gb
import async;
import io;
import mcp;

/** Import records in batches. */
func importRecords(int count, mcp.Context ctx): string {
    ctx.log("info", "importing ${count} records", "importer");
    for (batch in 1..count) {
        if (ctx.cancelled()) {
            return "stopped";
        }
        ctx.progress(batch, count, "batch ${batch}");
        await async.sleep(1);
    }
    ctx.log("debug", "this is below the requested level");
    return "imported ${count}";
}

let client = mcp.connectTo(mcp.server({"name": "importer"}).tool(importRecords));
io.println(client.tools()[0]["inputSchema"]);
let result = client.callTool("importRecords", {"count": 3}, {
    "onProgress": func(dict<string, any> p): void {
        io.println("progress ${p["progress"]}/${p["total"]}: ${p["message"]}");
    },
    "onLog": func(dict<string, any> m): void {
        io.println("${m["level"]} [${m["logger"]}] ${m["data"]}");
    },
    "logLevel": "info",
});
io.println(result["content"][0]["text"]);
```

```text
{"type": "object", "properties": {"count": {"type": "integer"}}, "required": ["count"], "additionalProperties": false}
info [importer] importing 3 records
progress 1/3: batch 1
progress 2/3: batch 2
progress 3/3: batch 3
imported 3
```

## Resources

`server.resource(uri, fn, opts)` serves a fixed resource. `fn` takes no
arguments (or only an `mcp.Context`) and returns a string (sent as text),
`bytes` (sent as a base64 `blob`, `application/octet-stream` unless
`mimeType` says otherwise) or any other value (sent as JSON,
`application/json`). `opts` may set `name` (default: the URI), `title`,
`description`, `mimeType`, `annotations` and `icons`.

`server.resourceTemplate(uriTemplate, fn, opts)` serves every URI that
matches a template. `{name}` matches one path segment and `{+name}` may span
several; matched values are percent-decoded and passed to the parameter of
the same name, which must be a `string`. A `{name}` value that decodes to text
with a `.` or `..` segment, a leading `/` or drive letter (`C:`), a `\` or a
NUL character does not match, so `customers://..%2Fsecret` is not found;
`customers://a%2Fb` still matches as `a/b`. A `{+name}` value can hold any path,
including `..` segments: check it before using it as a file path. The other expression forms of
RFC 6570 are not supported. A template's name defaults to the function's.
When `opts` has no `description`, the function's doc comment supplies it.

<!-- doctest:run -->
```gb
import io;
import mcp;

func settings(): dict<string, any> {
    return {"theme": "dark", "pageSize": 20};
}

/** A customer by id. */
func customer(string id): string {
    return "Customer ${id}";
}

func file(string path): string {
    return "contents of ${path}";
}

let server = mcp.server({"name": "crm"})
    .resource("config://settings", settings, {"name": "Settings", "description": "Application settings"})
    .resourceTemplate("customers://{id}", customer)
    .resourceTemplate("files:///{+path}", file, {"mimeType": "text/plain"});
let client = mcp.connectTo(server);

io.println(client.resources());
io.println(client.resourceTemplates());
io.println(client.readResource("config://settings"));
io.println(client.readResource("customers://c%2D42")[0]["text"]);
io.println(client.readResource("files:///src/app/main.gb")[0]["text"]);
try {
    client.readResource("customers://a/b");
} catch (mcp.McpError e) {
    io.println("${e.code} ${e.message}");
}
```

```text
[{"uri": "config://settings", "name": "Settings", "description": "Application settings"}]
[{"uriTemplate": "customers://{id}", "name": "customer", "description": "A customer by id."}, {"uriTemplate": "files:///{+path}", "name": "file", "mimeType": "text/plain"}]
[{"uri": "config://settings", "text": "{\"theme\":\"dark\",\"pageSize\":20}", "mimeType": "application/json"}]
Customer c-42
contents of src/app/main.gb
-32602 resource not found: customers://a/b
```

Under the `2025-11-25` revision a missing resource is error `-32002` instead.

## Prompts

`server.prompt(fn, opts)` registers a prompt template. Its parameters, which
must be strings, are the prompt's arguments (`?string` or a default makes one
optional), and `@param` lines describe them. `fn` returns the text of one user
message, or a list of `{role, content}` messages where `role` is `"user"` or
`"assistant"` and `content` is text or a content block. `opts` may set `name`,
`title`, `description` and `icons`.

<!-- doctest:run -->
```gb
import io;
import mcp;

/**
 * Review a source file.
 * @param path The file to review.
 * @param focus What to concentrate on.
 */
func review(string path, ?string focus = null): list<dict<string, any>> {
    string ask = focus == null ? "Review ${path}." : "Review ${path}, focusing on ${focus}.";
    return [
        {"role": "user", "content": ask},
        {"role": "assistant", "content": "I will read ${path} first."},
    ];
}

/** Summarise a topic in one paragraph. */
func summarise(string topic): string {
    return "Summarise ${topic} in one paragraph.";
}

let client = mcp.connectTo(mcp.server({"name": "prompts"}).prompt(review).prompt(summarise));
io.println(client.prompts()[0]);
let filled = client.getPrompt("review", {"path": "app.gb", "focus": "error handling"});
for (message in filled["messages"] as list<any>) {
    io.println(message);
}
io.println(client.getPrompt("summarise", {"topic": "MCP"})["messages"]);
```

```text
{"name": "review", "arguments": [{"name": "path", "required": true, "description": "The file to review."}, {"name": "focus", "required": false, "description": "What to concentrate on."}], "description": "Review a source file."}
{"role": "user", "content": {"type": "text", "text": "Review app.gb, focusing on error handling."}}
{"role": "assistant", "content": {"type": "text", "text": "I will read app.gb first."}}
[{"role": "user", "content": {"type": "text", "text": "Summarise MCP in one paragraph."}}]
```

## Serving over stdio

`server.serveStdio()` serves on standard input and output until input ends,
which is how desktop AI applications launch local servers. Each request runs
as its own task, so a slow tool does not hold up the others; responses and
notifications are written one whole line at a time. A `notifications/cancelled`
from the client cancels the task: `ctx.cancelled()` turns true, an `await` in
the handler raises `CancelledError`, and no response is sent.

Standard output belongs to the protocol while the server runs, so whatever
the program itself prints with `io.println` goes to standard error instead.
Avoid printing to stdout before `serveStdio` starts.

<!-- doctest:check -->
```gb
import mcp;

/** Add two numbers. */
func add(int a, int b): int {
    return a + b;
}

mcp.server({"name": "calculator"}).tool(add).serveStdio();
```

A client launches it with `geblang run server.gb` as the command; a server
built with `geblang build` is launched by its binary path.

## Serving over HTTP

`server.httpHandler(opts)` returns an HTTP handler (a request dict in, a
response dict out) that speaks MCP's Streamable HTTP transport. Mount it on a
route next to the rest of an application, or pass it to `http.listen`.
`server.serveHttp(addr, opts)` serves it on its own at `opts.path` (default
`"/mcp"`) until the process stops, passing `opts.http` to `http.serve`.

<!-- doctest:run -->
```gb
import http;
import io;
import mcp;
import web.http as wh;
import web.router as router;

/** Add two numbers. */
func add(int a, int b): int {
    return a + b;
}

let app = router.newRouter();
router.get(
    app,
    "/health",
    func(dict<string, any> request): dict<string, any> { return wh.jsonStatus({"ok": true}, 200); }
);
let mcpHandler = mcp.server({"name": "app"}).tool(add).httpHandler();
router.post(app, "/mcp", mcpHandler);
router.route(app, "DELETE", "/mcp", mcpHandler);

let listener = http.listen(
    "127.0.0.1:0",
    func(dict<string, any> request): dict<string, any> { return router.handle(app, request); }
);
let client = mcp.connect({"url": "http://${http.serverAddr(listener)}/mcp"});
io.println(client.callTool("add", {"a": 20, "b": 22})["content"][0]["text"]);
io.println(http.get("http://${http.serverAddr(listener)}/health").json());
http.close(listener);
```

```text
42
{"ok": true}
```

The handler follows the transport's rules:

- Only POST carries messages, with `Content-Type: application/json`
  (otherwise `415`); a notification gets `202`, and GET gets `405`. DELETE
  ends a `2025-11-25` session, after the same authentication as POST.
- A `2026-07-28` request must carry the `MCP-Protocol-Version`, `Mcp-Method`
  and (for `tools/call`, `resources/read` and `prompts/get`) `Mcp-Name`
  headers matching its body; otherwise it gets `400` with error `-32020`.
  `mcp.connect` sends them for you.
- The `Host` header must name a loopback address (`localhost`, `127.0.0.1`
  or `[::1]`) unless `allowedHosts` lists the host name or `host:port`, so a
  web page cannot reach a local server through DNS rebinding. A server
  reached by any other name must set `allowedHosts`; `["*"]` turns the check
  off. Other hosts get `403`.
- A request whose `Origin` header names another site gets `403`. Requests
  without `Origin`, from the host they were sent to, or from a loopback
  origin while the server is reached on a loopback host are allowed; list
  other origins in `allowedOrigins`.
- When the client accepts it and asked for progress or log messages, the
  response is a server-sent event stream: the notifications as they happen,
  then the result. Closing that stream cancels the request.
- A `2025-11-25` client gets an `Mcp-Session-Id` from `initialize` and sends
  it with every later request; an unknown session gets `404`. A session idle
  for `sessionTtlMs` (default one hour) expires, and past `maxSessions`
  (default 10000) the least recently used session is dropped, so on a server
  that does not require authentication a flood of `initialize` requests can
  push out real sessions; put such a server behind rate limiting. A
  cancellation is honoured only while its request is running.

Each HTTP request runs in its own isolated copy of the handler's state, as
[Handler isolation](14-http-net.md#handler-isolation-sharehandler) describes,
so a tool that changes a module variable does not see the change on the next
request. Keep shared state in a `store.Store` or a database.

### Authentication

`authenticate` is a `func(string token, dict<string, any> request): any`
called with the bearer token of each request. Returning null or `false`
answers `401`; anything else is passed to handlers as `ctx.auth`. Set
`resourceMetadata` to publish OAuth protected-resource metadata (RFC 9728),
such as the `authorization_servers` that issue tokens: the handler serves it
at `/.well-known/oauth-protected-resource/<path>` (mount the handler on that
path too) and names it in the `WWW-Authenticate` header of each `401`. Issuing
and validating the tokens is up to you, for example with `crypt.jwtVerify`.

A session belongs to the caller that initialized it: a later request with that
`Mcp-Session-Id` must authenticate to an equal value (compared with `==`), or
it gets the same `404` as an unknown session. Return a stable identity such as
a user id, not the token or a value that changes when the token is refreshed.

<!-- doctest:run -->
```gb
import http;
import io;
import mcp;

/** Who is calling. */
func whoami(mcp.Context ctx): string {
    return "You are ${ctx.auth["user"]}.";
}

let server = mcp.server({"name": "secure"}).tool(whoami);
let handler = server.httpHandler({
    "authenticate": func(string token, dict<string, any> request): any {
        return token == "s3cret" ? {"user": "ada"} : null;
    },
    "resourceMetadata": {"authorization_servers": ["https://auth.example.com"]},
});
let listener = http.listen("127.0.0.1:0", handler);
string base = "http://${http.serverAddr(listener)}";

let client = mcp.connect({"url": "${base}/mcp", "token": "s3cret"});
io.println(client.callTool("whoami")["content"][0]["text"]);

let anonymous = http.requestWithOptions({"method": "POST", "url": "${base}/mcp", "body": "{}"});
io.println(anonymous.status());
io.println(anonymous.header("WWW-Authenticate").replace(base, "<base>"));
let metadata = http.get("${base}/.well-known/oauth-protected-resource/mcp").json() as dict<string, any>;
io.println(metadata["authorization_servers"]);
http.close(listener);
```

```text
You are ada.
401
Bearer resource_metadata="<base>/.well-known/oauth-protected-resource/mcp"
["https://auth.example.com"]
```

`serveHttp` routes both paths itself. A server reached by its public name
lists that name in `allowedHosts`:

<!-- doctest:check -->
```gb
import mcp;
import secrets;

/** Add two numbers. */
func add(int a, int b): int {
    return a + b;
}

mcp.server({"name": "calculator"}).tool(add).serveHttp("0.0.0.0:8080", {
    "allowedHosts": ["mcp.example.com"],
    "authenticate": func(string token, dict<string, any> request): any {
        return secrets.constantTimeEqual(token, secrets.requireEnv("MCP_TOKEN")) ? "client" : null;
    },
    "resourceMetadata": {"authorization_servers": ["https://auth.example.com"]},
});
```

## Clients

`mcp.connect(opts)` connects to a server and returns an `mcp.Client`:

- `{"command": ..., "args": [...]}` starts the server as a child process and
  talks to it over stdio; `cwd` and `env` are passed to `proc.spawn`. The
  server's stderr is copied to this program's stderr as it arrives, or passed
  line by line to `onStderr`, a `func(string line): void`. `close()` closes
  its input and waits for it to exit.
- `{"url": ...}` speaks Streamable HTTP; `token` sends a bearer token and
  `headers` adds request headers. A request that takes longer than
  `timeoutMs` (default `300000`, `0` for no limit) raises `TimeoutError`, and
  a JSON response body over 64 MiB raises `IOError`.

With `protocolVersion` left at `"auto"`, the client asks for the
`2026-07-28` revision and falls back to the `2025-11-25` handshake when the
server does not speak it; pass either revision to insist on it. `name` and
`version` describe the client to the server.

<!-- doctest:check -->
```gb
import io;
import mcp;

let client = mcp.connect({"command": "geblang", "args": ["run", "server.gb"]});
io.println("${client.serverInfo["name"]} speaks ${client.version}");
for (tool in client.tools()) {
    io.println(tool["name"]);
}
io.println(client.callTool("add", {"a": 1, "b": 2})["content"]);
client.close();
```

| `Client` member | Meaning |
|-----------------|---------|
| `version`, `serverInfo`, `capabilities`, `instructions` | What the server reported when the client connected |
| `tools()`, `resources()`, `resourceTemplates()`, `prompts()` | Every item the server lists, following pages |
| `callTool(name, arguments = {}, opts = {})` | Calls a tool; a failed call returns `isError: true` rather than throwing |
| `readResource(uri, opts = {})` | The resource's contents: `{uri, mimeType, text}` or `{uri, mimeType, blob}` entries |
| `getPrompt(name, arguments = {}, opts = {})` | The filled-in prompt: `{description, messages}` |
| `request(method, params = {}, opts = {})` | Sends any request and returns its result |
| `llmTools()` | The server's tools as `llm` tool definitions |
| `close()` | Closes the connection |

The `opts` of `callTool`, `readResource`, `getPrompt` and `request` may set
`onProgress` and `onLog` callbacks, which receive the notification `params`,
and `logLevel`, the least severe level of log messages to receive. A
protocol error, such as an unknown resource or method, throws `mcp.McpError`
with the JSON-RPC `code`, `message` and `data`.

### MCP tools in an llm conversation

`client.llmTools()` describes the server's tools as `llm` tool definitions
whose `handler` calls the server, so a model can use them:

<!-- doctest:run -->
```gb
import io;
import llm;
import mcp;

/** Current stock level for a SKU. */
func stock(string sku): int {
    return sku == "A-1" ? 12 : 0;
}

let client = mcp.connectTo(mcp.server({"name": "inventory"}).tool(stock));
let model = llm.fake([
    llm.toolTurn("stock", {"sku": "A-1"}),
    llm.textTurn("There are 12 in stock."),
]);
let run = llm.conversation(model, {"tools": llm.tools(client.llmTools())}).run(
    "How many A-1 do we have?"
);
io.println(run["messages"][2]["content"]);
io.println(run["content"]);
```

```text
12
There are 12 in stock.
```

A tool result with `isError: true` reaches the model as a failed tool call.

## Custom transports

`server.handle(message, session, emit)` answers one JSON-RPC message dict,
returning the response or null for a notification; `emit` receives the
progress and log notifications sent while the request runs. Pass one
`mcp.Session` per client connection: it holds a `2025-11-25` client's
handshake state and the requests in flight, and is safe to share between
tasks. `session.cancel(id)` cancels a running request, and
`session.takeCancelled(id)` tells a transport not to send its response.

On the client side, any class implementing `mcp.Transport`
(`send(message, onNotification): ?dict` and `close()`) can be passed to
`mcp.connectWith(transport, opts)`.

## Not supported

Server-to-client requests (sampling, elicitation, roots), resource
subscriptions, completions, and pagination of server lists (each list is
sent whole) are not supported. Batched JSON-RPC messages are rejected.
