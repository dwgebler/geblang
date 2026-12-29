# WebSocket

<!-- docsite:split-from 14-http-net.md -->

A WebSocket is a connection that stays open, so that the server and the client can
each send messages whenever they like. Use one for chat, live updates and games.
If only the server has news to send,
[server-sent events](14c-http-server.md#streaming-a-response) are simpler.

| You want to | See |
|---|---|
| Accept connections and answer messages | [A first WebSocket](#a-first-websocket) |
| Connect to a WebSocket server | [Client](#client-webwebsocket) |
| Send from several tasks, or stop a read from outside | [Sharing a connection between tasks](#sharing-a-connection-between-tasks) |
| Know when the other side has gone | [Errors](#errors) and [Timeouts and keepalive](#timeouts-and-keepalive) |
| Accept larger messages | [Message size limit](#message-size-limit) |
| Let a page on another site connect | [Allowed origins](#allowed-origins) |
| Set limits on a client | [Client limits](#client-limits) |
| Work without the wrapper class | [Low-level: `websocket`](#low-level-websocket) |

<a id="websocket"></a>

<a id="server-webwebsocket"></a>

## A first WebSocket

Import `web.websocket`. A WebSocket begins as an ordinary HTTP request, and
returning `ws.upgrade(handler)`, a special response dict, from the request handler
turns it into a connection. Your function then gets a `Connection`:

<!-- doctest:run -->
```gb
import http;
import io;
import web.websocket as ws;

let server = http.listen("127.0.0.1:0", func(dict<string, any> request): dict<string, any> {
    return ws.upgrade(func(ws.Connection conn): void {
        try {
            while (true) {
                conn.sendText("echo: " + conn.readText());
            }
        } catch (IOError e) {
            # The client has gone.
        }
    });
});

let conn = ws.connect("ws://" + http.serverAddr(server) + "/chat");
for (word in ["hello", "goodbye"]) {
    conn.sendText(word);
    io.println(conn.readText());
}
conn.close();
http.close(server);
```

```text
echo: hello
echo: goodbye
```

Both ends use the same `Connection` methods:

| Methods | Use |
|---|---|
| `sendText`, `readText` | Text messages |
| `sendJson`, `readJson` | Values as JSON text |
| `sendBytes`, `readBytes` | Binary messages |
| `close` | End the connection |

A read waits for the next message. An empty string is an ordinary empty message,
not an end-of-stream marker; a read loop ends when the read
[raises an error](#errors).

In an application with several addresses, return the upgrade from a route:

```gb
import web.router as router;
import web.websocket as ws;

let app = router.newRouter();

router.get(app, "/socket", func(dict<string, any> request): dict<string, any> {
    return ws.upgrade(func(ws.Connection conn): void {
        conn.sendText("echo: " + conn.readText());
        conn.close();
    });
});
```

<a id="client-webwebsocket"></a>

## Client: `web.websocket`

`ws.connect(url)` opens a connection. `ws.connectWithHeaders(url, headers)` sends
extra headers, for example an authentication token:

```gb
let conn = ws.connectWithHeaders("wss://api.example.com/socket", {
    "Authorization": "Bearer " + token,
});
conn.sendJson({"message": "hello"});
let reply = conn.readJson();
conn.close();
```

Both take an optional `opts` dict of [client limits](#client-limits).

## Errors

Every WebSocket connection failure raises `IOError`, or its subclasses
`TimeoutError` and `TlsError`, so catching `IOError` ends a read loop however the
connection ended:

- a failed `connect`
- the peer disconnecting
- a message over the size limit
- a read or send that was blocked when the connection was closed
- any use of a connection after `close()`, including a second `close()`

`readText` on a binary message is a usage error, not a connection failure, and
raises `RuntimeError`.

When a server handler throws, the error is logged to stderr and the client sees a
close with status 1011 and the reason `internal error`; the error text is not sent
to the client.

## Sharing a connection between tasks

You can share a connection with tasks started by `async.run`:

- **Sending.** Sends (`sendText`, `sendBytes`, `sendJson`) are serialised per
  connection, so any number of tasks can send on the same connection at once.
- **Reading.** Only one task may read from a connection at a time. Keep a single
  read loop per connection and hand incoming messages to other tasks over a
  channel.
- **Closing.** `close()` may be called from any task. It makes a read or send that
  is blocked on that connection raise `IOError`, which is the way to stop a read
  loop from outside it. Call it once.

**When a client stops reading**, its network buffer fills and a send blocks, until
the server's `webSocketWriteTimeoutMs` (10 seconds by default) fails it. When one
task produces messages for many connections, one such client would hold up the
rest. Give each connection a bounded `async.channel` drained by its own writer
task, and close the connection when `trySend` reports the channel is full:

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

## Message size limit

A server accepts WebSocket messages up to 1 MiB (1048576 bytes). Set
`maxWebSocketMessageBytes` in the `http.serve` / `http.listen` options to change
that, or `0` for no limit:

```gb
http.listen(":8080", handler, {"maxWebSocketMessageBytes": 8 * 1024 * 1024});
```

The limit applies to the whole message, including one a client sends in several
frames. When a message is larger, the server closes the connection with status 1009
("message too big") and the handler's `readText` / `readBytes` raises an `IOError`.
`maxBodyBytes` does not apply to WebSocket messages; it only limits the HTTP request
body.

## Timeouts and keepalive

A server applies three timeouts to each WebSocket. Set them in the `http.serve` /
`http.listen` options; `0` disables one:

| Option | Default | Effect |
|--------|---------|--------|
| `webSocketPingIntervalMs` | `25000` | The server sends a ping this often. Clients answer automatically while they are reading. |
| `webSocketIdleTimeoutMs` | `60000` | A `readText` / `readBytes` that receives no message and no pong within this window raises `TimeoutError`. The window starts when the read starts, so a handler that only sends is not affected. |
| `webSocketWriteTimeoutMs` | `10000` | A send that cannot complete within this window (the client has stopped reading) raises `TimeoutError`. |

```gb
http.listen(":8080", handler, {"webSocketIdleTimeoutMs": 120000});
```

A connection that has timed out cannot be used again; end the handler.
`TimeoutError` is an `IOError`, so a read loop that catches `IOError` ends on a
timeout too.

## Allowed origins

A browser sends an `Origin` header with every WebSocket upgrade, naming the site the
page came from. The server accepts the upgrade when that origin's host is the host
the request was sent to, and refuses it with `403` otherwise, so a page on another
site cannot open a connection that carries the user's cookies. Clients that send no
`Origin`, such as `websocket.connect` without headers, are accepted.

List other origins a browser page may connect from in `webSocketAllowedOrigins`. The
same-host rule still applies as well:

```gb
http.listen(":8080", handler, {
    "webSocketAllowedOrigins": ["https://app.example.com", "http://localhost:5173"],
});
```

- **Entries.** Each is a scheme, host and optional port. A path, query or other
  scheme raises an error when the server starts.
- **Matching** is exact apart from letter case: `https://app.example.com` does not
  allow `http://app.example.com` or `https://app.example.com:8443`.
- **Default ports** are ignored, as browsers leave them out of `Origin`:
  `https://app.example.com:443` is the same entry as `https://app.example.com`, and
  `:80` likewise for `http`.

## Client limits

A client connection from `ws.connect`, `ws.connectWithHeaders` or
`websocket.connect` has its own limits, set in the `opts` dict; `0` disables one:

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

The message limit and write timeout match the server defaults. The idle timeout is
off because many feeds are legitimately quiet for long periods. Set it (with
`pingIntervalMs` when the server does not ping) so that a dead connection fails
instead of blocking a read forever.

A negative or non-int value for one of these, any other key, `opts` that are not a
dict, or headers that are not a `dict<string, string>` raise `ValueError`.

## Low-level: `websocket`

A script can use the native `websocket` module directly. `websocket.upgrade(handler)`
works like `ws.upgrade`, but the handler receives a `websocket.WebSocketHandle` that
you pass to functions, instead of a `Connection` with methods:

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

The client form is `websocket.connect(url, headers, opts)`.
